package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// Kinds of AutostartEntry, in the order the UI lists them.
const (
	AutostartCron    = "cron"
	AutostartAt      = "at"
	AutostartSystemd = "systemd"
	AutostartInit    = "init"
	// AutostartPreload: a library that /etc/ld.so.preload loads into every
	// program.
	AutostartPreload = "preload"
	AutostartShell   = "shell"
	AutostartSSH     = "ssh"
	AutostartDesktop = "desktop"
	// AutostartSudo: a sudoers rule. It starts nothing.
	AutostartSudo = "sudo"
)

// AutostartKinds is every kind.
var AutostartKinds = []string{
	AutostartCron, AutostartAt, AutostartSystemd, AutostartInit, AutostartPreload, AutostartShell, AutostartSSH, AutostartDesktop, AutostartSudo,
}

// AutostartCommand is one command of an entry and the directive it
// comes from.
type AutostartCommand struct {
	Directive string `json:"directive"`
	Command   string `json:"command"`
}

// AutostartFlag is something suspicious about an entry.
type AutostartFlag struct {
	Flag     string `json:"flag"`
	Severity string `json:"severity" enums:"critical,high,medium,low,info"`
	// Lines of the file it was seen in, the first ones; Count is of all.
	Lines []int64 `json:"lines,omitempty"`
	Count int64   `json:"count,omitempty"`
}

// AutostartDetails is what an entry has that no query needs.
type AutostartDetails struct {
	// When an at job runs.
	AtUnix    int64  `json:"at_unix,omitempty"`
	MtimeUnix int64  `json:"mtime_unix"`
	Size      int64  `json:"size"`
	Mode      uint32 `json:"mode"`
	// UID and GID are missing when the agent does not report owners.
	UID *uint32 `json:"uid,omitempty"`
	GID *uint32 `json:"gid,omitempty"`
	// Drop-ins, and the service of a timer.
	OtherFiles []string        `json:"other_files,omitempty"`
	Flags      []AutostartFlag `json:"flags,omitempty"`
	// Truncated: the collector cut the commands or left some out.
	Truncated bool `json:"truncated,omitempty"`
}

