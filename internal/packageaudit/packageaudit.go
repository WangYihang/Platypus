// Package packageaudit holds how far behind a host's packages are, how old
// that answer is, and whom its package manager trusts, as the server keeps
// it (#451), and the rules that turn that into findings. Collecting is
// internal/inventory's job.
package packageaudit

import (
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Types of items, in the order they are kept.
const (
	TypeUpdates    = "updates"
	TypeAutomatic  = "automatic_updates"
	TypeRestart    = "restart"
	TypePatch      = "patch"
	TypeUpdate     = "update"
	TypeRepository = "repository"
	TypeKey        = "key"
	TypeFile       = "file"
	TypeFileCheck  = "file_check"
	TypeChanged    = "changed_file"
)

var Types = []string{TypeUpdates, TypeAutomatic, TypeRestart, TypePatch, TypeUpdate, TypeRepository, TypeKey, TypeFile, TypeFileCheck, TypeChanged}

// OnDemand are the types that CheckFiles collects, and no collection.
var OnDemand = []string{TypeFileCheck, TypeChanged}

// Item is one thing about a host's packages. The field its type names is set.
type Item struct {
	Type       string      `json:"type" enums:"updates,automatic_updates,restart,patch,update,repository,key,file,file_check,changed_file" jsonschema:"updates, automatic_updates, restart, patch, update, repository, key, file, file_check or changed_file; the field of that name is set."`
	Updates    *Updates    `json:"updates,omitempty" jsonschema:"The numbers; each host has one."`
	Automatic  *Automatic  `json:"automatic_updates,omitempty"`
	Restart    *Restart    `json:"restart,omitempty"`
	Patch      *Patch      `json:"patch,omitempty"`
	Update     *Update     `json:"update,omitempty"`
	Repository *Repository `json:"repository,omitempty"`
	Key        *Key        `json:"key,omitempty"`
	// One that others than root can change.
	File      *File               `json:"file,omitempty"`
	FileCheck *FileCheck          `json:"file_check,omitempty" jsonschema:"The last check of installed files; absent if nobody asked for one."`
	Changed   *ChangedFile        `json:"changed_file,omitempty"`
	Flags     []storage.AuditFlag `json:"flags" jsonschema:"Rules that apply, with their severity: a check_id of the findings without package_audit."`
}

// NotKnown is a state: not the same as none.
const NotKnown = "not_known"

// States of Updates.Security.
const (
	Known       = "known"
	PartlyKnown = "partly_known"
)

// Updates are the numbers of pending updates. One that is not known is absent.
type Updates struct {
	Manager string `json:"manager,omitempty" jsonschema:"apt, dnf, yum, zypper, pacman, apk or windows."`
	Total   *int   `json:"total,omitempty" jsonschema:"Pending updates. Absent when not known, which is not the same as none."`
	Unknown string `json:"unknown,omitempty" jsonschema:"Why the updates are not known."`
	// Listed is lower than Total when there are too many.
	Listed         int    `json:"listed"`
	Security       string `json:"security" enums:"known,partly_known,not_known" jsonschema:"known, partly_known (some updates are not marked) or not_known: whether the number of security updates can be relied on."`
	SecurityTotal  *int   `json:"security_total,omitempty" jsonschema:"Pending security updates; patches for zypper. Absent when not known, which is not the same as none."`
	SecurityReason string `json:"security_reason,omitempty" jsonschema:"Why the security updates are not known."`
	NotMarked      int    `json:"not_marked,omitempty" jsonschema:"Updates of repositories that do not say whether they fix a security flaw."`
	// RefreshedUnix is 0 when not known.
	RefreshedUnix int64  `json:"refreshed_unix,omitempty" jsonschema:"When the host last refreshed its package lists, the oldest of them. The numbers are as old as that. Absent when not known."`
	Repository    string `json:"repository,omitempty" jsonschema:"The repository with the oldest list."`
	InstalledUnix int64  `json:"installed_unix,omitempty" jsonschema:"When Windows Update last installed something other than antivirus definitions. Absent when not known, and on other systems."`
}

// States of Automatic, besides NotKnown.
const (
	On        = "on"
	ListsOnly = "lists_only"
	Off       = "off"
)

// Automatic says whether the host updates by itself.
type Automatic struct {
	State    string    `json:"state" enums:"on,lists_only,off,not_known" jsonschema:"on, lists_only (nothing is installed), off (none of the usual ways is set up) or not_known."`
	Settings []Setting `json:"settings" jsonschema:"What says so."`
}

// Setting is something that updates without being asked, or how it does.
type Setting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Path  string `json:"path,omitempty"`
}

// States of Restart, besides NotKnown.
const (
	Needed    = "needed"
	NotNeeded = "not_needed"
)

type Restart struct {
	State   string `json:"state" enums:"needed,not_needed,not_known" jsonschema:"needed, not_needed or not_known."`
	Reason  string `json:"reason"`
	Running string `json:"running,omitempty" jsonschema:"The kernel that runs."`
	Newest  string `json:"newest,omitempty" jsonschema:"The newest installed kernel of its kind."`

	Guessed bool `json:"guessed,omitempty" jsonschema:"Worked out from the names of the installed kernels."`
}

// Patch is what zypper calls a fix for security flaws; it may update several
// packages.
type Patch struct {
	Name     string `json:"name"`
	Severity string `json:"severity,omitempty"`
}

