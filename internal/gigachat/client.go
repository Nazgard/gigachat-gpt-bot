// Package gigachat is a minimal client for the GigaChat REST API.
package gigachat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultAuthURL = "https://ngw.devices.sberbank.ru:9443/api/v2/oauth"
	oauthScope     = "GIGACHAT_API_PERS"
	temperature    = 0.7

	// tokenLeeway makes the token refresh slightly before it really expires.
	tokenLeeway = time.Minute
	// maxResponseSize protects from unexpectedly huge response bodies.
	maxResponseSize = 1 << 20
	// requestTimeout covers the whole request, including reading a stream.
	requestTimeout = 2 * time.Minute
)

// Config describes how to reach the API.
type Config struct {
	AuthKey       string // base64 authorization key
	Model         string
	CompletionURL string
	AuthURL       string       // optional, defaults to the public OAuth endpoint
	HTTPClient    *http.Client // optional
}

// Client calls GigaChat. It is safe for concurrent use.
type Client struct {
	cfg Config

	mu        sync.Mutex // guards token and expiresAt
	token     string
	expiresAt time.Time
}

// New returns a client with defaults applied to cfg.
func New(cfg Config) *Client {
	if cfg.AuthURL == "" {
		cfg.AuthURL = defaultAuthURL
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: requestTimeout}
	}
	return &Client{cfg: cfg}
}

// StatusError is returned when the API answers with a non-2xx status.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("unexpected status %d: %s", e.Code, e.Body)
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type completionRequest struct {
	Model       string    `json:"model"`
	Temperature float32   `json:"temperature"`
	Messages    []message `json:"messages"`
	Stream      bool      `json:"stream"`
}

// chunk is one server-sent event of a streamed completion.
type chunk struct {
	Choices []struct {
		Delta message `json:"delta"`
	} `json:"choices"`
	Usage struct {
		TotalTokens int `json:"total_tokens"`
	} `json:"usage"`
}

// Complete sends the system prompt and the user text to the model and returns
// its answer. While the answer is being generated, onText (if not nil) receives
// everything produced so far. A rejected token is refreshed and the request
// retried once.
func (c *Client) Complete(ctx context.Context, system, user string, onText func(string)) (string, error) {
	body, err := json.Marshal(completionRequest{
		Model:       c.cfg.Model,
		Temperature: temperature,
		Messages: []message{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Stream: true,
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	resp, token, err := c.startCompletion(ctx, body)
	var statusErr *StatusError
	if errors.As(err, &statusErr) && statusErr.Code == http.StatusUnauthorized {
		c.invalidate(token)
		resp, _, err = c.startCompletion(ctx, body)
	}
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	answer, err := readStream(ctx, io.LimitReader(resp.Body, maxResponseSize), onText)
	if err != nil {
		return "", fmt.Errorf("read completion: %w", err)
	}
	return answer, nil
}

// startCompletion opens the response stream and reports which token it used.
// The caller closes the body.
func (c *Client) startCompletion(ctx context.Context, body []byte) (*http.Response, string, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("get access token: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.CompletionURL, bytes.NewReader(body))
	if err != nil {
		return nil, token, fmt.Errorf("create completion request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.send(req)
	if err != nil {
		return nil, token, fmt.Errorf("completion: %w", err)
	}
	return resp, token, nil
}

// readStream assembles the answer from server-sent events. A stream that ends
// without the [DONE] marker is treated as truncated.
func readStream(ctx context.Context, r io.Reader, onText func(string)) (string, error) {
	var answer strings.Builder
	var tokens int

	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxResponseSize)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			if answer.Len() == 0 {
				return "", errors.New("empty completion")
			}
			slog.InfoContext(ctx, "gigachat completion", "total_tokens", tokens)
			return answer.String(), nil
		}

		var event chunk
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return "", fmt.Errorf("decode event: %w", err)
		}
		tokens = max(tokens, event.Usage.TotalTokens)
		if len(event.Choices) == 0 || event.Choices[0].Delta.Content == "" {
			continue
		}
		answer.WriteString(event.Choices[0].Delta.Content)
		if onText != nil {
			onText(answer.String())
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", io.ErrUnexpectedEOF
}

// accessToken returns the cached OAuth token, fetching a new one when needed.
func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && time.Until(c.expiresAt) > tokenLeeway {
		return c.token, nil
	}

	form := url.Values{"scope": {oauthScope}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.AuthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("RqUID", uuid.NewString())
	req.Header.Set("Authorization", "Basic "+c.cfg.AuthKey)

	var res struct {
		AccessToken string `json:"access_token"`
		ExpiresAt   int64  `json:"expires_at"` // unix milliseconds
	}
	if err := c.do(req, &res); err != nil {
		return "", err
	}
	if res.AccessToken == "" {
		return "", errors.New("empty access token")
	}

	c.token, c.expiresAt = res.AccessToken, time.UnixMilli(res.ExpiresAt)
	return c.token, nil
}

// invalidate drops the cached token unless it has already been replaced.
func (c *Client) invalidate(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token == token {
		c.token = ""
	}
}

// send executes req and returns the response if its status is successful.
// The caller closes the body.
func (c *Client) send(req *http.Request) (*http.Response, error) {
	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
		return nil, &StatusError{Code: resp.StatusCode, Body: string(body)}
	}
	return resp, nil
}

// do executes req and decodes a successful JSON response into dst.
func (c *Client) do(req *http.Request, dst any) error {
	req.Header.Set("Accept", "application/json")

	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseSize)).Decode(dst); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}
