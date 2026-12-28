package hostreport

import (
	"regexp"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/shellquote"
	"github.com/WangYihang/Platypus/internal/translate"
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

// evidence of hardware, services, packages and SSH is written by the server, a detail in
// each line. That of other checks is what stands on the host.
func (w writer) evidence(f *operations.ReportFinding) string {
	kind, _, _ := strings.Cut(f.CheckID, ".")
	if kind != "hardware" && kind != "services" && kind != "package_audit" && kind != "ssh_audit" {
		return f.Evidence
	}
	lines := strings.Split(f.Evidence, "\n")
	for i, line := range lines {
		lines[i], _ = translate.Language(w.Language).Detail(line)
	}
	return strings.Join(lines, "\n")
}

func (w writer) leakText(k *operations.ReportLeak) findingText {
	return w.chinese(k.LeakID, k.Location, findingText{title: k.Title, remediation: k.Remediation})
}

// chinese is sent in Chinese by its id. What has no text there stays.
func (w writer) chinese(id, location string, sent findingText) findingText {
	texts := translate.Language(w.Language).FindingTexts(id)
	if s := texts["title"]; s != "" {
		sent.title = s
	}
	if s := texts["description"]; s != "" {
		sent.description = s + confidence(id[:strings.LastIndex(id, ".")], sent.description)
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
		if s := translate.Chinese.Note(kind + "." + m[1]); s != "" {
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
		return strings.ReplaceAll(s, shellPath, "<path>") + translate.Chinese.Note("path.not_shown")
	}
	return strings.ReplaceAll(s, shellPath, shellquote.Sh(location))
}

func (w writer) sentences(sent string, parts sentence.Text) string {
	return translate.Language(w.Language).Sentences(sent, parts)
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
