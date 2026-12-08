package telegram

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// draftInterval limits how often the draft is redrawn to respect rate limits.
const draftInterval = 700 * time.Millisecond

// draft streams a partial answer to a private chat. Telegram replaces it with
// the next message the bot sends there.
type draft struct {
	ctx    context.Context
	sender sender
	msg    *models.Message
	last   time.Time
	broken bool
}

func newDraft(ctx context.Context, s sender, msg *models.Message) *draft {
	return &draft{ctx: ctx, sender: s, msg: msg}
}

// update shows text unless the draft was redrawn too recently. A failure only
// switches the preview off: the final answer does not depend on it.
func (d *draft) update(text string) {
	if d.broken || time.Since(d.last) < draftInterval {
		return
	}
	d.last = time.Now()

	if runes := []rune(text); len(runes) > messageLimit {
		text = string(runes[:messageLimit])
	}
	_, err := d.sender.SendMessageDraft(d.ctx, &bot.SendMessageDraftParams{
		ChatID:          d.msg.Chat.ID,
		MessageThreadID: d.msg.MessageThreadID,
		DraftID:         strconv.Itoa(d.msg.ID),
		Text:            text,
		CanStop:         true,
	})
	if err != nil && d.ctx.Err() == nil {
		d.broken = true
		slog.WarnContext(d.ctx, "send draft", "error", err)
	}
}
