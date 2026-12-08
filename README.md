# gigachat-gpt-bot

Telegram-бот, который исправляет грамматические, орфографические и пунктуационные ошибки в тексте с помощью [GigaChat](https://developers.sber.ru/docs/ru/gigachat/overview).

Вы отправляете боту сообщение, он ставит на него реакцию 👀 и отвечает исправленным текстом.

- Под текстом есть свёрнутый блок «Что исправлено»: удалённое зачёркнуто, добавленное подчёркнуто. Если правки не помещаются в сообщение, они приходят HTML-файлом.
- Текст до 256 символов копируется кнопкой, более длинный приходит блоком кода и копируется нажатием.
- В личном чате ответ печатается по мере генерации, и её можно остановить.

## Запуск

Нужны Go 1.27+, токен Telegram-бота и ключ авторизации GigaChat (base64).

Задайте ключи и список пользователей:

```powershell
$env:TG_BOT_KEY = "<токен бота>"
```

```powershell
$env:GIGACHAT_KEY = "<ключ GigaChat>"
```

```powershell
$env:ALLOWED_USERS = "<Telegram ID через запятую>"
```

Запустите бота:

```powershell
go run .
```

API GigaChat использует сертификаты НУЦ Минцифры. Docker-образ добавляет их сам, а при локальном запуске корневой сертификат нужно установить в системе.

### Docker

```powershell
docker build -t gigachat-gpt-bot .
```

```powershell
docker run -d -e TG_BOT_KEY -e GIGACHAT_KEY -e ALLOWED_USERS gigachat-gpt-bot
```

Вместо этого настройки можно хранить в файле: скопируйте [.env.example](.env.example) в `.env`, заполните и передайте контейнеру. Сам бот файл `.env` не читает.

```powershell
docker run -d --env-file .env gigachat-gpt-bot
```

`make deploy` собирает образ и отправляет его в Yandex Container Registry.

## Настройки

Параметры задаются флагами или переменными окружения.

| Флаг | Переменная | По умолчанию |
|------|------------|--------------|
| `--TgBotKey` | `TG_BOT_KEY` | обязателен |
| `--GigachatKey` | `GIGACHAT_KEY` | обязателен |
| `--AllowedUsers` | `ALLOWED_USERS` | обязателен, см. [Доступ](#доступ) |
| `--CompletionEndpoint` | `COMPLETION_ENDPOINT` | `https://gigachat.devices.sberbank.ru/api/v1/chat/completions` |
| `--GigachatModel` | `GIGACHAT_MODEL` | `GigaChat-2` |
| `--MessageMaxSize` | `MESSAGE_MAX_SIZE` | `4096` |

SOCKS5-прокси для Telegram (необязательно):

| Флаг | Переменная | Назначение |
|------|------------|------------|
| `--ProxyEnable` | `ENABLED` | включить прокси |
| `--ProxyAdd` | `ADDR` | адрес прокси |
| `--ProxyUser` | `USER` | логин |
| `--ProxyPass` | `PASS` | пароль |

В Windows флаги пишутся через `/`, например `/ProxyEnable`.

## Доступ

Бот отвечает только пользователям из списка `ALLOWED_USERS`: это их Telegram ID через запятую. Чтобы добавить пользователя, допишите его ID и перезапустите бота.
