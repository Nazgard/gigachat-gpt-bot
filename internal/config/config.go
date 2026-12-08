// Package config reads the application settings from flags and environment.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/umputun/go-flags"
)

// Config holds all application settings.
type Config struct {
	TgBotKey           string `long:"TgBotKey" env:"TG_BOT_KEY" required:"true" description:"private key for tg bot"`
	GigachatKey        string `long:"GigachatKey" env:"GIGACHAT_KEY" required:"true" description:"private key for gigachat in base64"`
	CompletionEndpoint string `long:"CompletionEndpoint" env:"COMPLETION_ENDPOINT" default:"https://gigachat.devices.sberbank.ru/api/v1/chat/completions" description:"url for completions"`
	GigachatModel      string `long:"GigachatModel" env:"GIGACHAT_MODEL" default:"GigaChat-2" description:"LLM model"`
	MessageMaxSize     int    `long:"MessageMaxSize" env:"MESSAGE_MAX_SIZE" default:"4096" description:"max size of an incoming message in characters"`
	AllowedUsers       string `long:"AllowedUsers" env:"ALLOWED_USERS" required:"true" description:"comma-separated telegram user IDs that may use the bot"`
	Proxy              Proxy

	AllowedUserIDs []int64 `no-flag:"true"` // parsed from AllowedUsers
}

// Proxy holds the SOCKS5 proxy settings used to reach Telegram.
type Proxy struct {
	Enabled bool   `long:"ProxyEnable" env:"ENABLED" description:"proxy is enabled"`
	Addr    string `long:"ProxyAdd" env:"ADDR" description:"proxy address"`
	User    string `long:"ProxyUser" env:"USER" description:"proxy user"`
	Pass    string `long:"ProxyPass" env:"PASS" description:"proxy password"`
}

// Load parses args and the environment. It prints usage and parsing errors
// itself, so callers only need to choose the exit code.
func Load(args []string) (Config, error) {
	var cfg Config
	if _, err := flags.NewParser(&cfg, flags.Default).ParseArgs(args); err != nil {
		return cfg, err
	}

	// go-flags silently drops invalid values coming from the environment,
	// so the list is parsed here.
	ids, err := parseUserIDs(cfg.AllowedUsers)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return cfg, err
	}
	cfg.AllowedUserIDs = ids
	return cfg, nil
}

func parseUserIDs(list string) ([]int64, error) {
	var ids []int64
	for _, part := range strings.Split(list, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("allowed users: invalid telegram ID %q", part)
		}
		ids = append(ids, id)
	}
	return ids, nil
}
