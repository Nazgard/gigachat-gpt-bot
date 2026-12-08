package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/google/uuid"
	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/umputun/go-flags"
	"golang.org/x/net/proxy"
)

const (
	defaultTimeout = time.Minute
	oauthScope    = "GIGACHAT_API_PERS"
	oauthEndpoint = "https://ngw.devices.sberbank.ru:9443/api/v2/oauth"
)

type App struct {
	cfg               *Config
	allowedUserIds    map[int64]struct{}
	httpClient        *http.Client
	proxyHttpClient  *http.Client
	gigachatAuthToken OAuthToken
	dmp               *diffmatchpatch.DiffMatchPatch
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	cfg := &Config{}
	if _, err := flags.Parse(cfg); err != nil {
		log.Fatal(err)
	}

	app, err := NewApp(cfg)
	if err != nil {
		log.Fatal(err)
	}

	opts := []bot.Option{
		bot.WithDefaultHandler(app.textCorrectionHandler),
		bot.WithHTTPClient(1*time.Second, app.proxyHttpClient),
	}

	b, err := bot.New(cfg.TgBotKey, opts...)
	if err != nil {
		log.Fatal(err)
	}

	b.Start(ctx)
}

func NewApp(cfg *Config) (*App, error) {
	allowedUsers := map[int64]struct{}{
		2170045:   {},
		980797409: {},
	}

	app := &App{
		cfg:            cfg,
		allowedUserIds: allowedUsers,
		dmp:            diffmatchpatch.New(),
		httpClient: &http.Client{
			Timeout: defaultTimeout,
		},
		proxyHttpClient: &http.Client{
			Timeout: defaultTimeout,
		},
	}

	if cfg.Proxy.Enabled {
		if err := app.initProxy(); err != nil {
			return nil, fmt.Errorf("init proxy: %w", err)
		}
	}

	return app, nil
}

func (app *App) initProxy() error {
	var auth proxy.Auth
	if app.cfg.Proxy.User != "" && app.cfg.Proxy.Pass != "" {
		auth = proxy.Auth{
			User:     app.cfg.Proxy.User,
			Password: app.cfg.Proxy.Pass,
		}
	}

	dealer, err := proxy.SOCKS5("tcp", app.cfg.Proxy.Addr, &auth, proxy.Direct)
	if err != nil {
		return fmt.Errorf("connect to proxy: %w", err)
	}

	app.proxyHttpClient.Transport = &http.Transport{
		DialContext: func(_ context.Context, network, address string) (net.Conn, error) {
			return dealer.Dial(network, address)
		},
	}

	log.Printf("Proxy %s enabled", app.cfg.Proxy.Addr)
	return nil
}

func (app *App) textCorrectionHandler(ctx context.Context, b *bot.Bot, update *models.Update) {
	if _, ok := app.allowedUserIds[update.Message.From.ID]; !ok {
		if err := app.sendMessage(ctx, b, update.Message.Chat.ID, "Тебе не доступен бот"); err != nil {
			log.Printf("send access denied: %v", err)
		}
		return
	}

	text := update.Message.Text
	textLen := len([]rune(text))
	if textLen > app.cfg.MessageMaxSize {
		if err := app.sendMessage(ctx, b, update.Message.Chat.ID,
			fmt.Sprintf("Размер сообщения %d превышает допустимый %d", textLen, app.cfg.MessageMaxSize)); err != nil {
			log.Printf("send size error: %v", err)
		}
		return
	}

	msg, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:          update.Message.Chat.ID,
		MessageThreadID: update.Message.MessageThreadID,
		Text:            "Запрос принят. Обрабатываю...",
	})
	if err != nil {
		log.Printf("send await message: %v", err)
		return
	}

	result, err := app.completion(ctx, text)
	if err != nil {
		if err := app.editMessage(ctx, b, msg.Chat.ID, int(msg.ID), err.Error()); err != nil {
			log.Printf("edit error message: %v", err)
		}
		return
	}

	if err := app.editMessage(ctx, b, msg.Chat.ID, int(msg.ID), result); err != nil {
		log.Printf("edit message: %v", err)
		return
	}

	if err := app.sendDiffDocument(ctx, b, msg.Chat.ID, int(msg.MessageThreadID), text, result); err != nil {
		log.Printf("send diff document: %v", err)
	}
}

