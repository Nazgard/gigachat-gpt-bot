package telegram

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/net/proxy"

	"bot-yandex-gpt/internal/config"
)

const (
	// pollTimeout is the long polling window; it must stay below httpTimeout.
	pollTimeout = 30 * time.Second
	httpTimeout = time.Minute
)

// httpClient hides request URLs in errors: Telegram URLs contain the bot token,
// which would otherwise end up in the logs.
type httpClient struct {
	client *http.Client
}

func (c httpClient) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.client.Do(req)
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return nil, fmt.Errorf("telegram request: %w", urlErr.Err)
	}
	return resp, err
}

// newHTTPClient builds the client for Telegram, going through SOCKS5 if enabled.
func newHTTPClient(cfg config.Proxy) (httpClient, error) {
	client := &http.Client{Timeout: httpTimeout}
	if !cfg.Enabled {
		return httpClient{client}, nil
	}

	var auth *proxy.Auth
	if cfg.User != "" && cfg.Pass != "" {
		auth = &proxy.Auth{User: cfg.User, Password: cfg.Pass}
	}
	dialer, err := proxy.SOCKS5("tcp", cfg.Addr, auth, proxy.Direct)
	if err != nil {
		return httpClient{}, fmt.Errorf("create SOCKS5 dialer: %w", err)
	}
	contextDialer, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return httpClient{}, errors.New("SOCKS5 dialer does not support contexts")
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = contextDialer.DialContext
	client.Transport = transport

	return httpClient{client}, nil
}
