package telegram

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type fakeSender struct {
	calls []string
}

func (f *fakeSender) SendMessage(_ context.Context, p *bot.SendMessageParams) (*models.Message, error) {
	call := "send: " + p.Text
	if p.ReplyMarkup != nil {
		call += " [copy]"
	}
	f.calls = append(f.calls, call)
	return &models.Message{}, nil
}

func (f *fakeSender) SendMessageDraft(_ context.Context, p *bot.SendMessageDraftParams) (bool, error) {
	f.calls = append(f.calls, "draft "+p.DraftID+": "+p.Text)
	return true, nil
}

func (f *fakeSender) SendDocument(context.Context, *bot.SendDocumentParams) (*models.Message, error) {
	f.calls = append(f.calls, "document")
	return &models.Message{}, nil
}

func (f *fakeSender) SetMessageReaction(_ context.Context, p *bot.SetMessageReactionParams) (bool, error) {
	call := "unreact"
	if len(p.Reaction) > 0 {
		call = "react " + p.Reaction[0].ReactionTypeEmoji.Emoji
	}
	f.calls = append(f.calls, call)
	return true, nil
}

type correctorFunc func(context.Context, func(string)) (string, error)

func (f correctorFunc) Correct(ctx context.Context, _ string, onText func(string)) (string, error) {
	return f(ctx, onText)
}

func textUpdate(userID int64, chat models.ChatType, text string) *models.Update {
	return &models.Update{Message: &models.Message{
		ID:   7,
		From: &models.User{ID: userID},
		Chat: models.Chat{ID: userID, Type: chat},
		Text: text,
	}}
}

func TestHandle(t *testing.T) {
	const private, group = models.ChatTypePrivate, models.ChatTypeGroup

	fixed := correctorFunc(func(_ context.Context, onText func(string)) (string, error) {
		if onText != nil {
			onText("При")
		}
		return "Привет", nil
	})
	failing := correctorFunc(func(context.Context, func(string)) (string, error) {
		return "", errors.New("secret details")
	})
	result := "send: Привет\n\n<blockquote expandable><b>Что исправлено</b>\n<s>превет</s> <u>Привет</u></blockquote> [copy]"

	tests := []struct {
		name      string
		update    *models.Update
		corrector Corrector
		want      []string
	}{
		{"no message", &models.Update{}, fixed, nil},
		{"no text", textUpdate(1, private, ""), fixed, nil},
		{"stranger", textUpdate(2, private, "превет"), fixed, []string{"send: " + textAccessDenied}},
		{"too long", textUpdate(1, private, "абвгдежзикл"), fixed, []string{"send: Размер сообщения 11 превышает допустимый 10"}},
		{"private", textUpdate(1, private, "превет"), fixed, []string{"react 👀", "draft 7: При", result}},
		{"group has no draft", textUpdate(1, group, "превет"), fixed, []string{"react 👀", result}},
		{"failure", textUpdate(1, private, "превет"), failing, []string{"react 👀", "send: " + textFailed}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHandler(Options{AllowedUsers: []int64{1}, MaxInputSize: 10, Corrector: tt.corrector})
			s := &fakeSender{}

			h.handle(context.Background(), s, tt.update)

			if !slices.Equal(s.calls, tt.want) {
				t.Errorf("calls = %q, want %q", s.calls, tt.want)
			}
		})
	}
}

func TestHandleStop(t *testing.T) {
	started := make(chan struct{})
	endless := correctorFunc(func(ctx context.Context, _ func(string)) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	})
	h := newHandler(Options{AllowedUsers: []int64{1}, MaxInputSize: 10, Corrector: endless})
	s := &fakeSender{}

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.handle(context.Background(), s, textUpdate(1, models.ChatTypePrivate, "превет"))
	}()
	<-started

	h.handle(context.Background(), &fakeSender{}, &models.Update{
		StoppedMessageGeneration: &models.MessageGenerationStopped{Chat: models.Chat{ID: 1}, DraftID: 7},
	})

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("generation was not stopped")
	}
	if want := []string{"react 👀", "unreact"}; !slices.Equal(s.calls, want) {
		t.Errorf("calls = %q, want %q", s.calls, want)
	}
}

func TestCompose(t *testing.T) {
	long := strings.Repeat("а ", 200)
	huge := strings.Repeat("б ", 3000)

	tests := []struct {
		name, original, corrected string
		messages                  int
		needFile                  bool
		contains                  string
	}{
		{"unchanged", "Всё верно <тут>", "Всё верно <тут>", 1, false, "Всё верно &lt;тут&gt;\n\n" + titleUnchanged},
		{"long uses code block", long, long, 1, false, "<pre>"},
		{"punctuation", "да конечно", "да, конечно", 1, false, "да<u>,</u> конечно"},
		{"changes too long", huge, strings.ReplaceAll(huge, "б", "в"), 2, true, "<pre>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answers, needFile := compose(tt.original, tt.corrected)

			if len(answers) != tt.messages || needFile != tt.needFile {
				t.Fatalf("compose() = %d messages, needFile %v", len(answers), needFile)
			}
			if !strings.Contains(answers[0].text, tt.contains) {
				t.Errorf("text = %q, want it to contain %q", answers[0].text, tt.contains)
			}
		})
	}
}

func TestSplit(t *testing.T) {
	tests := []struct {
		name, text string
		want       []string
	}{
		{"short", "привет", []string{"привет"}},
		{"newline first", "ab\ncd ef", []string{"ab", "cd ef"}},
		{"space", "abc def ghi", []string{"abc", "def", "ghi"}},
		{"no spaces", "абвгдежзик", []string{"абвгдеж", "зик"}},
		{"blank", "   ", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := split(tt.text, 7); !slices.Equal(got, tt.want) {
				t.Errorf("split(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func TestHTTPClientHidesToken(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:1/botSECRET/getMe", nil)
	if err != nil {
		t.Fatal(err)
	}

	_, err = httpClient{&http.Client{Timeout: time.Second}}.Do(req)
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("Do() error = %v, want an error without the token", err)
	}
}
