// Package config reads the application settings from flags and environment.
package config

import "github.com/umputun/go-flags"

// Config holds all application settings.
type Config struct {
	TgBotKey           string `long:"TgBotKey" env:"TG_BOT_KEY" required:"true" description:"private key for tg bot"`
	GigachatKey        string `long:"GigachatKey" env:"GIGACHAT_KEY" required:"true" description:"private key for gigachat in base64"`
	CompletionEndpoint string `long:"CompletionEndpoint" env:"COMPLETION_ENDPOINT" default:"https://gigachat.devices.sberbank.ru/api/v1/chat/completions" description:"url for completions"`
	GigachatModel      string `long:"GigachatModel" env:"GIGACHAT_MODEL" default:"GigaChat-2" description:"LLM model"`
	MessageMaxSize     int    `long:"MessageMaxSize" env:"MESSAGE_MAX_SIZE" default:"4096" description:"max size of an incoming message in characters"`
	Proxy              Proxy
}

// Proxy holds the SOCKS5 proxy settings used to reach Telegram.
type Proxy struct {
	Enabled bool   `long:"ProxyEnable" env:"ENABLED" description:"proxy is enabled"`
	Addr    string `long:"ProxyAdd" env:"ADDR" description:"proxy address"`
	User    string `long:"ProxyUser" env:"USER" description:"proxy user"`
	Pass    string `long:"ProxyPass" env:"PASS" description:"proxy password"`
}

// Load parses args and the environment. The parser prints usage and
// parsing errors itself, so callers only need to choose the exit code.
func Load(args []string) (Config, error) {
	var cfg Config
	_, err := flags.NewParser(&cfg, flags.Default).ParseArgs(args)
	return cfg, err
}
