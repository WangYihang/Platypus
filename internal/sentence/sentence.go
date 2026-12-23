// Package sentence is for sentences that the server writes in English and
// the web UI shows in other languages. The UI has them by code: in the
// group "sentence" of desktop/frontend/src/i18n/locales/zh-CN/findings.json,
// which scripts/finding_texts compares with the calls of Of.
package sentence

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Sentence is what another language needs of a sentence. Values are as the
// English has them, but for a Word.
type Sentence struct {
	Code   string            `json:"code"`
	Values map[string]string `json:"values,omitempty"`

	english string
}

// Text is one or more sentences.
type Text []Sentence

// Word is a value that has a name in each language, such as a severity.
type Word struct{ ID, English string }

func (w Word) String() string { return w.English }

// Of is the English sentence of format with values, each after its name:
// Of("ssh_key_new", "New SSH key for %s", "user", user). Code, format and
// names are literals, and a code has one format.
func Of(code, format string, values ...any) Text {
	s := Sentence{Code: code}
	args := make([]any, 0, len(values)/2)
	for i := 0; i+1 < len(values); i += 2 {
		name, value := values[i].(string), values[i+1]
		if s.Values == nil {
			s.Values = map[string]string{}
		}
		s.Values[name] = fmt.Sprint(value)
		if w, ok := value.(Word); ok {
			s.Values[name] = w.ID
		}
		args = append(args, value)
	}
	s.english = fmt.Sprintf(format, args...)
	return Text{s}
}

// Finding is the title of a finding, which other languages have by its id.
func Finding(id, title string) Text {
	return Text{{Code: "finding", Values: map[string]string{"id": id}, english: title}}
}

// And is t and what follows it.
func (t Text) And(more Text) Text { return append(t[:len(t):len(t)], more...) }

// String is t in English; of a stored text only the codes are left.
func (t Text) String() string {
	parts := make([]string, len(t))
	for i, s := range t {
		parts[i] = s.english
	}
	return strings.Join(parts, " ")
}

// Cut is t with every value cut by the function cut.
func (t Text) Cut(cut func(string) string) Text {
	for _, s := range t {
		for name, value := range s.Values {
			s.Values[name] = cut(value)
		}
	}
	return t
}

// Store is v, a Text or a struct of them, as the database keeps it.
func Store(v any) (string, error) {
	raw, err := json.Marshal(v)
	if s := string(raw); err != nil || s == "null" || s == "{}" {
		return "", err
	}
	return string(raw), nil
}

// Load reads what Store made; rows of older servers have nothing.
func Load(stored string, v any) error {
	if stored == "" {
		return nil
	}
	return json.Unmarshal([]byte(stored), v)
}