// AutostartEntry is one thing that starts by itself on a host, or one
// sudoers rule.
type AutostartEntry struct {
	// Seq orders a host's entries as collected.
	Seq  int64  `json:"seq"`
	Kind string `json:"kind" enums:"cron,at,systemd,init,preload,shell,ssh,desktop,sudo"`
	// user: from the user's own files.
	Scope string `json:"scope" enums:"system,user"`
	// User it runs as, empty for each user; for a sudoers rule, who may
	// use sudo.
	User     string `json:"user"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Line     int64  `json:"line,omitempty"`
	Trigger  string `json:"trigger"`
	Schedule string `json:"schedule,omitempty"`
	Enabled  bool   `json:"enabled"`
	// None for startup files and scripts: their text stays on the host.
	Commands []AutostartCommand `json:"commands"`
	AutostartDetails
}

// AutostartRepo stores what starts by itself on each host: the head of
// the last collection, its entries and its findings (#443).
type AutostartRepo struct {
	db *sql.DB
}

func (db *DB) Autostart() *AutostartRepo { return &AutostartRepo{db: db.DB} }

const autostartTable = "host_autostart"

// Get returns the host's snapshot, or ErrNotFound before the first
// collection.
func (r *AutostartRepo) Get(ctx context.Context, hostID string) (*HostSnapshot, error) {
	return snapshotStore{db: r.db, table: autostartTable}.get(ctx, hostID)
}

// Save replaces the host's snapshot, entries and findings. The
// snapshot's content hash must cover the entries.
func (r *AutostartRepo) Save(ctx context.Context, snap *HostSnapshot, entries []*AutostartEntry, findings []*AuditFinding) error {
	return saveAudit(ctx, r.db, snapshotStore{table: autostartTable}, InventoryKindAutostart, snap, findings, func(tx *sql.Tx) error {
		rows, err := autostartRows(snap.HostID, entries)
		if err != nil {
			return err
		}
		return replaceRows(ctx, tx, "host_autostart_entries", autostartCols, snap.HostID, rows)
	})
}

// Findings returns the host's findings, most severe first.
func (r *AutostartRepo) Findings(ctx context.Context, hostID string) ([]*AuditFinding, error) {
	return kindFindings(ctx, r.db, hostID, InventoryKindAutostart)
}

const autostartCols = "host_id, seq, kind, scope, username, name, path, line, starts_on, schedule, enabled, commands, flags, details"

func autostartRows(hostID string, entries []*AutostartEntry) ([][]any, error) {
	rows := make([][]any, len(entries))
	for i, e := range entries {
		details, err := json.Marshal(e.AutostartDetails)
		if err != nil {
			return nil, fmt.Errorf("marshal %s: %w", e.Path, err)
		}
		enabled := 0
		if e.Enabled {
			enabled = 1
		}
		flags := make([]string, len(e.Flags))
		for j, f := range e.Flags {
			flags[j] = f.Flag
		}
		rows[i] = []any{
			hostID, i, e.Kind, e.Scope, e.User, e.Name, e.Path, e.Line, e.Trigger, e.Schedule, enabled,
			joinCommands(e.Commands), flagColumn(flags), string(details),
		}
	}
	return rows, nil
}

// commandText is a command as it is kept: on one line.
var commandText = strings.NewReplacer("\n", " ", "\t", " ", "\x00", "")

func joinCommands(commands []AutostartCommand) string {
	lines := make([]string, len(commands))
	for i, c := range commands {
		lines[i] = commandText.Replace(c.Directive) + "\t" + commandText.Replace(c.Command)
	}
	return strings.Join(lines, "\n")
}

func splitCommands(s string) []AutostartCommand {
	out := []AutostartCommand{}
	for line := range strings.Lines(s) {
		directive, command, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		out = append(out, AutostartCommand{directive, command})
	}
	return out
}

// AutostartFilter selects entries of a host. Empty fields match
// everything.
type AutostartFilter struct {
	HostID string
	Kinds  []string
	Scope  string
	User   string
	// Flag is a flag an entry has, Flagged that it has any.
	Flag    string
	Flagged bool
	// Query is a case-insensitive substring of the user, the name, the
	// path or the schedule, and with QueryCommands of a command.
	Query         string
	QueryCommands bool
}

func (f AutostartFilter) where() (string, []any) {
	var where string
	var args []any
	if len(f.Kinds) > 0 {
		in, kinds := inList(f.Kinds)
		where += " AND kind IN (" + in + ")"
		args = append(args, kinds...)
	}
	where, args = equal(where, args, "scope", f.Scope)
	where, args = equal(where, args, "username", f.User)
	where, args = flagged(where, args, f.Flagged, f.Flag)
	cols := []string{"username", "name", "path", "schedule"}
	if f.QueryCommands {
		cols = append(cols, "commands")
	}
	return anyLike(where, args, f.Query, cols)
}

// Entries returns one page of the host's entries matching f, as
// collected, and how many match in all.
func (r *AutostartRepo) Entries(ctx context.Context, f AutostartFilter, page PageOpts) ([]*AutostartEntry, string, int, error) {
	where, args := f.where()
	return hostRows[AutostartEntry]{
		table: "host_autostart_entries",
		cols:  "seq, kind, scope, username, name, path, line, starts_on, schedule, enabled, commands, details",
		scan:  scanAutostartEntry, seq: func(e *AutostartEntry) int64 { return e.Seq },
	}.page(ctx, r.db, f.HostID, where, args, page)
}

func scanAutostartEntry(row rowScanner) (*AutostartEntry, error) {
	var e AutostartEntry
	var commands, details string
	if err := row.Scan(&e.Seq, &e.Kind, &e.Scope, &e.User, &e.Name, &e.Path, &e.Line, &e.Trigger, &e.Schedule,
		&e.Enabled, &commands, &details); err != nil {
		return nil, err
	}
	e.Commands = splitCommands(commands)
	if err := json.Unmarshal([]byte(details), &e.AutostartDetails); err != nil {
		return nil, fmt.Errorf("details of entry %d: %w", e.Seq, err)
	}
	return &e, nil
}
