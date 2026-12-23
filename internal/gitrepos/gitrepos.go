// Package gitrepos holds the Git repositories of a host as the server keeps
// them (#448), and the rules that turn them into findings. The collector
// reads files of the repositories and does not run git. Collecting is
// internal/inventory's job.
package gitrepos

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Types of repositories, in the order the UI lists them.
var Types = []string{"normal", "bare", "worktree"}

// Traits of a repository that are no problem.
var Traits = []string{"shallow", "submodules", "hooks", "runs_programs"}

// Signs of the collector that a rule judges.
const (
	signCredentialHeader = "credential_header" //nolint:gosec // G101: a name of a flag
	signWritable         = "writable_by_others"
)

// webRoot is what web servers usually serve.
const webRoot = "/var/www"

// Repository is what the files of a repository say.
type Repository struct {
	Type string `json:"type" enums:"normal,bare,worktree" jsonschema:"normal, bare or worktree."`
	Path string `json:"path"`
	Main string `json:"main,omitempty" jsonschema:"The repository a worktree belongs to."`
	User string `json:"user" jsonschema:"Whose home it is in; empty elsewhere."`
	// Owner is the account that owns it, empty when there is none.
	Owner string `json:"owner"`
	// UID is missing when the agent does not report owners.
	UID    *uint32 `json:"uid,omitempty"`
	Mode   uint32  `json:"mode"`
	Branch string  `json:"branch" jsonschema:"Empty when a commit is checked out and no branch."`
	Commit string  `json:"commit" jsonschema:"Empty when there is none yet."`
	// Upstream is what the branch follows, such as origin/main.
	Upstream string `json:"upstream,omitempty"`
	// InSync is missing when it is not known.
	InSync *bool  `json:"in_sync,omitempty" jsonschema:"The branch is at the commit its upstream had at the last fetch. Missing when not known."`
	State  string `json:"state,omitempty" jsonschema:"What was begun and not ended: merge, rebase, cherry-pick, revert or bisect."`
	// Remotes are at most 20.
	Remotes []Remote `json:"remotes"`
	Traits  []string `json:"traits" jsonschema:"shallow, submodules, hooks (active ones), runs_programs (its configuration names programs that git runs)."`
	// ChangedUnix is when HEAD last moved.
	ChangedUnix int64               `json:"changed_unix,omitempty" jsonschema:"When HEAD last moved, by a commit, checkout or pull."`
	FetchedUnix int64               `json:"fetched_unix,omitempty"`
	Flags       []storage.AuditFlag `json:"flags" jsonschema:"Rules that apply, with their severity: a check_id of the findings without git_repositories."`
}

// Remote is another repository this one knows.
type Remote struct {
	Name       string `json:"name"`
	URL        string `json:"url" jsonschema:"Without user name, password, query and fragment."`
	Credential bool   `json:"credential" jsonschema:"The configuration on the host has a password or token in it. It was not sent."`
}

// Item reads what the collector says about a repository and judges it.
func Item(raw json.RawMessage) (*storage.AuditItem, error) {
	var in struct {
		Repository
		Flags []string `json:"flags"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	r := &in.Repository
	if r.Remotes == nil {
		r.Remotes = []Remote{}
	}
	r.Traits, r.Flags = []string{}, []storage.AuditFlag{}
	for _, flag := range r.problems(in.Flags) {
		rule, _ := rules.For(flag)
		r.Flags = append(r.Flags, storage.AuditFlag{Flag: flag, Severity: rule.Severity})
	}
	search := []string{r.Path, r.Branch}
	for _, m := range r.Remotes {
		search = append(search, m.URL)
	}
	return &storage.AuditItem{Type: r.Type, User: r.User, Name: strings.Join(search, " "), Flags: r.Flags, Item: r}, nil
}

// problems are the rules that apply. It sorts out the traits of signs.
func (r *Repository) problems(signs []string) []string {
	var out []string
	if slices.Contains(signs, signCredentialHeader) || slices.ContainsFunc(r.Remotes, func(m Remote) bool { return m.Credential }) {
		out = append(out, credentialInConfig)
	}
	for _, sign := range signs {
		switch {
		case slices.Contains(Traits, sign):
			r.Traits = append(r.Traits, sign)
		case sign != signCredentialHeader:
			out = append(out, sign)
		}
	}
	if r.Path == webRoot || strings.HasPrefix(r.Path, webRoot+"/") {
		out = append(out, inWebRoot)
	}
	return out
}

// Evaluate returns a finding for each flag, with the repositories that have
// it as evidence.
func Evaluate(items []*storage.AuditItem) []*storage.AuditFinding {
	hits := hostaudit.Hits{}
	for _, it := range items {
		r := it.Item.(*Repository)
		for _, flag := range r.Flags {
			rule, known := rules.For(flag.Flag)
			line := r.evidence(flag.Flag)
			if !known {
				line += ", flag " + flag.Flag
			}
			hits.Add(rule.ID, flag.Severity, rule.Confidence, "%s", line)
		}
	}
	return rules.Findings(hits)
}

func (r *Repository) evidence(flag string) string {
	line := r.Path
	switch flag {
	case credentialInConfig:
		var names []string
		for _, m := range r.Remotes {
			if m.Credential {
				names = append(names, m.Name)
			}
		}
		if len(names) == 0 {
			return line + ", in a header"
		}
		return line + ", remote " + strings.Join(names, ", ")
	case signWritable:
		line += fmt.Sprintf(", mode %04o", r.Mode&0o7777)
		if r.Owner != "" {
			line += ", owner " + r.Owner
		}
	}
	return line
}

// Texts are the texts from the host that can be long.
func (r *Repository) Texts() []*string {
	out := []*string{&r.Path, &r.Main, &r.Branch, &r.Upstream}
	for i := range r.Remotes {
		out = append(out, &r.Remotes[i].Name, &r.Remotes[i].URL)
	}
	return out
}
