package accessdoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/optoken"
)

// field is a field of the document. The parser and the schema both come
// from this list, so that they agree.
type field struct {
	name     string
	kind     string // "" for both
	required bool
	about    string
	schema   map[string]any
	read     func(p *Parsed, path string, m member)
}

func (f field) in(kind string) bool { return f.kind == "" || f.kind == kind }

func fieldNames(kind string) []string {
	var out []string
	for _, f := range fields {
		if f.in(kind) {
			out = append(out, f.name)
		}
	}
	return out
}

var fields = []field{
	{
		name: "version", required: true, about: "The version of this format.",
		schema: map[string]any{"const": Version},
		read: func(p *Parsed, path string, m member) {
			if string(m.value) != fmt.Sprint(Version) {
				p.Add(path, CodeWrongVersion, fmt.Sprint(Version))
			}
		},
	},
	{
		name: "kind", required: true, about: "What this describes.",
		schema: map[string]any{"type": "string"},
		read:   func(*Parsed, string, member) {}, // Parsed.kind read it
	},
	{
		name: "slug", kind: KindRole, required: true, about: "The name of the role for programs. It never changes.",
		schema: map[string]any{"type": "string", "minLength": 1},
		read:   func(p *Parsed, path string, m member) { p.Document.Slug = p.readName(path, "slug", m) },
	},
	{
		name: "name", required: true, about: "The name people see.",
		schema: map[string]any{"type": "string", "minLength": 1},
		read:   func(p *Parsed, path string, m member) { p.Document.Name = p.readName(path, "name", m) },
	},
	{
		name: "description", about: "What it is for.",
		schema: map[string]any{"type": "string"},
		read:   func(p *Parsed, path string, m member) { p.Document.Description, _ = p.readText(path, m.value) },
	},
	{
		name: "is_global", kind: KindRole, about: "Users can have the role on the whole server.",
		schema: map[string]any{"type": "boolean"},
		read:   func(p *Parsed, path string, m member) { p.Document.IsGlobal = p.readBool(path, m) },
	},
	{
		name: "is_project", kind: KindRole, about: "Users can have the role in a project.",
		schema: map[string]any{"type": "boolean"},
		read:   func(p *Parsed, path string, m member) { p.Document.IsProject = p.readBool(path, m) },
	},
	{
		name: "host_user", kind: KindRole,
		about:  "The user of the hosts, such as deploy, as whom people with the role run commands and open files. Without it, the user of the agent, often root. Only for a role in projects.",
		schema: map[string]any{"type": "string", "minLength": 1},
		read:   func(p *Parsed, path string, m member) { p.Document.HostUser = p.readHostUser(path, m) },
	},
	{
		name: "projects", kind: KindToken, required: true,
		about: `The slugs of the projects the token works in, or "all": every project of its owner, also later ones.`,
		schema: map[string]any{"oneOf": []any{
			map[string]any{"const": "all"},
			map[string]any{"type": "array", "minItems": 1, "maxItems": MaxProjects, "items": map[string]any{"type": "string"}},
		}},
		read: (*Parsed).readProjects,
	},
	{
		name: "addresses", kind: KindToken,
		about: "Where the token may be used from: addresses and ranges, such as 203.0.113.0/24. Without it, from anywhere.",
		schema: map[string]any{
			"type": "array", "minItems": 1, "maxItems": MaxAddresses, "items": map[string]any{"type": "string"},
		},
		read: (*Parsed).readAddresses,
	},
	{
		name: "permissions", required: true,
		about:  "What it allows. files:* is every permission for files there is when it is saved.",
		schema: map[string]any{"type": "array"}, // the items are added with the permissions
		read:   (*Parsed).readPermissions,
	},
	{
		name: "expires_in_days", kind: KindToken, about: "How long a new token works; 90 without it.",
		schema: map[string]any{"type": "integer", "minimum": 1, "maximum": MaxDays},
		read: func(p *Parsed, path string, m member) {
			d := &p.Document.ExpiresInDays
			if strings.Trim(string(m.value), "-0123456789") != "" {
				p.Add(path, CodeWrongType, "a whole number")
			} else if json.Unmarshal(m.value, d) != nil || *d < 1 || *d > MaxDays {
				p.Add(path, CodeOutOfRange, fmt.Sprintf("1 to %d", MaxDays))
				*d = 0
			}
		},
	},
}

func (p *Parsed) readName(path, name string, m member) string {
	s, ok := p.readText(path, m.value)
	s = strings.TrimSpace(s)
	if ok && s == "" {
		p.Add(path, CodeEmpty, name)
	}
	return s
}

// readHostUser does not take an empty text for no user: that would be more.
func (p *Parsed) readHostUser(path string, m member) string {
	s, ok := p.readText(path, m.value)
	if ok && !hostuser.ValidName(s) {
		p.Add(path, CodeWrongType, "the name of a user, not a number")
	}
	return s
}

func (p *Parsed) readBool(path string, m member) bool {
	s := string(m.value)
	if s != "true" && s != "false" {
		p.Add(path, CodeWrongType, "true or false")
	}
	return s == "true"
}

func (p *Parsed) readProjects(path string, m member) {
	d := &p.Document
	if m.value[0] == '"' {
		s, _ := text(m.value)
		if d.AllProjects = s == "all"; !d.AllProjects {
			p.Add(path, CodeWrongType, `"all" or a list of slugs`)
		}
		return
	}
	if !p.readList(path, m, func(at, slug string) {
		if !slices.Contains(d.Projects, slug) {
			d.Projects = append(d.Projects, slug)
			p.projects[slug] = at
		}
	}) {
		return
	}
	switch {
	case len(d.Projects) == 0:
		p.Add(path, CodeEmpty, "projects")
	case len(d.Projects) > MaxProjects:
		p.Add(path, CodeTooLarge, fmt.Sprintf("%d projects", MaxProjects))
	}
	slices.Sort(d.Projects)
}

func (p *Parsed) readAddresses(path string, m member) {
	d := &p.Document
	if !p.readList(path, m, func(at, s string) {
		if as := p.readAddress(at, s); as != "" && !slices.Contains(d.Addresses, as) {
			d.Addresses = append(d.Addresses, as)
		}
	}) {
		return
	}
	switch {
	case string(bytes.TrimSpace(m.value[1:len(m.value)-1])) == "":
		p.Add(path, CodeEmpty, "addresses")
	case len(d.Addresses) > MaxAddresses:
		p.Add(path, CodeTooLarge, fmt.Sprintf("%d addresses", MaxAddresses))
	}
	slices.Sort(d.Addresses)
}

// readAddress is s in its usual spelling, or "" with a problem. A range that
// begins in its middle, such as 203.0.113.7/24, is not made larger quietly.
func (p *Parsed) readAddress(at, s string) string {
	r, ok := optoken.ParseAddress(s)
	switch {
	case !ok:
		p.Add(at, CodeBadAddress, s)
		return ""
	case !strings.Contains(s, "/"):
		return r.Addr().String()
	case r != r.Masked():
		p.suggest(at, CodeBadAddress, s, r.Masked().String())
		return ""
	}
	return r.String()
}