type Update struct {
	Name       string `json:"name"`
	Arch       string `json:"arch,omitempty"`
	Installed  string `json:"installed,omitempty"`
	Available  string `json:"available" jsonschema:"Empty for an update of Windows, whose name says what it is."`
	Repository string `json:"repository,omitempty"`
	Security   string `json:"security" enums:"yes,no,not_marked" jsonschema:"yes, no or not_marked: the repository does not say."`
	Severity   string `json:"severity,omitempty" jsonschema:"As the distribution rates it."`
	Advisory   string `json:"advisory,omitempty"`
}

// Repository is a place that packages come from. The logins in its URLs stayed
// on the host.
type Repository struct {
	Manager   string   `json:"manager"`
	Name      string   `json:"name"`
	URLs      []string `json:"urls" jsonschema:"The first ones, without logins." extensions:"x-nullable"`
	URLsTotal int      `json:"urls_total"`
	PlainHTTP bool     `json:"plain_http"`
	Enabled   bool     `json:"enabled"`
	Signed    string   `json:"signed" enums:"yes,no,not_known" jsonschema:"yes, no or not_known: whether what comes from it must be signed."`
	Setting   string   `json:"setting,omitempty" jsonschema:"What turns the check off."`
	Keys      []string `json:"keys" jsonschema:"Key files or fingerprints it is limited to." extensions:"x-nullable"`
	Login     bool     `json:"login" jsonschema:"It needs a login, which is not collected."`
	Path      string   `json:"path"`
	Line      int64    `json:"line"`
}

// File says who can change what is trusted.
type File struct {
	Path  string  `json:"path"`
	IsDir bool    `json:"is_dir"`
	Mode  uint32  `json:"mode"`
	UID   *uint32 `json:"uid,omitempty"`
	GID   *uint32 `json:"gid,omitempty"`
}

// What the collector reports and Complete turns into something else.
const (
	rawLists     = "lists"
	rawAutomatic = "automatic"
	rawRestart   = TypeRestart
	rawPending   = "pending"
)

type lists struct {
	Manager       string `json:"manager"`
	Repository    string `json:"repository"`
	RefreshedUnix int64  `json:"refreshed_unix"`
}

type kernels struct {
	Required bool `json:"required"`
	// Reliable: the system asks whenever a restart is due, as Windows does.
	Reliable  bool     `json:"reliable"`
	Running   string   `json:"running"`
	Installed []string `json:"installed"`
}

// read is the reader of a type of items: name is what a search finds one by.
func read[T any](kind string, name func(*T) string, item func(*T) any) func(json.RawMessage) (*storage.AuditItem, error) {
	return func(raw json.RawMessage) (*storage.AuditItem, error) {
		v := new(T)
		if err := json.Unmarshal(raw, v); err != nil {
			return nil, err
		}
		return &storage.AuditItem{Type: kind, Name: name(v), Item: item(v)}, nil
	}
}

func raw[T any](v *T) any { return v }

// Items reads each item of the collector.
var Items = map[string]func(json.RawMessage) (*storage.AuditItem, error){
	TypeRepository: read(TypeRepository,
		func(r *Repository) string { return words(r.Name, strings.Join(r.URLs, " "), r.Path) },
		func(r *Repository) any { return &Item{Type: TypeRepository, Repository: r} }),
	TypeKey: func(raw json.RawMessage) (*storage.AuditItem, error) {
		k, err := readKey(raw)
		return stored(k.words(), &Item{Type: TypeKey, Key: k}), err
	},
	TypeFile: read(TypeFile,
		func(f *File) string { return f.Path },
		func(f *File) any { return &Item{Type: TypeFile, File: f} }),
	rawLists:     read(rawLists, func(l *lists) string { return l.Repository }, raw[lists]),
	rawAutomatic: read(rawAutomatic, func(s *Setting) string { return s.Name }, raw[Setting]),
	rawRestart:   read(rawRestart, func(*kernels) string { return "" }, raw[kernels]),
	rawPending:   read(rawPending, func(*Pending) string { return "" }, raw[Pending]),
}

func words(s ...string) string { return strings.Join(strings.Fields(strings.Join(s, " ")), " ") }

func stored(name string, it *Item) *storage.AuditItem {
	return &storage.AuditItem{Type: it.Type, Name: name, Item: it}
}

// Texts are those of the item that the host decides on.
func (it *Item) Texts() []*string {
	switch {
	case it.Updates != nil:
		return []*string{&it.Updates.Unknown, &it.Updates.SecurityReason, &it.Updates.Repository}
	case it.Automatic != nil:
		out := []*string{}
		for i := range it.Automatic.Settings {
			s := &it.Automatic.Settings[i]
			out = append(out, &s.Name, &s.Value, &s.Path)
		}
		return out
	case it.Restart != nil:
		return []*string{&it.Restart.Running, &it.Restart.Newest}
	case it.Patch != nil:
		return []*string{&it.Patch.Name}
	case it.Update != nil:
		u := it.Update
		return []*string{&u.Name, &u.Installed, &u.Available, &u.Repository, &u.Advisory}
	case it.Repository != nil:
		r := it.Repository
		return slices.Concat([]*string{&r.Name, &r.Setting, &r.Path}, each(r.URLs), each(r.Keys))
	case it.Key != nil:
		return []*string{&it.Key.Name, &it.Key.Path}
	case it.File != nil:
		return []*string{&it.File.Path}
	case it.Changed != nil:
		return []*string{&it.Changed.Path}
	}
	return nil
}

func each(s []string) []*string {
	out := make([]*string, len(s))
	for i := range s {
		out[i] = &s[i]
	}
	return out
}

func baseName(p string) string { return strings.TrimSuffix(path.Base(p), path.Ext(p)) }
