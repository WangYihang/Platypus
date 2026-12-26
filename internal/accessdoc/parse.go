package accessdoc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Parsed is a document as it was read. It may be saved only without Problems.
type Parsed struct {
	Document Document
	Problems []DocProblem

	text  []byte
	lines map[string]int // by path
	// permissions and projects are the paths of the entries that gave them.
	permissions, projects map[string]string
}

// maxProblems are enough to begin with. A small text can have thousands, and
// the answer would be many times its size.
const maxProblems = 100

// Err is the error for the problems, nil without any.
func (p *Parsed) Err() error {
	if len(p.Problems) == 0 {
		return nil
	}
	sortProblems(p.Problems)
	return &Problems{List: p.Problems}
}

// Add adds a problem at path.
func (p *Parsed) Add(path, code, value string) { p.suggest(path, code, value, "") }

func (p *Parsed) suggest(path, code, value, suggestion string) {
	if len(p.Problems) == maxProblems {
		return
	}
	one := NewProblem(path, code, value)
	one.Line, one.Suggestion = p.lines[path], suggestion
	p.Problems = append(p.Problems, one)
}

// PermissionPath is the path of the entry that gives perm, "" if none does.
func (p *Parsed) PermissionPath(perm string) string { return p.permissions[perm] }

// ProjectPath is the path of the entry with slug.
func (p *Parsed) ProjectPath(slug string) string { return p.projects[slug] }

// Is reports whether body is meant as a document of kind rather than as the
// request of today, which has other fields. A field written wrongly counts as
// well, so that a limit is never taken for something to ignore.
func Is(body []byte, kind string) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return false
	}
	own := []string{"version", "kind", "projects", "hosts", "addresses", "expires_in_days"}
	if kind == KindToken {
		own = append(own, "permissions") // today's request has scopes; a role has permissions in both
	}
	for name := range fields {
		for _, own := range own {
			if strings.EqualFold(name, own) {
				return true
			}
		}
	}
	return false
}

// Parse reads a document. kind is what it must be; "" takes both. perms are
// all permissions there are.
func Parse(text []byte, kind string, perms []string) *Parsed {
	p := &Parsed{text: text, lines: map[string]int{}, permissions: map[string]string{}, projects: map[string]string{}}
	members, ok := p.members()
	if !ok {
		return p
	}
	if p.Document.Kind = p.kind(members, kind); p.Document.Kind == "" {
		return p
	}
	seen := map[string]bool{}
	for _, m := range members {
		p.member(m, seen)
	}
	for _, f := range fields {
		if f.required && f.in(p.Document.Kind) && !seen[f.name] {
			p.Add("", CodeMissing, f.name)
		}
	}
	if p.Document.Kind == KindRole && !p.Document.IsGlobal && !p.Document.IsProject {
		p.Add("", CodeNowhere, "")
	}
	p.expand(perms)
	return p
}

// member reads one field.
func (p *Parsed) member(m member, seen map[string]bool) {
	path := pointer("", m.name)
	if m.name == "$schema" {
		p.readText(path, m.value)
		return
	}
	i := slices.IndexFunc(fields, func(f field) bool { return f.name == m.name && f.in(p.Document.Kind) })
	switch {
	case i < 0:
		p.suggest(path, CodeUnknownField, m.name, closest(m.name, fieldNames(p.Document.Kind)))
	case seen[m.name]:
		one := NewProblem(path, CodeDuplicateField, m.name)
		one.Line = m.line // of the second one
		p.Problems = append(p.Problems, one)
	default:
		seen[m.name] = true
		fields[i].read(p, path, m)
	}
}

// member is a field of the object as it is in the text.
type member struct {
	name  string
	line  int
	value json.RawMessage
	start int // offset of value
}

// members are the fields of the document in their order, a double one twice.
// It reports false when the text is no object.
func (p *Parsed) members() ([]member, bool) {
	if len(p.text) > MaxBytes {
		p.Add("", CodeTooLarge, "64 KiB")
		return nil, false
	}
	var whole json.RawMessage
	err := json.Unmarshal(p.text, &whole)
	if err == nil && !utf8.Valid(p.text) {
		err = errors.New("it is not UTF-8")
	}
	if err == nil && bytes.TrimSpace(whole)[0] != '{' {
		err = errors.New("it must begin with {")
	}
	if err != nil {
		one := NewProblem("", CodeSyntax, err.Error())
		if at, ok := errors.AsType[*json.SyntaxError](err); ok {
			one.Line = p.lineOf(int(at.Offset) - 1)
		}
		p.Problems = append(p.Problems, one)
		return nil, false
	}
	// The text is valid JSON, so that nothing below fails.
	dec := json.NewDecoder(bytes.NewReader(p.text))
	_, _ = dec.Token()
	var out []member
	for dec.More() {
		name, _ := dec.Token()
		m := member{name: fmt.Sprint(name), line: p.lineOf(int(dec.InputOffset()) - 1)}
		_ = dec.Decode(&m.value)
		m.start = int(dec.InputOffset()) - len(m.value)
		if path := pointer("", m.name); p.lines[path] == 0 {
			p.lines[path] = m.line
		}
		out = append(out, m)
	}
	return out, true
}

// lineOf is the line of the byte at offset.
func (p *Parsed) lineOf(offset int) int {
	return 1 + bytes.Count(p.text[:max(0, min(offset, len(p.text)))], []byte("\n"))
}

// kind is the kind of the document, "" when it is not known.
func (p *Parsed) kind(members []member, want string) string {
	i := slices.IndexFunc(members, func(m member) bool { return m.name == "kind" })
	if i < 0 {
		if want == "" {
			p.Add("", CodeMissing, "kind")
		}
		return want // the missing field is reported with the others
	}
	got, _ := text(members[i].value)
	switch {
	case want != "" && got != want:
		p.Add("/kind", CodeWrongKind, want)
		return ""
	case got != KindRole && got != KindToken:
		p.Add("/kind", CodeWrongType, `"role" or "token"`)
		return ""
	}
	return got
}

// text is the string that raw is; false if it is something else.
func text(raw json.RawMessage) (string, bool) {
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// hidden are characters that show nothing or turn the text around them, so
// that a name looks like another one. The two joiners are of ordinary text.
func hidden(r rune) bool {
	const nonJoiner, joiner = '\u200c', '\u200d'
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) && !strings.ContainsRune("\n\t", r) && r != nonJoiner && r != joiner
}

// readText reads a string without hidden characters.
func (p *Parsed) readText(path string, raw json.RawMessage) (string, bool) {
	s, ok := text(raw)
	switch {
	case !ok:
		p.Add(path, CodeWrongType, "text")
	case strings.ContainsFunc(s, hidden):
		p.Add(path, CodeBadText, "")
		ok = false
	}
	return s, ok
}

// readList reads a list of strings, each with the line it is in.
func (p *Parsed) readList(path string, m member, each func(path, s string)) bool {
	if m.value[0] != '[' {
		p.Add(path, CodeWrongType, "a list")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(m.value))
	_, _ = dec.Token()
	for i := 0; dec.More(); i++ {
		var raw json.RawMessage
		_ = dec.Decode(&raw)
		at := pointer(path, strconv.Itoa(i))
		p.lines[at] = p.lineOf(m.start + int(dec.InputOffset()) - len(raw))
		if s, ok := p.readText(at, raw); ok {
			each(at, s)
		}
	}
	return true
}

// pointer is the JSON pointer of name below parent.
func pointer(parent, name string) string {
	return parent + "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
}
