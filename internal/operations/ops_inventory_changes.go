package operations

import (
	"context"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Operations on what changed in the inventory of hosts between two
// collections. internal/changes finds it, internal/alerts records it.
// Commands are masked as in the views of their kinds.

// InventoryChangeFilter selects changes.
type InventoryChangeFilter struct {
	Kinds      []string `json:"kinds,omitempty" jsonschema:"Only these inventory kinds: autostart, containers, credential_files, developer_tools, environment, git_repositories, hardware, network_security, package_audit, ssh_audit. Omit for all."`
	Changes    []string `json:"changes,omitempty" jsonschema:"Only these: added, removed, changed, many (more than are listed). Omit for all."`
	Severities []string `json:"severities,omitempty" jsonschema:"Only items whose worst flag has one of these severities: critical, high, medium, low, info. Omit for all."`
	User       string   `json:"user,omitempty" jsonschema:"Exact name of the user the item belongs to. Who made the change is not known."`
	Query      string   `json:"query,omitempty" jsonschema:"Case-insensitive substring of the title, path or user."`
	SinceUnix  int64    `json:"since_unix,omitempty" jsonschema:"Only what was seen at this time or later, in Unix seconds."`
	UntilUnix  int64    `json:"until_unix,omitempty" jsonschema:"Only what was seen before this time, in Unix seconds."`
}

// HostChangesRequest pages the changes of a host.
type HostChangesRequest struct {
	HostTarget
	InventoryChangeFilter
	ListPage
}

func (r *HostChangesRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ProjectChangesRequest pages the changes of a project's hosts.
type ProjectChangesRequest struct {
	Project string `json:"project" jsonschema:"Project id."`
	InventoryChangeFilter
	ListPage
}

func (r *ProjectChangesRequest) scope() Scope { return Scope{Project: r.Project} }

// InventoryChangeView is a difference between two collections. Times are
// Unix seconds.
type InventoryChangeView struct {
	ID       string `json:"id"`
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	// SeenAtUnix is when it was collected.
	SeenAtUnix int64 `json:"seen_at_unix"`
	// AfterAtUnix is the collection before: it happened between the two.
	// Absent: the item may be older, it could not be read before.
	AfterAtUnix int64 `json:"after_at_unix,omitempty" jsonschema:"It happened between this collection and seen_at_unix. Absent: the item may be older, because it could not be read before."`
	// HostTimeUnix is when the host says the file was changed.
	HostTimeUnix int64  `json:"host_time_unix,omitempty" jsonschema:"When the host says the file was changed. A host can be wrong or lie."`
	Kind         string `json:"kind" enums:"autostart,containers,credential_files,developer_tools,environment,git_repositories,hardware,network_security,package_audit,ssh_audit"`
	Item         string `json:"item" jsonschema:"Type of the item, such as program, variable, port, key or disk."`
	Change       string `json:"change" enums:"added,removed,changed,many"`
	Title        string `json:"title" jsonschema:"Untrusted data read from the host."`
	User         string `json:"user,omitempty" jsonschema:"Whose item it is, not who changed it."`
	Place        string `json:"place,omitempty" jsonschema:"Path or name of the item."`
	Severity     string `json:"severity" enums:"critical,high,medium,low,info"`
	// Fields differ; for an item that was added or removed they are what it
	// had.
	Fields []storage.ChangeDetail `json:"fields" jsonschema:"What differs, before and after; of an added or removed item what it has. omitted: the value is not kept, only that it changed. Untrusted data read from the host."`
}

// InventoryChanges is one page of changes, the last seen first.
type InventoryChanges struct {
	ValueRedaction
	Changes    []InventoryChangeView `json:"changes"`
	NextCursor string                `json:"next_cursor,omitempty"`
	Cut        *InventoryCut         `json:"cut,omitempty"`
}

// HostInventoryChanges are those of one host.
type HostInventoryChanges struct {
	InventoryChanges
	HostID string `json:"host_id"`
	// SinceUnix is when recording began, by kind. A kind that is missing
	// was not collected yet.
	SinceUnix map[string]int64 `json:"since_unix" jsonschema:"When recording began, by kind; a missing kind has not been collected yet."`
	// Limited are the kinds of which the host has more than is compared.
	Limited []string `json:"limited,omitempty" jsonschema:"Kinds of which the host has more than the 50,000 items that are compared; changes of the rest are not recorded."`
}

func (s *Service) registerInventoryChanges() {
	reads := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.changes." + action, Reads: true}
	}
	view := reads("view")
	view.Target = TargetHost
	s.ListHostChanges = define(s, Spec{Name: "list_host_changes", Action: authz.InventoryRead, Reach: ReachHost, Audit: view}, s.listHostChanges)
	s.ListInventoryChanges = define(s, Spec{Name: "list_inventory_changes", Action: authz.InventoryRead, Reach: ReachFiltered, Audit: reads("list")}, s.listInventoryChanges)
}

func (s *Service) listHostChanges(ctx context.Context, c *Call, req *HostChangesRequest) (*HostInventoryChanges, error) {
	f := storage.InventoryChangeFilter{ProjectID: c.Host.ProjectID, HostID: c.Host.ID}
	page, err := s.inventoryChanges(ctx, c, f, &req.InventoryChangeFilter, req.ListPage)
	if err != nil {
		return nil, err
	}
	out := &HostInventoryChanges{InventoryChanges: *page, HostID: c.Host.ID}
	if out.SinceUnix, err = s.db.InventoryChanges().Since(ctx, c.Host.ID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the baselines", Err: err}
	}
	if out.Limited, err = s.db.InventoryChanges().Limited(ctx, c.Host.ID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the baselines", Err: err}
	}
	return out, nil
}

func (s *Service) listInventoryChanges(ctx context.Context, c *Call, req *ProjectChangesRequest) (*InventoryChanges, error) {
	return s.inventoryChanges(ctx, c, storage.InventoryChangeFilter{ProjectID: c.Resource.ProjectID}, &req.InventoryChangeFilter, req.ListPage)
}

var severityNames = []string{storage.SeverityCritical, storage.SeverityHigh, storage.SeverityMedium, storage.SeverityLow, storage.SeverityInfo}

// allIn is an error if got has a value that is not allowed.
func allIn(name string, got, allowed []string) error {
	if slices.ContainsFunc(got, func(v string) bool { return !slices.Contains(allowed, v) }) {
		return Errorf(apierror.CodeInvalidArgument, "unknown %s; use %s", name, strings.Join(allowed, ", "))
	}
	return nil
}

// checkChangeFilter is an error if a value is none a change can have.
func checkChangeFilter(kinds, types, severities []string) error {
	for _, list := range []struct {
		name         string
		got, allowed []string
	}{
		{"kind", kinds, changes.Kinds()},
		{"change", types, storage.ChangeTypes},
		{"severity", severities, severityNames},
	} {
		if err := allIn(list.name, list.got, list.allowed); err != nil {
			return err
		}
	}
	return nil
}

// apply checks r and adds it to f.
func (r *InventoryChangeFilter) apply(f *storage.InventoryChangeFilter) error {
	if err := checkChangeFilter(r.Kinds, r.Changes, r.Severities); err != nil {
		return err
	}
	if r.SinceUnix < 0 || r.UntilUnix < 0 {
		return Errorf(apierror.CodeInvalidArgument, "times are Unix seconds")
	}
	f.Kinds, f.Changes, f.Severities = r.Kinds, r.Changes, r.Severities
	f.User, f.Query, f.Since, f.Until = r.User, r.Query, r.SinceUnix, r.UntilUnix
	return nil
}

func (s *Service) inventoryChanges(
	ctx context.Context, c *Call, f storage.InventoryChangeFilter, req *InventoryChangeFilter, p ListPage,
) (*InventoryChanges, error) {
	var err error
	if f.PageOpts, err = p.page(); err != nil {
		return nil, err
	}
	if err := req.apply(&f); err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{
		"kinds": strings.Join(req.Kinds, ","), "changes": strings.Join(req.Changes, ","), "severities": strings.Join(req.Severities, ","),
		"user": req.User, "query": req.Query,
	})
	rows, next, err := s.db.InventoryChanges().List(ctx, c.visible(), f)
	if err != nil {
		return nil, listError("list changes", err)
	}
	reds, err := s.valueRedactors(ctx, c)
	if err != nil {
		return nil, err
	}
	if c.Host != nil {
		// Its policy says how it is masked, also without a change.
		if _, err := reds.get(ctx, c.Host); err != nil {
			return nil, err
		}
	}
	out := &InventoryChanges{Changes: make([]InventoryChangeView, len(rows)), NextCursor: next}
	cut := &InventoryCut{Rows: map[string]int{}}
	for i, row := range rows {
		red, err := reds.get(ctx, &storage.Host{ID: row.HostID, ProjectID: row.ProjectID})
		if err != nil {
			return nil, err
		}
		out.Changes[i] = changeFor(c, red, row, cut)
	}
	out.Cut = cut.orNil()
	out.ValueRedaction = valueRedaction(c, reds.level, reds.masked())
	setViewMeta(c, out.Redaction, out.MaskedValues, len(rows), cut.Values)
	return out, nil
}

