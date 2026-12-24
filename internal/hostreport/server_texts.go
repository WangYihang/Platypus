package hostreport

import (
	"regexp"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/shellquote"
)

// Findings and sentences of the server, as findingText.ts and sentence.ts of
// the web UI put them into Chinese.

type findingText struct{ title, description, remediation string }

func (w writer) findingText(f *operations.ReportFinding) findingText {
	id := f.FindingID
	if id == "" { // a report from before it was stored
		id = f.CheckID
	}
	return w.chinese(id, "", findingText{f.Title, f.Description, f.Remediation})
}

func (w writer) leakText(k *operations.ReportLeak) findingText {
	return w.chinese(k.LeakID, k.Location, findingText{title: k.Title, remediation: k.Remediation})
}

// chinese is sent in Chinese by its id. What has no text there stays.
func (w writer) chinese(id, location string, sent findingText) findingText {
	dot := strings.LastIndex(id, ".")
	if w.Language != Chinese || dot < 0 {
		return sent
	}
	kind, name := id[:dot], id[dot+1:]
	texts := map[string]string{}
	// "cloud.aws.gitleaks.jwt" has the title of "*.jwt" and the rest of
	// "cloud.aws.gitleaks.*".
	for _, key := range []string{"*." + name, kind + ".*", id} {
		for field, s := range webUI.Findings["finding"][key] {
			texts[field] = s
		}
	}
	if s := texts["title"]; s != "" {
		sent.title = strings.Replace(s, "{{name}}", name, 1)
	}
	if s := texts["description"]; s != "" {
		sent.description = s + confidence(kind, sent.description)
	}
	if s := texts["remediation"]; s != "" {
		sent.remediation = remedy(s, location)
	}
	return sent
}

var confidenceNote = regexp.MustCompile(`^Confidence: (\w+)`)

// confidence is the note on how sure the server is, with which it ends a
// description.
func confidence(kind, description string) string {
	_, said, found := strings.Cut(description, "\n\n")
	if !found {
		return ""
	}
	if m := confidenceNote.FindStringSubmatch(said); m != nil {
		if s := webUI.Findings["note"][kind+"."+m[1]]["text"]; s != "" {
			said = s
		}
	}
	return "\n\n" + said
}

var lineNumber = regexp.MustCompile(`:\d+$`)

func remedy(s, location string) string {
	const shellPath = "{{shellPath}}"
	if !strings.Contains(s, shellPath) {
		return strings.Replace(s, "{{path}}", lineNumber.ReplaceAllString(location, ""), 1)
	}
	if location == "" || location != showInvisible(location) {
		return strings.ReplaceAll(s, shellPath, "<path>") + webUI.Findings["note"]["path.not_shown"]["text"]
	}
	return strings.ReplaceAll(s, shellPath, shellquote.Sh(location))
}

var placeholder = regexp.MustCompile(`{{\w+}}`)

// sentences is sent in Chinese by its codes; as it was sent when a code or a
// value is not known.
func (w writer) sentences(sent string, parts sentence.Text) string {
	if w.Language != Chinese || len(parts) == 0 {
		return sent
	}
	var out strings.Builder
	whole := true
	for _, p := range parts {
		s := webUI.Findings["sentence"][p.Code]["text"]
		if p.Code == "finding" {
			s = w.chinese(p.Values["id"], "", findingText{}).title
		}
		whole = whole && s != ""
		out.WriteString(placeholder.ReplaceAllStringFunc(s, func(name string) string {
			name = strings.Trim(name, "{}")
			value, ok := p.Values[name]
			whole = whole && ok
			return w.valueWord(name, value)
		}))
	}
	if !whole {
		return sent
	}
	return out.String()
}

// valueWord is a value that is a word itself.
func (w writer) valueWord(name, value string) string {
	if name == "finding" {
		if t := w.chinese(value, "", findingText{}).title; t != "" {
			return t
		}
	}
	if s := webUI.Words["value_"+name][value]; s != "" {
		return s
	}
	return value
}

// notes are what a section says about its data.
func (w writer) notes(sec *operations.ReportSection) []string {
	out := make([]string, len(sec.Notes))
	for i, n := range sec.Notes {
		out[i] = n
		if i < len(sec.NoteTexts) {
			out[i] = w.sentences(n, sec.NoteTexts[i])
		}
	}
	return out
}
