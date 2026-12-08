# AGENTS.md

## Build & Run

```bash
# Local development
go run .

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
| `--CompletionEndpoint` | `COMPLETION_ENDPOINT` | No | `https://gigachat.devices.sberbank.ru/api/v1/chat/completions` |
| `--MessageMaxSize` | `MESSAGE_MAX_SIZE` | No | 4096 |
| `--GigachatModel` | `GIGACHAT_MODEL` | No | GigaChat-2 |

Proxy (optional):
- `--ProxyEnable` / `ENABLED`
- `--ProxyAdd` / `ADDR`
- `--ProxyUser` / `USER`
- `--ProxyPass` / `PASS`

## Project Structure

- **main.go**: Entry point, bot handler, GigaChat API calls, proxy setup
- **model.go**: Config struct and API request/response types
- **vendor/**: Vendored dependencies (no go mod tidy)

## Key Implementation Details

- **Allowed users**: Hardcoded in `NewApp()` in main.go (`allowedUsers` map). Add new users by editing this map.
- **Token auth**: OAuth token cached with expiry check (`getGigachatToken()` in main.go)
- **Response format**: Replies with corrected text + HTML diff document
- **Proxy**: SOCKS5 only (`initProxy()` in main.go)

## Docker Registry

`cr.yandex/crpbjrij9hsbb1q5fj6s/bot-gigachat-gpt`