// Package corrector fixes mistakes in texts with the help of a language model.
package corrector

import "context"

const prompt = "Исправь грамматические, орфографические и пунктуационные ошибки в тексте. " +
	"Сохраняй исходный порядок слов. " +
	"Даты и факты не изменять. " +
	"Звёздочками не обрамлять. " +
	"Букву \"ё\" не менять на \"е\". " +
	"Исправь стилистику сообщения."

// Completer answers a user message according to the system prompt.
type Completer interface {
	Complete(ctx context.Context, system, user string, onText func(string)) (string, error)
}

// Corrector proofreads texts.
type Corrector struct {
	llm Completer
}

// New returns a Corrector backed by llm.
func New(llm Completer) Corrector {
	return Corrector{llm: llm}
}

// Correct returns the proofread version of text. While it is being generated,
// onText (if not nil) receives everything produced so far.
func (c Corrector) Correct(ctx context.Context, text string, onText func(string)) (string, error) {
	return c.llm.Complete(ctx, prompt, text, onText)
}
