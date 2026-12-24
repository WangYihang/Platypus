package hostreport

import (
	_ "embed" // the texts
	"encoding/json"
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Language is one that reports can be read in.
type Language string

// The languages of the web UI.
const (
	English Language = "en-US"
	Chinese Language = "zh-CN"
)

// ParseLanguage finds the language of a tag such as zh or en-US. English is
// for no tag.
func ParseLanguage(tag string) (Language, bool) {
	switch base, _, _ := strings.Cut(strings.ToLower(tag), "-"); base {
	case "", "en":
		return English, true
	case "zh":
		return Chinese, true
	}
	return "", false
}

// Chinese texts of reports, by the English.
//
//go:embed texts/zh-CN.json
var ownJSON []byte

// Chinese words and findings of the web UI. scripts/finding_texts copies them.
//
//go:embed texts/web-ui.zh-CN.json
var webUIJSON []byte

var own = decode[map[string]string](ownJSON)

type webUITexts struct {
	Words    map[string]map[string]string            `json:"words"`
	Findings map[string]map[string]map[string]string `json:"findings"`
}

var webUI = decode[webUITexts](webUIJSON)

func decode[T any](raw []byte) T {
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(fmt.Sprintf("hostreport: %v", err))
	}
	return out
}

// t is an English text in the language, as Sprintf writes it. A text that
// the language does not have stays English.
func (l Language) t(english string, args ...any) string {
	format := english
	if s, ok := own[english]; ok && l == Chinese {
		format = s
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// word is the web UI's word for an identifier, or else the identifier with
// spaces.
func (l Language) word(group, id string) string {
	if l == Chinese {
		for _, key := range []string{id, camel(id)} {
			if w := webUI.Words[group][key]; w != "" {
				return w
			}
		}
	}
	return strings.ReplaceAll(id, "_", " ")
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

func (l Language) sectionTitle(sec *operations.ReportSection) string {
	if l == Chinese && webUI.Words["section"][sec.Section] != "" {
		return webUI.Words["section"][sec.Section]
	}
	return sec.Title
}
