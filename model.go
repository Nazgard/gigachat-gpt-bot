package main

type Config struct {
	CompletionEndpoint string `long:"CompletionEndpoint" default:"https://gigachat.devices.sberbank.ru/api/v1/chat/completions" env:"COMPLETION_ENDPOINT" description:"url for completions"`
	TgBotKey           string `long:"TgBotKey" env:"TG_BOT_KEY" description:"private key for tg bot"`
	GigachatKey        string `long:"GigachatKey" env:"GIGACHAT_KEY" description:"private key for gigachat in base64"`
	MessageMaxSize     int    `long:"MessageMaxSize" env:"MESSAGE_MAX_SIZE" default:"4096" description:"telegram message max size"`
	GigachatModel      string `long:"GigachatModel" env:"GIGACHAT_MODEL" default:"GigaChat-2" description:"LLM model"`
	Proxy              Proxy  `long:"Proxy" env:"PROXY" description:"PROXY"`
}

type OAuthToken struct {
	AccessToken string `json:"access_token"`
	ExpiresAt   int64  `json:"expires_at"`
}

type gptReq struct {
	Model       string    `json:"model"`
	Temperature float32   `json:"temperature"`
	Messages    []Message `json:"messages"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type gptRes struct {
	Choices []Choice `json:"Choices"`
	Usage   Usage    `json:"usage"`
	Created int64    `json:"created"`
}

type Choice struct {
	Message Message `json:"message"`
	Status  string  `json:"status"`
}

type Usage struct {
	PromptTokens     int32 `json:"prompt_tokens"`
	TotalTokens      int32 `json:"total_tokens"`
	CompletionTokens int32 `json:"completion_tokens"`
	SystemTokens     int32 `json:"system_tokens"`
}

type Proxy struct {
	Enabled bool   `long:"ProxyEnable" env:"ENABLED" description:"Proxy is enabled"`
	Addr    string `long:"ProxyAdd" env:"ADDR" description:"Proxy addr"`
	User    string `long:"ProxyUser" env:"USER" description:"Proxy user"`
	Pass    string `long:"ProxyPass" env:"PASS" description:"Proxy pass"`
}
