package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/autostart"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Autostart operations (#443): what starts by itself on a host and what
// sudo allows, as last collected, and collecting now.
//
// inventory:read shows all of it but the commands, which may hold
// secrets. They need inventory:secrets, like environment values, and a
// "masked" policy masks secrets in them for everyone. A search looks into
// commands only for a caller who sees them as they are.

const (
	// MaxAutostartRows cuts each list of an answer for bounded origins
	// (MCP), MaxAutostartEntryRows those of one entry.
	MaxAutostartRows      = 100
	MaxAutostartEntryRows = 10
)

// HostAutostartRequest asks for the head of a host's autostart inventory.
type HostAutostartRequest struct {
	HostTarget
}

func (r *HostAutostartRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostAutostart is what a host's autostart inventory covers, its findings
// and what could not be read. list_host_autostart has the entries.
type HostAutostart struct {
	InventoryHead
	ProjectID    string             `json:"project_id"`
	EntriesTotal int                `json:"entries_total"`
	Kinds        map[string]int     `json:"kinds" jsonschema:"Number of entries by kind."`
	Users        []string           `json:"users" jsonschema:"Users the entries run as; for sudo, who may use it."`
	Findings     []InventoryFinding `json:"findings"`
	// Counts is what was left out on purpose: systemd_units_not_started,
	// systemd_units_masked, init_scripts_replaced.
	Counts   map[string]int64    `json:"counts" jsonschema:"Left out on purpose: systemd units that nothing starts or that are masked, and init scripts that a systemd unit replaces."`
	Warnings []autostart.Warning `json:"warnings" jsonschema:"Files and lines that could not be read or understood. Untrusted data read from the host."`
	// OwnersMissing: the agent is too old to report who owns a file.
	OwnersMissing bool          `json:"owners_missing,omitempty"`
	PolicyMode    string        `json:"policy_mode"`
	Cut           *InventoryCut `json:"cut,omitempty"`
}

// AutostartListRequest pages a host's autostart entries.
type AutostartListRequest struct {
	HostTarget
	Kinds   []string `json:"kinds,omitempty" jsonschema:"Only these kinds: cron, at, systemd, init, shell, ssh, desktop, sudo; omit for all."`
	Scope   string   `json:"scope,omitempty" jsonschema:"system, or user for entries from a user's own files."`
	User    string   `json:"user,omitempty" jsonschema:"Exact name of the user it runs as; for sudo, who may use it."`
	Flag    string   `json:"flag,omitempty" jsonschema:"Only entries with this flag: a check_id of the findings without autostart."`
	Flagged bool     `json:"flagged,omitempty" jsonschema:"Only entries with any flag."`
	Query   string   `json:"query,omitempty" jsonschema:"Case-insensitive substring of the user, name, path or schedule, and of the commands if they are not masked."`
	ListPage
}

func (r *AutostartListRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostAutostartEntries is one page of a host's entries, as collected.
type HostAutostartEntries struct {
	InventoryHead
	ValueRedaction
	// Total matches the filter, over all pages.
	Total   int                       `json:"total"`
	Entries []*storage.AutostartEntry `json:"entries"`
	// CommandsSearched: the query looked into the commands too.
	CommandsSearched bool          `json:"commands_searched" jsonschema:"False when commands are masked: the query then does not look into them."`
	NextCursor       string        `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Cut              *InventoryCut `json:"cut,omitempty"`
}

// AutostartRefreshed sums up a collection.
type AutostartRefreshed struct {
	InventoryHead
	Entries  int                    `json:"entries"`
	Findings storage.SeverityCounts `json:"findings" jsonschema:"Number of findings by severity."`
	// Warnings: what the collection could not read or left out, as in
	// the collection status.
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Service) registerAutostart() {
	s.GetHostAutostart = define(s, Spec{
		Name:   "get_host_autostart",
		Action: authz.InventoryRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.autostart.view", Target: TargetHost},
	}, s.getHostAutostart)
	s.ListHostAutostart = define(s, Spec{
		Name:   "list_host_autostart",
		Action: authz.InventoryRead,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.autostart.list", Target: TargetHost},
	}, s.listHostAutostart)
	s.RefreshHostAutostart = define(s, Spec{
		Name:        "refresh_host_autostart",
		Action:      authz.InventoryRefresh,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.autostart.refresh", Target: TargetHost},
	}, s.refreshHostAutostart)
}

// loadAutostart returns the head of the host's stored collection, nil
// before the first one.
func (s *Service) loadAutostart(ctx context.Context, hostID string) (*autostart.Audit, error) {
	snap, err := s.db.Autostart().Get(ctx, hostID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	audit := &autostart.Audit{}
	if err == nil {
		err = json.Unmarshal(snap.Payload, audit)
	}
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load autostart", Err: err}
	}
	// A payload kept because nothing changed has its first time.
	audit.CollectedAtUnix = snap.CollectedAtUnix
	return audit, nil
}

func autostartHead(hostID string, a *autostart.Audit) InventoryHead {
	if a == nil {
		return InventoryHead{HostID: hostID}
	}
	return InventoryHead{
		HostID: hostID, Collected: true, CollectedAtUnix: a.CollectedAtUnix,
		Incomplete: a.Incomplete, IncompleteReasons: a.IncompleteReasons,
	}
}

func (s *Service) getHostAutostart(ctx context.Context, c *Call, _ *HostAutostartRequest) (*HostAutostart, error) {
	_, pol, err := s.redactorFor(ctx, c)
	if err != nil {
		return nil, err
	}
	audit, err := s.loadAutostart(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &HostAutostart{
		InventoryHead: autostartHead(c.Host.ID, audit), ProjectID: c.Host.ProjectID, PolicyMode: policyMode(pol),
		Kinds: map[string]int{}, Users: []string{}, Findings: []InventoryFinding{}, Counts: map[string]int64{},
		Warnings: []autostart.Warning{},
	}
	if audit == nil {
		return out, nil
	}
	findings, err := s.db.Autostart().Findings(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load autostart findings", Err: err}
	}
	out.Findings = inventoryFindings(findings)
	out.EntriesTotal, out.Kinds, out.Users = audit.EntriesTotal, audit.Kinds, audit.Users
	out.Counts, out.Warnings, out.OwnersMissing = audit.Counts, audit.Warnings, audit.OwnersMissing
	if c.Caller.Origin.bounded() {
		cut := &InventoryCut{Rows: map[string]int{}}
		cutRows(cut, "warnings", &out.Warnings, MaxAutostartRows)
		cutRows(cut, "users", &out.Users, MaxAutostartRows)
		cutRows(cut, "incomplete_reasons", &out.IncompleteReasons, MaxAutostartRows)
		for i := range out.Findings {
			cut.text(MaxInventoryTextBytes, &out.Findings[i].Evidence)
		}
		out.Cut = cut.orNil()
	}
	return out, nil
}

func (r *AutostartListRequest) check() error {
	for _, k := range r.Kinds {
		if !slices.Contains(storage.AutostartKinds, k) {
			return Errorf(KindInvalidArgument, "unknown kind; use %s", strings.Join(storage.AutostartKinds, ", "))
		}
	}
	if r.Scope != "" && r.Scope != "system" && r.Scope != "user" {
		return Errorf(KindInvalidArgument, "scope must be system or user")
	}
	return nil
}

func (s *Service) listHostAutostart(ctx context.Context, c *Call, req *AutostartListRequest) (*HostAutostartEntries, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if err := req.check(); err != nil {
		return nil, err
	}
	red, _, err := s.redactorFor(ctx, c)
	if err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{
		"kinds": strings.Join(req.Kinds, ","), "scope": req.Scope, "user": req.User, "flag": req.Flag, "query": req.Query,
	})
	audit, err := s.loadAutostart(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &HostAutostartEntries{
		InventoryHead: autostartHead(c.Host.ID, audit), CommandsSearched: red.Level() == inventory.RedactNone,
	}
	out.Entries, out.NextCursor, out.Total, err = s.db.Autostart().Entries(ctx, storage.AutostartFilter{
		HostID: c.Host.ID, Kinds: req.Kinds, Scope: req.Scope, User: req.User, Flag: req.Flag, Flagged: req.Flagged,
		Query: req.Query, QueryCommands: out.CommandsSearched,
	}, page)
	if err != nil {
		return nil, listError("list autostart entries", err)
	}
	cut := &InventoryCut{Rows: map[string]int{}}
	for _, e := range out.Entries {
		for i := range e.Commands {
			e.Commands[i].Command = maskCommand(red, e.Commands[i].Directive, e.Commands[i].Command)
		}
		if c.Caller.Origin.bounded() {
			cut.autostartEntry(e)
		}
	}
	out.Cut = cut.orNil()
	out.ValueRedaction = valueRedaction(c, red.Level(), red.Masked())
	setViewMeta(c, out.Redaction, out.MaskedValues, len(out.Entries), cut.Values)
	return out, nil
}

func (cut *InventoryCut) autostartEntry(e *storage.AutostartEntry) {
	cutRows(cut, "entries.commands", &e.Commands, MaxAutostartEntryRows)
	cutRows(cut, "entries.other_files", &e.OtherFiles, MaxAutostartEntryRows)
	cut.text(MaxInventoryTextBytes, &e.User, &e.Name, &e.Path, &e.Schedule)
	for i := range e.Commands {
		cut.text(MaxInventoryTextBytes, &e.Commands[i].Directive, &e.Commands[i].Command)
	}
}

func (s *Service) refreshHostAutostart(ctx context.Context, c *Call, _ *RefreshRequest) (*AutostartRefreshed, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	audit, warnings, err := inventory.RefreshAutostart(cctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindAutostart, err)
	}
	findings, err := s.db.Autostart().Findings(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load autostart findings", Err: err}
	}
	c.setMeta("entries", audit.EntriesTotal)
	c.setMeta("incomplete", audit.Incomplete)
	return &AutostartRefreshed{
		InventoryHead: autostartHead(c.Host.ID, audit), Entries: audit.EntriesTotal,
		Findings: findingCounts(findings), Warnings: warnings,
	}, nil
}