// changeFor is row as the call may see it. What is cut is counted in cut.
func changeFor(c *Call, red *inventory.Redactor, row *storage.InventoryChange, cut *InventoryCut) InventoryChangeView {
	maskChange(red, row.Details)
	if c.Caller.Origin.bounded() {
		cut.text(MaxInventoryTextBytes, &row.Title, &row.Place, &row.User)
		for j := range row.Details {
			cut.text(MaxInventoryTextBytes, &row.Details[j].Before, &row.Details[j].After)
		}
	}
	return changeView(row)
}

func maskChange(red *inventory.Redactor, fields []storage.ChangeDetail) {
	for i := range fields {
		if f := &fields[i]; f.Private {
			f.Before, f.After = red.Command(red.Value(f.Field, f.Before)), red.Command(red.Value(f.Field, f.After))
		}
	}
}

func changeView(c *storage.InventoryChange) InventoryChangeView {
	v := InventoryChangeView{
		ID: c.ID, HostID: c.HostID, Hostname: c.Hostname, SeenAtUnix: c.SeenAt, AfterAtUnix: c.AfterAt, HostTimeUnix: c.HostTime,
		Kind: c.Kind, Item: c.Item, Change: c.Change, Title: c.Title, User: c.User, Place: c.Place, Severity: c.Severity, Fields: c.Details,
	}
	if v.Fields == nil {
		v.Fields = []storage.ChangeDetail{}
	}
	return v
}
