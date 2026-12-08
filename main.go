// Command gigachat-gpt-bot is a Telegram bot that proofreads messages with GigaChat.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/umputun/go-flags"

	"bot-yandex-gpt/internal/config"
	"bot-yandex-gpt/internal/corrector"
	"bot-yandex-gpt/internal/gigachat"
	"bot-yandex-gpt/internal/telegram"
)

// allowedUsers lists Telegram user IDs that may use the bot.
var allowedUsers = []int64{
	2170045,
	980797409,
}

func main() {
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		if flags.WroteHelp(err) {
			return
		}
		os.Exit(1) // the parser has already printed the error
	}

	if err := run(cfg); err != nil {
		slog.Error("bot stopped", "error", err)
		os.Exit(1)
	}
}

func run(cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	llm := gigachat.New(gigachat.Config{
		AuthKey:       cfg.GigachatKey,
		Model:         cfg.GigachatModel,
		CompletionURL: cfg.CompletionEndpoint,
	})

	b, err := telegram.New(telegram.Options{
		Token:        cfg.TgBotKey,
		Proxy:        cfg.Proxy,
		AllowedUsers: allowedUsers,
		MaxInputSize: cfg.MessageMaxSize,
		Corrector:    corrector.New(llm),
	})
	if err != nil {
		return fmt.Errorf("create telegram bot: %w", err)
	}

	slog.Info("bot started", "model", cfg.GigachatModel, "proxy", cfg.Proxy.Enabled)
	b.Start(ctx)

	if !errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("polling stopped unexpectedly")
	}
	slog.Info("bot stopped")
	return nil
}
