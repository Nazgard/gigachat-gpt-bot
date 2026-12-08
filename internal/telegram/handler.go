// Package telegram implements the Telegram side of the bot.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"bot-yandex-gpt/internal/config"
)

const (
	textAccessDenied = "Тебе не доступен бот"
	textTooLong      = "Размер сообщения %d превышает допустимый %d"
	textFailed       = "Не удалось обработать сообщение. Попробуйте позже."

	// reactionSeen marks a message as accepted for processing.
	reactionSeen = "👀"
)

// errStopped is the cancellation cause set when the user stops the generation.
var errStopped = errors.New("stopped by user")

// Corrector fixes mistakes in a text, reporting the partial result to onText.
type Corrector interface {
	Correct(ctx context.Context, text string, onText func(string)) (string, error)
}

// sender is the subset of *bot.Bot used by the handler.
type sender interface {
	SendMessage(context.Context, *bot.SendMessageParams) (*models.Message, error)
	SendMessageDraft(context.Context, *bot.SendMessageDraftParams) (bool, error)
	SendDocument(context.Context, *bot.SendDocumentParams) (*models.Message, error)
	SetMessageReaction(context.Context, *bot.SetMessageReactionParams) (bool, error)
}

// Options configures the bot.
type Options struct {
	Token        string
	Proxy        config.Proxy
	AllowedUsers []int64
	MaxInputSize int
	Corrector    Corrector
}

// New creates a long polling bot that corrects every incoming text message.
func New(opts Options) (*bot.Bot, error) {
	client, err := newHTTPClient(opts.Proxy)
	if err != nil {
		return nil, err
	}
	h := newHandler(opts)

	return bot.New(opts.Token,
		bot.WithHTTPClient(pollTimeout, client),
		bot.WithAllowedUpdates(bot.AllowedUpdates{
			models.AllowedUpdateMessage,
			models.AllowedUpdateStoppedMessageGeneration,
		}),
		bot.WithDefaultHandler(func(ctx context.Context, b *bot.Bot, update *models.Update) {
			h.handle(ctx, b, update)
		}),
		bot.WithErrorsHandler(func(err error) {
			slog.Error("telegram bot", "error", err)
		}),
	)
}

// generation identifies one answer being produced.
type generation struct {
	chatID  int64
	draftID int
}

type handler struct {
	allowed      map[int64]struct{}
	maxInputSize int
	corrector    Corrector

	mu      sync.Mutex // guards running
	running map[generation]context.CancelCauseFunc
}

func newHandler(opts Options) *handler {
	allowed := make(map[int64]struct{}, len(opts.AllowedUsers))
	for _, id := range opts.AllowedUsers {
		allowed[id] = struct{}{}
	}
	return &handler{
		allowed:      allowed,
		maxInputSize: opts.MaxInputSize,
		corrector:    opts.Corrector,
		running:      make(map[generation]context.CancelCauseFunc),
	}
}

func (h *handler) handle(ctx context.Context, s sender, update *models.Update) {
	if stopped := update.StoppedMessageGeneration; stopped != nil {
		h.stop(generation{stopped.Chat.ID, stopped.DraftID})
		return
	}

	msg := update.Message
	// Stickers, photos and service messages carry no text to fix.
	if msg == nil || msg.From == nil || msg.Text == "" {
		return
	}

	if err := h.process(ctx, s, msg); err != nil {
		slog.ErrorContext(ctx, "process message",
			"user_id", msg.From.ID, "chat_id", msg.Chat.ID, "error", err)
	}
}

