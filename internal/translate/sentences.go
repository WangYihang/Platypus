package translate

import (
	"maps"
	"regexp"
	"strings"

	"github.com/WangYihang/Platypus/internal/sentence"
)

// Findings and sentences of the server, as findingText.ts and sentence.ts of
// the web UI put them into Chinese.

// FindingTexts are the title, description and remediation of a finding in l.
// English has none: it shows what was sent.
func (l Language) FindingTexts(id string) map[string]string {
	texts := map[string]string{}
	dot := strings.LastIndex(id, ".")
	if l != Chinese || dot < 0 {
		return texts
	}
	// "cloud.aws.gitleaks.jwt" has the title of "*.jwt" and the rest of
	// "cloud.aws.gitleaks.*".
	name := id[dot+1:]
	for _, key := range []string{"*." + name, id[:dot] + ".*", id} {
		maps.Copy(texts, webUI.Findings["finding"][key])
	}
	if s, ok := texts["title"]; ok {
		texts["title"] = strings.Replace(s, "{{name}}", name, 1)
	}
	return texts
}

// Note is a note on findings in l, "" when it has none.
func (l Language) Note(id string) string {
	if l != Chinese {
		return ""
	}
	return webUI.Findings["note"][id]["text"]
}

var placeholder = regexp.MustCompile(`{{\w+}}`)

// Sentences is sent in l by its codes; as it was sent when a code or a value
// is not known.
func (l Language) Sentences(sent string, parts sentence.Text) string {
	if l != Chinese || len(parts) == 0 {
		return sent
	}
	var out strings.Builder
	whole := true
	for _, p := range parts {
		s := webUI.Findings["sentence"][p.Code]["text"]
		if p.Code == "finding" {
			s = l.FindingTexts(p.Values["id"])["title"]
		}
		whole = whole && s != ""
		out.WriteString(placeholder.ReplaceAllStringFunc(s, func(name string) string {
			name = strings.Trim(name, "{}")
			value, ok := p.Values[name]
			whole = whole && ok
			if p.Code == "item_new" {
				value, _ = l.ChangeTitle(value)
				return value
			}
			return l.valueWord(name, value)
		}))
	}
	if !whole {
		return sent
	}
	return out.String()
}

// times is how often, after an address.
var times = regexp.MustCompile(` \((\d+)\)`)

// valueWord is a value that is a word itself, a list or a detail.
func (l Language) valueWord(name, value string) string {
	switch name {
	case "finding":
		if t := l.FindingTexts(value)["title"]; t != "" {
			return t
		}
	case "detail":
		text, _ := l.Detail(value)
		return text
	case "reason", "error":
		// Often text of a program, which must stay whole.
		text, _ := chineseDetail(value)
		return text
	case "names", "hosts":
		return strings.ReplaceAll(value, ", ", "、")
	case "addresses":
		return times.ReplaceAllString(strings.ReplaceAll(value, ", ", "、"), "（$1 次）")
	}
	return l.Word("value_"+name, value, value)
}
