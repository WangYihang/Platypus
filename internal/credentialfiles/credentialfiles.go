// Package credentialfiles holds the files of a host that tools keep
// credentials in, as the server keeps them (#478), and the rules that turn
// them into findings. The collector says who can get at a file, here is how
// serious that is. Nobody has opened the files. Collecting is
// internal/inventory's job.
package credentialfiles

import (
	"encoding/json"
	"fmt"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Kinds of files, in the order the UI lists them.
var Kinds = []string{"cloud", "cluster", "registry", "git", "database", "gpg", "mail", "tls_key", "network", "env_file"}

// File is a file that is there to hold a credential, or may hold one.
type File struct {
	Kind string `json:"kind" jsonschema:"cloud, cluster, registry, git, database, gpg, mail, tls_key, network or env_file."`
	// User is whose home it is in, empty for the files of the system.
	User string `json:"user" jsonschema:"Whose home it is in; empty for the files of the system."`
	Path string `json:"path"`
	// Certain: the name says it holds a credential; else it only may.
	Certain bool `json:"certain" jsonschema:"The name says that it holds a credential; else it only may. The file was not opened."`
	// Owner is the account that owns it, empty when there is none.
	Owner string `json:"owner"`
	// UID and GID are missing when the agent does not report owners.
	UID       *uint32 `json:"uid,omitempty"`
	GID       *uint32 `json:"gid,omitempty"`
	Mode      uint32  `json:"mode"`
	Size      int64   `json:"size"`
	MtimeUnix int64   `json:"mtime_unix"`
	// ClosedBy is the directory that lets no other user in.
	ClosedBy string `json:"closed_by,omitempty" jsonschema:"The directory that lets no other user in."`
	// DirsUnknown: the mode of a directory above is not known, so it may
	// be closed.
	DirsUnknown bool                `json:"dirs_unknown,omitempty" jsonschema:"The mode of a directory above is not known, so it may let no other user in."`
	Flags       []storage.AuditFlag `json:"flags" jsonschema:"Rules that apply, with their severity: a check_id of the findings without credential_files."`
}

// Item reads what the collector says about a file and judges its flags.
func Item(raw json.RawMessage) (*storage.AuditItem, error) {
	var in struct {
		File
		Flags []string `json:"flags"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	f := &in.File
	f.Flags = make([]storage.AuditFlag, len(in.Flags))
	for i, flag := range in.Flags {
		f.Flags[i] = storage.AuditFlag{Flag: flag, Severity: f.severity(flag)}
	}
	return &storage.AuditItem{Type: f.Kind, User: f.User, Name: f.Path, Flags: f.Flags, Item: f}, nil
}

// systemGroups are below this id: those of services, not of people.
const systemGroups = 1000

func (f *File) severity(flag string) string {
	r, _ := rules.For(flag)
	switch {
	case flag == readableByEveryone && !f.Certain:
		return storage.SeverityMedium
	case flag == readableByGroup && f.GID != nil && *f.GID < systemGroups:
		return storage.SeverityLow
	}
	return r.Severity
}

// Evaluate returns a finding for each flag, with the files that have it as
// evidence.
func Evaluate(items []*storage.AuditItem) []*storage.AuditFinding {
	hits := hostaudit.Hits{}
	for _, it := range items {
		f := it.Item.(*File)
		confidence := hostaudit.ConfidenceHigh
		if !f.Certain || f.DirsUnknown {
			confidence = hostaudit.ConfidenceMedium
		}
		for _, flag := range f.Flags {
			r, known := rules.For(flag.Flag)
			line := f.evidence()
			if !known {
				line += ", flag " + flag.Flag
			}
			hits.Add(r.ID, flag.Severity, confidence, "%s", line)
		}
	}
	return rules.Findings(hits)
}

func (f *File) evidence() string {
	owner := f.Owner
	if owner == "" && f.UID != nil {
		owner = fmt.Sprintf("uid %d", *f.UID)
	}
	line := fmt.Sprintf("%s, mode %04o", f.Path, f.Mode&0o7777)
	if owner != "" {
		line += ", owner " + owner
	}
	if f.GID != nil {
		line += fmt.Sprintf(", gid %d", *f.GID)
	}
	if f.ClosedBy != "" {
		line += ", closed by " + f.ClosedBy
	}
	if !f.Certain {
		line += ", may hold no credential"
	}
	return line
}
