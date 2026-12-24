package accessdoc

import (
	"slices"
	"strings"
)

// readPermissions keeps the entries as they are; expand checks them.
func (p *Parsed) readPermissions(path string, m member) {
	n := len(p.Problems)
	ok := p.readList(path, m, func(at, s string) {
		p.Document.Permissions = append(p.Document.Permissions, s)
		if p.permissions[s] == "" {
			p.permissions[s] = at
		}
	})
	if ok && len(p.Document.Permissions) == 0 && len(p.Problems) == n && p.Document.Kind == KindToken {
		p.Add(path, CodeEmpty, "permissions")
	}
}

// expand writes the patterns out, files:* as every permission for files
// there is now, and refuses what is no permission.
func (p *Parsed) expand(all []string) {
	var out []string
	for _, s := range p.Document.Permissions {
		at := p.permissions[s]
		if slices.Contains(all, s) {
			out = append(out, s)
			continue
		}
		if !strings.Contains(s, "*") {
			p.suggest(at, CodeUnknownPermission, s, closest(s, all))
			continue
		}
		matches := matching(s, all)
		if len(matches) == 0 {
			p.Add(at, CodeBadPattern, s)
		}
		for _, m := range matches {
			if p.permissions[m] == "" {
				p.permissions[m] = at
			}
		}
		out = append(out, matches...)
	}
	slices.Sort(out)
	p.Document.Permissions = slices.Compact(out)
}

// matching are the permissions that the pattern means: none if it is not
// one kind and an asterisk.
func matching(pattern string, all []string) []string {
	kind, ok := strings.CutSuffix(pattern, ":*")
	if !ok || strings.ContainsAny(kind, "*:") {
		return nil
	}
	var out []string
	for _, s := range all {
		if strings.HasPrefix(s, kind+":") {
			out = append(out, s)
		}
	}
	return out
}