func (h *handler) process(ctx context.Context, s sender, msg *models.Message) error {
	if _, ok := h.allowed[msg.From.ID]; !ok {
		return reply(ctx, s, msg, answer{text: textAccessDenied})
	}

	if size := utf8.RuneCountInString(msg.Text); size > h.maxInputSize {
		return reply(ctx, s, msg, answer{text: fmt.Sprintf(textTooLong, size, h.maxInputSize)})
	}

	// A reaction is only a courtesy: some chats forbid them.
	if err := react(ctx, s, msg, reactionSeen); err != nil {
		slog.WarnContext(ctx, "set reaction", "error", err)
	}

	corrected, err := h.correct(ctx, s, msg)
	switch {
	case errors.Is(err, errStopped):
		return react(ctx, s, msg, "")
	case err != nil:
		// Details stay in the log: they may contain internals of the API.
		if replyErr := reply(ctx, s, msg, answer{text: textFailed}); replyErr != nil {
			slog.ErrorContext(ctx, "report failure to user", "error", replyErr)
		}
		return fmt.Errorf("correct text: %w", err)
	}

	answers, needFile := compose(msg.Text, corrected)
	for _, a := range answers {
		if err := reply(ctx, s, msg, a); err != nil {
			return err
		}
	}
	if needFile {
		return sendDiffDocument(ctx, s, msg, corrected)
	}
	return nil
}

// correct runs the corrector. In private chats the text is shown as a draft
// while it is generated, and the user can stop the generation.
func (h *handler) correct(ctx context.Context, s sender, msg *models.Message) (string, error) {
	// Telegram supports drafts only in private chats.
	if msg.Chat.Type != models.ChatTypePrivate {
		return h.corrector.Correct(ctx, msg.Text, nil)
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	key := generation{msg.Chat.ID, msg.ID}
	h.mu.Lock()
	h.running[key] = cancel
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.running, key)
		h.mu.Unlock()
	}()

	corrected, err := h.corrector.Correct(ctx, msg.Text, newDraft(ctx, s, msg).update)
	if errors.Is(context.Cause(ctx), errStopped) {
		return "", errStopped
	}
	return corrected, err
}

func (h *handler) stop(key generation) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cancel, ok := h.running[key]; ok {
		cancel(errStopped)
	}
}

// react sets the bot reaction on a message; an empty emoji removes it.
func react(ctx context.Context, s sender, msg *models.Message, emoji string) error {
	reactions := []models.ReactionType{}
	if emoji != "" {
		reactions = append(reactions, models.ReactionType{
			Type:              models.ReactionTypeTypeEmoji,
			ReactionTypeEmoji: &models.ReactionTypeEmoji{Type: models.ReactionTypeTypeEmoji, Emoji: emoji},
		})
	}

	_, err := s.SetMessageReaction(ctx, &bot.SetMessageReactionParams{
		ChatID:    msg.Chat.ID,
		MessageID: msg.ID,
		Reaction:  reactions,
	})
	if err != nil {
		return fmt.Errorf("set reaction: %w", err)
	}
	return nil
}

// reply answers the incoming message in the same chat and thread.
func reply(ctx context.Context, s sender, in *models.Message, a answer) error {
	params := &bot.SendMessageParams{
		ChatID:          in.Chat.ID,
		MessageThreadID: in.MessageThreadID,
		Text:            a.text,
		ParseMode:       a.parseMode,
		ReplyParameters: &models.ReplyParameters{MessageID: in.ID, AllowSendingWithoutReply: true},
	}
	if a.copyText != "" {
		params.ReplyMarkup = &models.InlineKeyboardMarkup{
			InlineKeyboard: [][]models.InlineKeyboardButton{{
				{Text: "📋 Скопировать", CopyText: &models.CopyTextButton{Text: a.copyText}},
			}},
		}
	}

	if _, err := s.SendMessage(ctx, params); err != nil {
		return fmt.Errorf("send message: %w", err)
	}
	return nil
}

func sendDiffDocument(ctx context.Context, s sender, msg *models.Message, corrected string) error {
	_, err := s.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:          msg.Chat.ID,
		MessageThreadID: msg.MessageThreadID,
		Caption:         "Исправления",
		Document: &models.InputFileUpload{
			Filename: "Исправления.html",
			Data:     strings.NewReader(renderDiff(msg.Text, corrected)),
		},
	})
	if err != nil {
		return fmt.Errorf("send diff document: %w", err)
	}
	return nil
}
