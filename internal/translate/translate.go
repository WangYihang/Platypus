// Package translate has the languages of the web UI for what the server
// writes itself, such as alert messages and host reports.
package translate

import (
	_ "embed" // the texts of the web UI
	"encoding/json"
	"fmt"
	"strings"
)

// Language is one that the server can write. What is not Chinese is English.
type Language string

// The languages of the web UI.
const (
	English Language = "en-US"
	Chinese Language = "zh-CN"
)

// Parse finds the language of a tag such as zh or en-US. English is for no
// tag, and for one that is not known.
func Parse(tag string) (l Language, known bool) {
	switch base, _, _ := strings.Cut(strings.ToLower(tag), "-"); base {
	case "", "en":
		return English, true
	case "zh":
		return Chinese, true
	}
	return English, false
}

// Text is a text, or a format of Sprintf, in every language.
type Text struct{ english, chinese string }

// Both makes a Text. The build fails when a language is left out.
func Both(english, chinese string) Text { return Text{english, chinese} }

// In is the text in l. A format whose Chinese has another order, or leaves a
// value out, numbers its values: %[2]d.
func (t Text) In(l Language, args ...any) string {
	format := t.english
	if l == Chinese {
		format = t.chinese
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// Chinese words and findings of the web UI. scripts/finding_texts copies them.
//
//go:embed web-ui.zh-CN.json
var webUIJSON []byte

type webUITexts struct {
	Words    map[string]map[string]string            `json:"words"`
	Findings map[string]map[string]map[string]string `json:"findings"`
}

var webUI = func() (out webUITexts) {
	if err := json.Unmarshal(webUIJSON, &out); err != nil {
		panic(fmt.Sprintf("translate: %v", err))
	}
	return out
}()

// Word is the web UI's word for an identifier, or else sent.
func (l Language) Word(group, id, sent string) string {
	if l == Chinese {
		for _, key := range []string{id, camel(id)} {
			if w := webUI.Words[group][key]; w != "" {
				return w
			}
		}
	}
	return sent
}

// camel is reverse_shell as reverseShell, as the web UI names some words.
func camel(id string) string {
	parts := strings.Split(id, "_")
	for i, p := range parts[1:] {
		if p != "" {
			parts[i+1] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "")
}
