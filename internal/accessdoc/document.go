// Package accessdoc is the JSON document of a role or a personal access
// token: its parser, its schema and how it is written. See
// docs/design/access-policies.md.
//
// The parser is strict: a field it does not know may be a limit, and leaving
// it out would allow more than the document says.
package accessdoc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Version is the version of the format.
const Version = 1

// Kinds of document.
const (
	KindRole  = "role"
	KindToken = "token"
)

// Limits of a document.
const (
	MaxBytes     = 64 << 10
	MaxProjects  = 200
	MaxAddresses = 50
	MaxDays      = 365
)

// Document is a role or a token.
type Document struct {
	Kind        string
	Slug        string // roles
	Name        string
	Description string
	IsGlobal    bool // roles
	IsProject   bool // roles
	// HostUser is the user of the hosts that a role works as; empty for the
	// agent's own.
	HostUser string
	// Permissions are sorted, without patterns.
	Permissions []string
	// AllProjects and Projects, their slugs, are where a token works.
	AllProjects bool
	Projects    []string
	// Addresses is where a token may be used from; empty for anywhere.
	Addresses []string
	// ExpiresInDays is for a new token; 0 when the document has none.
	ExpiresInDays int
}

// MarshalJSON writes the document as the parser reads it, its fields always
// in the same order.
func (d Document) MarshalJSON() ([]byte, error) {
	head := struct {
		Version     int    `json:"version"`
		Kind        string `json:"kind"`
		Slug        string `json:"slug,omitempty"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
	}{Version, d.Kind, d.Slug, d.Name, d.Description}
	perms := d.Permissions
	if perms == nil {
		perms = []string{}
	}
	if d.Kind == KindRole {
		return join(head, struct {
			IsGlobal    bool     `json:"is_global"`
			IsProject   bool     `json:"is_project"`
			HostUser    string   `json:"host_user,omitempty"`
			Permissions []string `json:"permissions"`
		}{d.IsGlobal, d.IsProject, d.HostUser, perms})
	}
	var projects any = "all"
	if !d.AllProjects {
		projects = append([]string{}, d.Projects...)
	}
	return join(head, struct {
		Projects      any      `json:"projects"`
		Addresses     []string `json:"addresses,omitempty"`
		Permissions   []string `json:"permissions"`
		ExpiresInDays int      `json:"expires_in_days,omitempty"`
	}{projects, d.Addresses, perms, d.ExpiresInDays})
}

// join is one object with the fields of a and then those of b.
func join(a, b any) ([]byte, error) {
	first, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	second, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	return append(append(first[:len(first)-1], ','), second[1:]...), nil
}

// ETag changes with the document. extra is what else must not have changed.
func (d Document) ETag(extra ...string) string {
	h := sha256.New()
	_ = json.NewEncoder(h).Encode(d)
	_ = json.NewEncoder(h).Encode(extra)
	return `"` + hex.EncodeToString(h.Sum(nil)[:16]) + `"`
}
