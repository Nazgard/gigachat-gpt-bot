package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/google/uuid"
	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/umputun/go-flags"
	"golang.org/x/net/proxy"
)

var dmp = diffmatchpatch.New()
var httpClient = http.Client{Timeout: 1 * time.Minute}
var proxyHttpClient = http.Client{Timeout: 1 * time.Minute}
var config = &Config{}
var allowedUserIds = map[int64]any{2170045: nil, 980797409: nil}
var gigachatAuthToken OAuthToken

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if _, err := flags.Parse(config); err != nil {
		log.Fatal(err)
	}

	initProxy()

	opts := []bot.Option{
		bot.WithDefaultHandler(textCorrectionHandler),
		bot.WithHTTPClient(1*time.Second, &proxyHttpClient),
	}

	b, err := bot.New(config.TgBotKey, opts...)
	if err != nil {
		panic(err.Error())
	}

	b.Start(ctx)

	select {
	case <-ctx.Done():
		return
	}
}

func initProxy() {
	if !config.Proxy.Enabled {
		return
	}
	var auth proxy.Auth
	if config.Proxy.User != "" && config.Proxy.Pass != "" {
		auth = proxy.Auth{
			User:     config.Proxy.User,
			Password: config.Proxy.Pass,
		}
	}
	dealer, err := proxy.SOCKS5("tcp", config.Proxy.Addr, &auth, proxy.Direct)
	if err != nil {
		log.Fatalf("Failed to connect to proxy: %s", err)
	}

	dealContext := func(ctx context.Context, network, address string) (net.Conn, error) {
		return dealer.Dial(network, address)
	}

	transport := &http.Transport{}
	transport.DialContext = dealContext
	log.Printf("Proxy %s enabled", config.Proxy.Addr)
}

func textCorrectionHandler(ctx context.Context, b *bot.Bot, update *models.Update) {
	_, e := allowedUserIds[update.Message.From.ID]
	if !e {
		messageParams := bot.SendMessageParams{
			ChatID: update.Message.From.ID,
			Text:   "Тебе не доступен бот",
		}
		_, err := b.SendMessage(ctx, &messageParams)
		if err != nil {
			log.Println(err.Error())
		}
		return
	}
	sourceText := update.Message.Text
	sourceTextRunes := []rune(sourceText)
	if len(sourceTextRunes) > config.MessageMaxSize {
		messageParams := bot.SendMessageParams{
			ChatID: update.Message.Chat.ID,
			Text:   fmt.Sprintf("Размер сообщения %d превышает допустимый %d", len(sourceTextRunes), config.MessageMaxSize),
		}
		_, err := b.SendMessage(ctx, &messageParams)
		if err != nil {
			log.Println(err.Error())
		}
		return
	}

	awaitMessage, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:          update.Message.Chat.ID,
		MessageThreadID: update.Message.MessageThreadID,
		Text:            "Запрос принял. Обрабатываю...",
	})
	if err != nil {
		log.Println(err.Error())
	}

	patchedText := completion(sourceText)

	editMessageParams := bot.EditMessageTextParams{
		ChatID:    update.Message.Chat.ID,
		MessageID: awaitMessage.ID,
		Text:      patchedText,
	}
	msg, err := b.EditMessageText(ctx, &editMessageParams)
	if err != nil {
		log.Println(err.Error())
	}

	diffs := dmp.DiffMain(sourceText, patchedText, false)
	html := fmt.Sprintf("<html lang=\"ru\"> <head> <meta charset=\"utf-8\"> </head> <body>%s</body> </html>", dmp.DiffPrettyHtml(diffs))

	docParams := bot.SendDocumentParams{
		ChatID:          update.Message.Chat.ID,
		Caption:         "Исправления",
		MessageThreadID: msg.MessageThreadID,
		Document: &models.InputFileUpload{
			Filename: "Исправления.html",
			Data:     bytes.NewReader([]byte(html)),
		},
	}
	_, err = b.SendDocument(ctx, &docParams)
	if err != nil {
		log.Println(err.Error())
	}
}

func completion(txt string) string {
	gigachatToken, err := getGigachatToken()
	if err != nil {
		return err.Error()
	}
	req := gptReq{
		Model:       config.GigachatModel,
		Temperature: 0.7,
		Messages: []Message{
			{
				Role: "system",
				Content: "Исправь грамматические, орфографические и пунктуационные ошибки в тексте. " +
					"Сохраняй исходный порядок слов. " +
					"Даты и факты не изменять. " +
					"Звёздочками не обрамлять. " +
					"Букву \"ё\" не менять на \"е\". " +
					"Исправь стилистику сообщения.",
			},
			{
				Role:    "user",
				Content: txt,
			},
		},
	}
	marshal, _ := json.Marshal(req)
	body := bytes.NewReader(marshal)
	httpReq, _ := http.NewRequest("POST", config.CompletionEndpoint, body)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", fmt.Sprintf("Bearer %s", gigachatToken))
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return err.Error()
	}
	log.Printf("Received gigachat response %s", bodyBytes)
	if resp.StatusCode > 299 || resp.StatusCode < 200 {
		log.Printf("Wrong response gigachat status %d", resp.StatusCode)
		return fmt.Sprintf("Gigachat ответил с ошибкой %d\n%s", resp.StatusCode, bodyBytes)
	}
	var s gptRes
	err = json.Unmarshal(bodyBytes, &s)
	if err != nil {
		return err.Error()
	}

	return fmt.Sprintf("%s\n\nTotalTokens: %d", s.Choices[0].Message.Content, s.Usage.TotalTokens)
}

func getGigachatToken() (string, error) {
	reqFnc := func() error {
		body := bytes.NewReader([]byte("scope=GIGACHAT_API_PERS"))
		req, err := http.NewRequest("POST", "https://ngw.devices.sberbank.ru:9443/api/v2/oauth", body)
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("RqUID", uuid.NewString())
		req.Header.Set("Authorization", fmt.Sprintf("Basic %s", config.GigachatKey))
		log.Println("Request token")
		res, err := httpClient.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		log.Printf("Token response %s", b)
		if res.StatusCode < 200 || res.StatusCode > 299 {
			return errors.New(fmt.Sprintf("token response wrong status code %d", res.StatusCode))
		}
		var t OAuthToken
		err = json.Unmarshal(b, &t)
		if err != nil {
			return err
		}
		gigachatAuthToken = t
		return nil
	}
	if gigachatAuthToken.AccessToken == "" {
		err := reqFnc()
		if err != nil {
			return "", err
		}
	}
	expiresAt := time.UnixMilli(gigachatAuthToken.ExpiresAt)
	if expiresAt.Compare(time.Now()) == -1 {
		err := reqFnc()
		if err != nil {
			return "", err
		}
	}
	return gigachatAuthToken.AccessToken, nil
}