func (app *App) sendMessage(ctx context.Context, b *bot.Bot, chatID int64, text string) error {
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID,
		Text:  text,
	})
	return err
}

func (app *App) editMessage(ctx context.Context, b *bot.Bot, chatID int64, messageID int, text string) error {
	_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:    chatID,
		MessageID: messageID,
		Text:     text,
	})
	return err
}

func (app *App) sendDiffDocument(ctx context.Context, b *bot.Bot, chatID int64, threadID int, original, corrected string) error {
	diffs := app.dmp.DiffMain(original, corrected, false)
	html := fmt.Sprintf("<!DOCTYPE html><html lang='ru'><head><meta charset='utf-8'></head><body>%s</body></html>",
		app.dmp.DiffPrettyHtml(diffs))

	_, err := b.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:          chatID,
		Caption:         "Исправления",
		MessageThreadID: threadID,
		Document: &models.InputFileUpload{
			Filename: "Исправления.html",
			Data:     bytes.NewReader([]byte(html)),
		},
	})
	return err
}

func (app *App) completion(ctx context.Context, text string) (string, error) {
	token, err := app.getGigachatToken(ctx)
	if err != nil {
		return "", err
	}

	req := gptReq{
		Model:       app.cfg.GigachatModel,
		Temperature: 0.7,
		Messages: []Message{
			{
				Role: "system",
				Content: "Исправь грамматические, орфографические и пунктуационные ошибки в тексте. " +
					"Сохраняй исходный порядок слов. " +
					"Даты и факты не изменять. " +
					"Звёздочками не обрамлять. " +
					"Букву \"ё\" не менять на \"е\". " +
					"Исправь стилистику сообщения.",
			},
			{
				Role:    "user",
				Content: text,
			},
		},
	}

	body, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, app.cfg.CompletionEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))

	resp, err := app.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	log.Printf("Received gigachat response: %s", respBody)

	if !isSuccess(resp.StatusCode) {
		return "", fmt.Errorf("gigachat status %d: %s", resp.StatusCode, respBody)
	}

	var res gptRes
	if err := json.Unmarshal(respBody, &res); err != nil {
		return "", fmt.Errorf("unmarshal response: %w", err)
	}

	return res.Choices[0].Message.Content, nil
}

func (app *App) getGigachatToken(ctx context.Context) (string, error) {
	request := func() error {
		body := bytes.NewReader([]byte("scope=" + oauthScope))
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, oauthEndpoint, body)
		if err != nil {
			return err
		}

		httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		httpReq.Header.Set("Accept", "application/json")
		httpReq.Header.Set("RqUID", uuid.NewString())
		httpReq.Header.Set("Authorization", fmt.Sprintf("Basic %s", app.cfg.GigachatKey))

		log.Println("Request token")
		res, err := app.httpClient.Do(httpReq)
		if err != nil {
			return fmt.Errorf("do request: %w", err)
		}
		defer res.Body.Close()

		respBody, err := io.ReadAll(res.Body)
		if err != nil {
			return fmt.Errorf("read response: %w", err)
		}

		if !isSuccess(res.StatusCode) {
			log.Printf("Token error response: %s", respBody)
			return fmt.Errorf("token response status %d", res.StatusCode)
		}

		var t OAuthToken
		if err := json.Unmarshal(respBody, &t); err != nil {
			return fmt.Errorf("unmarshal token: %w", err)
		}

		app.gigachatAuthToken = t
		return nil
	}

	if app.gigachatAuthToken.AccessToken == "" {
		if err := request(); err != nil {
			return "", err
		}
	} else if time.UnixMilli(app.gigachatAuthToken.ExpiresAt).Before(time.Now()) {
		if err := request(); err != nil {
			return "", err
		}
	}

	return app.gigachatAuthToken.AccessToken, nil
}

func isSuccess(code int) bool {
	return code >= 200 && code < 300
}