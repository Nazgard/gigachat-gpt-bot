# AGENTS.md

## Build & Run

```bash
# Local development
go run .
go test ./...

# Docker (default Makefile targets)
make build   # docker build
make push   # docker push
make deploy # build + push
```

## Configuration

All config via CLI flags or env vars (uses `github.com/umputun/go-flags`):

| Flag | Env | Required | Default |
|------|-----|----------|---------|
| `--TgBotKey` | `TG_BOT_KEY` | Yes | - |
| `--GigachatKey` | `GIGACHAT_KEY` | Yes | - |
| `--AllowedUsers` | `ALLOWED_USERS` (comma-separated) | Yes | - |
| `--CompletionEndpoint` | `COMPLETION_ENDPOINT` | No | `https://gigachat.devices.sberbank.ru/api/v1/chat/completions` |
| `--MessageMaxSize` | `MESSAGE_MAX_SIZE` | No | 4096 |
| `--GigachatModel` | `GIGACHAT_MODEL` | No | GigaChat-2 |

Proxy (optional):
- `--ProxyEnable` / `ENABLED`
- `--ProxyAdd` / `ADDR`
- `--ProxyUser` / `USER`
- `--ProxyPass` / `PASS`

## Project Structure

- **main.go**: Entry point, wiring, graceful shutdown
- **internal/config**: Flags and env parsing
- **internal/gigachat**: GigaChat API client (OAuth token cache, completions)
- **internal/corrector**: Proofreading prompt
- **internal/telegram**: Update handler, drafts, message layout and diff, HTTP client with SOCKS5
- **vendor/**: Vendored dependencies (no go mod tidy)

## Key Implementation Details

- **Allowed users**: Telegram user IDs from `ALLOWED_USERS` / `--AllowedUsers` (comma-separated); the bot does not start if the list is missing or invalid.
- **Token auth**: OAuth token cached behind a mutex, refreshed before expiry or on 401 (`internal/gigachat`)
- **Response format**: 👀 reaction, then the corrected text with an expandable word diff; HTML diff document only when the diff exceeds one message (`compose()` in `internal/telegram/text.go`)
- **Streaming**: GigaChat SSE shown through `sendMessageDraft` (private chats only), stoppable by the user (`stopped_message_generation` update)
- **Proxy**: SOCKS5 only, Telegram traffic only (`internal/telegram/client.go`)

## Docker Registry

`cr.yandex/crpbjrij9hsbb1q5fj6s/bot-gigachat-gpt`