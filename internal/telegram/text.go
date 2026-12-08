package telegram

import (
	"html"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"
	"github.com/sergi/go-diff/diffmatchpatch"
)

const (
	// messageLimit is the maximum length of one Telegram message in characters.
	messageLimit = 4096
	// copyLimit is the maximum length of the text behind a copy button.
	copyLimit = 256

	titleChanges   = "Что исправлено"
	titleUnchanged = "✅ Ошибок не нашлось"
)

// answer is one message to send.
type answer struct {
	text      string
	parseMode models.ParseMode
	copyText  string // adds a copy button when not empty
}

// compose lays out the corrected text and the list of changes as messages.
// Short texts get a copy button, longer ones a code block that is copied by a
// tap. needFile reports that the changes are too long to be shown in the chat.
func compose(original, corrected string) (answers []answer, needFile bool) {
	short := utf8.RuneCountInString(corrected) <= copyLimit

	for _, part := range split(corrected, messageLimit) {
		a := answer{text: html.EscapeString(part), parseMode: models.ParseModeHTML}
		if short {
			a.copyText = part
		} else {
			a.text = "<pre>" + a.text + "</pre>"
		}
		answers = append(answers, a)
	}

	note, size := titleUnchanged, utf8.RuneCountInString(titleUnchanged)
	if strings.TrimSpace(original) != strings.TrimSpace(corrected) {
		markup, visible := markChanges(original, corrected)
		note = "<blockquote expandable><b>" + titleChanges + "</b>\n" + markup + "</blockquote>"
		size = utf8.RuneCountInString(titleChanges) + 1 + visible
	}

	const separator = "\n\n"
	switch {
	case size > messageLimit:
		return answers, true
	case len(answers) == 1 && utf8.RuneCountInString(corrected)+len(separator)+size <= messageLimit:
		answers[0].text += separator + note
	default:
		answers = append(answers, answer{text: note, parseMode: models.ParseModeHTML})
	}
	return answers, false
}

// markChanges returns Telegram HTML with removed words struck through and added
// words underlined, along with the number of characters the user will see.
func markChanges(original, corrected string) (markup string, visible int) {
	var out strings.Builder
	var previous diffmatchpatch.Operation

	for _, d := range diffWords(original, corrected) {
		// Keep a removed word and its replacement visually apart.
		if previous == diffmatchpatch.DiffDelete && d.Type == diffmatchpatch.DiffInsert {
			out.WriteByte(' ')
			visible++
		}
		previous = d.Type
		visible += utf8.RuneCountInString(d.Text)

		text := html.EscapeString(d.Text)
		switch d.Type {
		case diffmatchpatch.DiffDelete:
			out.WriteString("<s>" + text + "</s>")
		case diffmatchpatch.DiffInsert:
			out.WriteString("<u>" + text + "</u>")
		default:
			out.WriteString(text)
		}
	}
	return out.String(), visible
}

// diffWords compares texts word by word: a character diff is unreadable in chat.
func diffWords(original, corrected string) []diffmatchpatch.Diff {
	// Every distinct token is encoded as one rune, starting above the surrogates.
	const base = 0xE000
	var tokens []string
	codes := make(map[string]rune)

	encode := func(text string) []rune {
		var encoded []rune
		for _, token := range tokenize(text) {
			code, ok := codes[token]
			if !ok {
				code = base + rune(len(tokens))
				codes[token] = code
				tokens = append(tokens, token)
			}
			encoded = append(encoded, code)
		}
		return encoded
	}

	dmp := diffmatchpatch.New()
	diffs := dmp.DiffCleanupSemantic(dmp.DiffMainRunes(encode(original), encode(corrected), false))

	for i := range diffs {
		var text strings.Builder
		for _, code := range diffs[i].Text {
			text.WriteString(tokens[code-base])
		}
		diffs[i].Text = text.String()
	}
	return diffs
}

// tokenize splits text into words, runs of spaces and single other characters.
func tokenize(text string) []string {
	kind := func(r rune) int {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			return 1
		case unicode.IsSpace(r):
			return 2
		default:
			return 0
		}
	}

	var tokens []string
	start, current := 0, -1
	for i, r := range text {
		k := kind(r)
		if i > 0 && (k == 0 || k != current) {
			tokens = append(tokens, text[start:i])
			start = i
		}
		current = k
	}
	if text != "" {
		tokens = append(tokens, text[start:])
	}
	return tokens
}

// renderDiff returns a standalone HTML page highlighting the changes.
func renderDiff(original, corrected string) string {
	dmp := diffmatchpatch.New()
	diffs := dmp.DiffMain(original, corrected, false)
	return "<!DOCTYPE html><html lang='ru'><head><meta charset='utf-8'></head><body>" +
		dmp.DiffPrettyHtml(diffs) +
		"</body></html>"
}

// split cuts text into parts of at most limit runes, preferring to break
// at a newline, then at any space. Blank parts are dropped.
func split(text string, limit int) []string {
	var parts []string
	add := func(part []rune) {
		if s := strings.TrimSpace(string(part)); s != "" {
			parts = append(parts, s)
		}
	}

	runes := []rune(text)
	for len(runes) > limit {
		window := runes[:limit]
		cut := lastIndex(window, func(r rune) bool { return r == '\n' })
		if cut <= 0 {
			cut = lastIndex(window, unicode.IsSpace)
		}
		if cut <= 0 {
			cut = limit
		}
		add(runes[:cut])
		runes = runes[cut:]
	}
	add(runes)

	return parts
}

func lastIndex(runes []rune, match func(rune) bool) int {
	for i, r := range slices.Backward(runes) {
		if match(r) {
			return i
		}
	}
	return -1
}
