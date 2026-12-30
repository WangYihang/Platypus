package operations

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Compares two hosts, one section at a time, from what is stored. Each side is
// redacted as in its own views, and masked values are not compared: "same" or
// "different" would let a caller test guesses.
//
// The snapshots are compressed documents, so the page is cut from the computed
// rows and not in SQL; the cursor is the last key.

// Hosts per comparison.
const (
	MinCompareHosts = 2
	MaxCompareHosts = 10
	// MaxMCPCompareValues are the values of a cell for a bounded caller.
	MaxMCPCompareValues = 5
)

// maxComparisons run at a time, exports included: each has the whole
// snapshots of its hosts in memory.
const maxComparisons = 2

// compareBounds cut what a comparison returns; what is compared is not
// cut. 0 is no bound.
type compareBounds struct {
	rows pageBounds
	// bytes ends a page early, after at least one row.
	bytes int
	// values per cell, valueBytes per value.
	values, valueBytes int
	// opens: a row that is cut can be asked for whole.
	opens bool
}

var (
	comparePage = compareBounds{rows: pageBounds{def: storage.DefaultPageLimit, max: storage.MaxPageLimit}, bytes: 4 << 20, values: 20, valueBytes: 4 << 10, opens: true}
	// compareOne is one row, asked for by its key.
	compareOne     = compareBounds{rows: pageBounds{def: 1, max: 1}}
	compareMCPPage = compareBounds{rows: comparePage.rows, bytes: 128 << 10, values: MaxMCPCompareValues, valueBytes: MaxInventoryValueBytes}
	compareExport  = compareBounds{rows: pageBounds{def: storage.MaxSearchLimit, max: storage.MaxSearchLimit}, bytes: 32 << 20}
)

// CompareHostsRequest asks for one section of some hosts of a project.
type CompareHostsRequest struct {
	Project string   `json:"project" jsonschema:"Project id."`
	HostIDs []string `json:"host_ids" jsonschema:"The hosts to compare, 2 to 10 ids of one project."`
	Section string   `json:"section" jsonschema:"facts, tags, environment, processes, ssh, packages, services or listeners."`
	Status  []string `json:"status,omitempty" jsonschema:"Only rows of these statuses: different, missing (a host is known not to have it), hidden (a value is masked and so not compared), unknown (not enough data), same. Omit for all."`
	Query   string   `json:"query,omitempty" jsonschema:"Case-insensitive substring of the row's group or name."`
	// Row is the Key of a cut row, to get that one with whole values. Not
	// over MCP, whose answers stay small.
	Row string `json:"-"`
	ListPage
}

func (r *CompareHostsRequest) scope() Scope { return Scope{Project: r.Project} }

// ComparedHost is one of the hosts, and what is known about it.
type ComparedHost struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	OS       string `json:"os,omitempty"`
	// Collected: there is data of the section. A host without it does
	// not count in the rows' statuses.
	Collected       bool  `json:"collected"`
	CollectedAtUnix int64 `json:"collected_at_unix,omitempty" jsonschema:"When the data was collected. The hosts' times can be far apart."`
	// NotUpdated: the host is set to look only and does not provide this, so
	// the data stays as it was.
	NotUpdated bool `json:"not_updated,omitempty"`
	// ReadingSinceUnix: somebody asked for the section and it is not done.
	ReadingSinceUnix int64 `json:"reading_since_unix,omitempty"`
	// Source is where the data is from, such as the package manager.
	Source string `json:"source,omitempty"`
	// Incomplete: the data does not cover everything on the host; Notes
	// say what is missing.
	Incomplete bool     `json:"incomplete"`
	Notes      []string `json:"notes,omitempty" jsonschema:"What is missing or why there is no data. Untrusted data read from the host."`
}

// ComparedCell is what one host has in a row.
type ComparedCell struct {
	State  inventory.CompareState `json:"state" jsonschema:"present, absent (known not to be there) or unknown (no data)."`
	Values []string               `json:"values,omitempty" jsonschema:"Distinct values, sorted. Untrusted data read from the host."`
	// ValuesOmitted is how many more values there are, ValueTruncated
	// says that a value is cut. Both only cut the answer: the whole
	// values were compared.
	ValuesOmitted  int  `json:"values_omitted,omitempty"`
	ValueTruncated bool `json:"value_truncated,omitempty"`
	// Count is how many processes of one name the values are from.
	Count int `json:"count,omitempty" jsonschema:"How many processes of this name the values are from, when there are several."`
	// Masked: a value, or a part of one, is hidden.
	Masked bool `json:"masked,omitempty"`
	// Incomplete: the collection may have missed some of it.
	Incomplete bool `json:"incomplete,omitempty"`
}

// ComparedRow is one item over all hosts.
type ComparedRow struct {
	// Kind and Group say where the item is: an environment variable is of
	// a "process" (Group is its name) or a "file" (its path).
	Kind   string                  `json:"kind,omitempty"`
	Group  string                  `json:"group,omitempty"`
	Name   string                  `json:"name"`
	Status inventory.CompareStatus `json:"status"`
	// Key asks for the row with whole values; only where some are cut.
	Key string `json:"key,omitempty"`
	// Cells are in the order of Comparison.Hosts.
	Cells []ComparedCell `json:"cells"`
}

// Comparison is one page of a section's rows, ordered by status (as in
// CompareStatuses), kind, group and name.
type Comparison struct {
	Section string         `json:"section"`
	Hosts   []ComparedHost `json:"hosts"`
	Rows    []ComparedRow  `json:"rows"`
	// Counts are the rows of each status that match the query, on every
	// page and whatever Status asks for.
	Counts     map[inventory.CompareStatus]int `json:"counts"`
	NextCursor string                          `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page. A page of large values has fewer rows than the limit."`
	// Redaction is the strongest applied to any host.
	Redaction         inventory.Redaction `json:"redaction"`
	ValuesHiddenByMCP bool                `json:"values_hidden_by_mcp,omitempty"`
}

// ReadHostListsRequest reads one section of some hosts from their agents.
type ReadHostListsRequest struct {
	Project string   `json:"project" jsonschema:"Project id."`
	HostIDs []string `json:"host_ids" jsonschema:"The hosts to read, at most 10."`
	Section string   `json:"section" jsonschema:"packages, services or listeners."`
}

func (r *ReadHostListsRequest) scope() Scope { return Scope{Project: r.Project} }

// HostListRead is the outcome for one host.
type HostListRead struct {
	HostID string `json:"host_id"`
	// Error is empty when the list was read and stored.
	Error string `json:"error,omitempty"`
	// Reading: it takes longer, and will be stored. The status of the host's
	// inventory says when, or why not.
	Reading *StillReading `json:"reading,omitempty"`
}

// HostListsRead has the outcome of each host, in the order asked for.
type HostListsRead struct {
	Hosts []HostListRead `json:"hosts"`
}

func (s *Service) registerInventoryCompare() {
	s.CompareHosts = define(s, Spec{
		Name:   "compare_hosts",
		Action: authz.InventoryRead,
		Reach:  ReachFiltered,
		Audit:  &AuditSpec{Category: storage.CategoryProject, Action: "inventory.compare"},
	}, s.compareHosts(false))
	s.ExportHostComparison = define(s, Spec{
		Name:        "export_host_comparison",
		Action:      authz.InventoryRead,
		Reach:       ReachFiltered,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryProject, Action: "inventory.compare.export"},
	}, s.compareHosts(true))
	s.ReadHostLists = define(s, Spec{
		Name:        "read_host_lists",
		Action:      authz.RPCInvoke,
		Reach:       ReachFiltered,
		HostUser:    HostUserReport,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryProject, Action: "inventory.compare.read"},
	}, s.readHostLists)
}

// compareSection says who may compare a section, besides
// inventory:read, and loads a host's side of it.
type compareSection struct {
	action authz.Action
	load   func(s *Service, ctx context.Context, red *inventory.Redactor, h *storage.Host) (*compareSide, error)
}

// read names the reading that brings the section, "" for one that is collected.
func (r *CompareHostsRequest) read() string {
	if compareSections[r.Section].action != authz.RPCInvoke {
		return ""
	}
	return inventory.ListRead(r.Section)
}

// compareSide is a host's data and what there is to say about it.
type compareSide struct {
	inventory.CompareSide
	at         int64
	source     string
	incomplete bool
	notes      []string
	// kind of inventory or host list it is from; empty for another source.
	kind string
}

// compareSections: packages, services and listeners need what the host's
// own views of them need.
var compareSections = map[string]compareSection{
	"facts":                   {authz.HostsRead, (*Service).compareFacts},
	"tags":                    {authz.HostsRead, (*Service).compareTags},
	"environment":             {authz.InventoryRead, (*Service).compareEnvironment},
	"processes":               {authz.InventoryRead, (*Service).compareProcesses},
	"ssh":                     {authz.InventoryRead, (*Service).compareSSH},
	storage.HostListPackages:  {authz.RPCInvoke, compareHostList(storage.HostListPackages)},
	storage.HostListServices:  {authz.RPCInvoke, compareHostList(storage.HostListServices)},
	storage.HostListListeners: {authz.RPCInvoke, compareHostList(storage.HostListListeners)},
}

// maxCompareNotes bounds a host's notes in the answer.
const maxCompareNotes = 20

func (s *Service) compareHosts(export bool) RunFunc[CompareHostsRequest, Comparison] {
	return func(ctx context.Context, c *Call, req *CompareHostsRequest) (*Comparison, error) {
		c.setMeta("section", TruncateForAudit(req.Section, 32))
		c.setMeta("host_ids", req.HostIDs[:min(len(req.HostIDs), MaxCompareHosts)])
		setSearchMeta(c, map[string]string{"query": req.Query})
		section, ok := compareSections[req.Section]
		if !ok {
			return nil, Errorf(apierror.CodeInvalidArgument, "section must be facts, tags, environment, processes, ssh, packages, services or listeners")
		}
		if err := s.mayInProject(ctx, c.Caller, section.action, req.Project); err != nil {
			return nil, fromAuthz(err)
		}
		view, err := newCompareView(req, compareBoundsFor(c, req, export))
		if err != nil {
			return nil, err
		}
		hosts, err := s.namedHosts(ctx, c.visible(), req.Project, req.HostIDs, MinCompareHosts)
		if err != nil {
			return nil, err
		}
		reds, err := s.valueRedactors(ctx, c)
		if err != nil {
			return nil, err
		}
		done, err := s.comparing.take(ctx)
		if err != nil {
			return nil, err
		}
		defer done()
		compared, sides, err := s.comparedSides(ctx, section, req.read(), reds, hosts)
		if err != nil {
			return nil, err
		}
		out := &Comparison{Section: req.Section, Hosts: compared, ValuesHiddenByMCP: c.Caller.MaskInventoryValues}
		cut := view.page(out, inventory.Compare(sides))
		out.Redaction = reds.level
		setViewMeta(c, out.Redaction, reds.masked(), len(out.Rows), cut)
		return out, nil
	}
}

// comparedSides loads the section of each host. read names the reading of a list
// that only a person starts, or is empty.
func (s *Service) comparedSides(ctx context.Context, section compareSection, read string, reds *hostRedactors, hosts []*storage.Host) ([]ComparedHost, []*inventory.CompareSide, error) {
	compared, sides := make([]ComparedHost, len(hosts)), make([]*inventory.CompareSide, len(hosts))
	for i, h := range hosts {
		red, err := reds.get(ctx, h)
		if err != nil {
			return nil, nil, err
		}
		side, err := section.load(s, ctx, red, h)
		if err != nil {
			return nil, nil, err
		}
		if i > 0 {
			side.Seal(sides[i-1])
		} else {
			side.Seal(nil)
		}
		compared[i], sides[i] = comparedHost(h, side), &side.CompareSide
		compared[i].NotUpdated = side.Collected && side.kind != "" && notUpdated(h, side.kind)
		if read == "" {
			continue
		}
		reading, _, err := s.db.HostWork().OnHost(ctx, h.ID)
		if err != nil {
			return nil, nil, &Error{Kind: apierror.CodeInternal, Msg: "load what is being read", Err: err}
		}
		compared[i].ReadingSinceUnix = unixOrZero(reading[read])
	}
	return compared, sides, nil
}

func compareBoundsFor(c *Call, req *CompareHostsRequest, export bool) compareBounds {
	switch {
	case export:
		return compareExport
	case c.Caller.Origin.bounded():
		return compareMCPPage
	case req.Row != "":
		return compareOne
	}
	return comparePage
}

// namedHosts are the project's hosts with these ids, in their order and
// each once: at least least of them, at most MaxCompareHosts.
func (s *Service) namedHosts(ctx context.Context, reach storage.HostReach, project string, ids []string, least int) ([]*storage.Host, error) {
	ids = distinct(ids, func(id string) string { return id })
	if len(ids) < least || len(ids) > MaxCompareHosts {
		return nil, Errorf(apierror.CodeInvalidArgument, "%d different host ids given; it takes %d to %d", len(ids), least, MaxCompareHosts)
	}
	seen, err := s.db.Hosts().Reached(ctx, reach, ids...)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
	}
	hosts := make([]*storage.Host, len(ids))
	for i, id := range ids {
		h, err := s.db.Hosts().GetByID(ctx, id)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
		}
		if err != nil || !seen[id] || h.ProjectID != project || h.ArchivedAt != nil {
			return nil, Errorf(apierror.CodeNotFound, "host %q is not in this project, or is archived", id)
		}
		hosts[i] = h
	}
	return hosts, nil
}

func comparedHost(h *storage.Host, side *compareSide) ComparedHost {
	notes := side.notes
	if n := len(notes) - maxCompareNotes; n > 0 {
		notes = append(slices.Clone(notes[:maxCompareNotes]), fmt.Sprintf("and %d more", n))
	}
	return ComparedHost{
		HostID: h.ID, Hostname: h.Hostname, OS: h.OS, Collected: side.Collected, CollectedAtUnix: side.at,
		Source: side.source, Incomplete: side.incomplete, Notes: notes,
	}
}

// compareView is which rows a request wants.
type compareView struct {
	statuses []string
	query    string
	after    *inventory.ComparePlace
	only     *inventory.CompareKey
	limit    int
	bounds   compareBounds
}

func newCompareView(req *CompareHostsRequest, b compareBounds) (*compareView, error) {
	for _, st := range req.Status {
		if !slices.Contains(inventory.CompareStatuses, inventory.CompareStatus(st)) {
			return nil, Errorf(apierror.CodeInvalidArgument, "status must be different, missing, hidden, unknown or same")
		}
	}
	opts, err := req.page()
	if err != nil {
		return nil, err
	}
	v := &compareView{
		statuses: req.Status, query: strings.ToLower(strings.TrimSpace(req.Query)),
		limit: boundedLimit(opts.Limit, b.rows), bounds: b,
	}
	if req.Cursor != "" {
		if v.after = decodeCompareKey[inventory.ComparePlace](req.Cursor); v.after == nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "invalid cursor")
		}
	}
	if req.Row != "" {
		if v.only = decodeCompareKey[inventory.CompareKey](req.Row); v.only == nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "invalid row")
		}
	}
	return v, nil
}

func encodeCompareKey(key any) string {
	raw, _ := json.Marshal(key)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCompareKey[K any](s string) *K {
	var key *K
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, &key) != nil {
		return nil
	}
	return key
}

func (v *compareView) matches(r *inventory.CompareRow) bool {
	if v.only != nil {
		return r.CompareKey == *v.only
	}
	return v.query == "" || strings.Contains(strings.ToLower(r.Name), v.query) || strings.Contains(strings.ToLower(r.Group), v.query)
}

// wants reports whether a row that matches is to be listed on this page
// or a later one.
func (v *compareView) wants(r *inventory.CompareRow) bool {
	return (len(v.statuses) == 0 || slices.Contains(v.statuses, string(r.Status))) &&
		(v.after == nil || r.Compare(*v.after) > 0)
}

// page fills in out's rows, counts and cursor, and returns how many cells
// it cut.
func (v *compareView) page(out *Comparison, compared *inventory.Compared) int {
	out.Rows, out.Counts = []ComparedRow{}, map[inventory.CompareStatus]int{}
	for _, st := range inventory.CompareStatuses {
		out.Counts[st] = 0
	}
	cut, size, last := 0, 0, inventory.ComparePlace{}
	for i := range compared.Rows {
		r := &compared.Rows[i]
		if !v.matches(r) {
			continue
		}
		out.Counts[r.Status]++
		if !v.wants(r) || out.NextCursor != "" {
			continue
		}
		if len(out.Rows) == v.limit || (len(out.Rows) > 0 && size >= v.bounds.bytes) {
			out.NextCursor = encodeCompareKey(last)
			continue
		}
		row, n, bytes := v.row(r, compared.Cells(r), out.Section == "processes" || r.Kind == compareKindProcess)
		if n > 0 && v.bounds.opens {
			row.Key = encodeCompareKey(r.CompareKey)
		}
		out.Rows = append(out.Rows, row)
		cut, size, last = cut+n, size+bytes, r.ComparePlace
	}
	return cut
}

func (v *compareView) row(r *inventory.CompareRow, cells []inventory.CompareCell, count bool) (row ComparedRow, cut, size int) {
	row = ComparedRow{Kind: r.Kind, Group: r.Group, Name: r.Name, Status: r.Status, Cells: make([]ComparedCell, len(cells))}
	size = len(r.Group) + len(r.Name)
	for i := range cells {
		cell := v.cell(&cells[i])
		if count && cells[i].Count > 1 {
			cell.Count = cells[i].Count
		}
		for _, val := range cell.Values {
			size += len(val)
		}
		cut += boolInt(cell.ValueTruncated || cell.ValuesOmitted > 0)
		row.Cells[i] = cell
	}
	return row, cut, size
}

// cell cuts c to the bounds.
func (v *compareView) cell(c *inventory.CompareCell) ComparedCell {
	cell := ComparedCell{State: c.State, Values: c.Values, Masked: c.Masked, Incomplete: c.Uncertain}
	if n := len(c.Values) - v.bounds.values; v.bounds.values > 0 && n > 0 {
		cell.Values, cell.ValuesOmitted = c.Values[:v.bounds.values], n
	}
	if v.bounds.valueBytes > 0 {
		for j := range cell.Values {
			short, did := clipText(cell.Values[j], v.bounds.valueBytes)
			cell.Values[j], cell.ValueTruncated = short, cell.ValueTruncated || did
		}
	}
	return cell
}

// --- reading the lists that are not collected ---

func (s *Service) readHostLists(ctx context.Context, c *Call, req *ReadHostListsRequest) (*HostListsRead, error) {
	c.setMeta("section", TruncateForAudit(req.Section, 32))
	if section, ok := compareSections[req.Section]; !ok || section.action != authz.RPCInvoke {
		return nil, Errorf(apierror.CodeInvalidArgument, "section must be packages, services or listeners")
	}
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "live agent links not configured")
	}
	hosts, err := s.namedHosts(ctx, c.visible(), req.Project, req.HostIDs, 1)
	if err != nil {
		return nil, err
	}
	out := &HostListsRead{Hosts: make([]HostListRead, len(hosts))}
	var wg sync.WaitGroup
	for i, h := range hosts {
		out.Hosts[i].HostID = h.ID
		wg.Go(func() {
			err := log.Guard("a host's list", func() error { return s.readHostList(ctx, c, h, req.Section) })
			if on, ok := errors.AsType[*StillReading](err); ok {
				out.Hosts[i].Reading = on
			} else if err != nil {
				out.Hosts[i].Error = err.Error()
			}
		})
	}
	wg.Wait()
	failed, reading := 0, 0
	for _, h := range out.Hosts {
		failed += boolInt(h.Error != "")
		reading += boolInt(h.Reading != nil)
	}
	c.setMeta("hosts", len(hosts))
	c.setMeta("failed", failed)
	if reading > 0 {
		c.setMeta("still_reading", reading)
	}
	return out, nil
}

func (s *Service) readHostList(ctx context.Context, c *Call, h *storage.Host, kind string) error {
	pol, err := s.db.InventoryPolicies().Effective(ctx, h.ProjectID, h.ID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	if policyMode(pol) == storage.InventoryModeDisabled {
		return errCollectionDisabled
	}
	err = s.readAs(ctx, c, h, inventory.ListRead(kind), inventory.Timeout, false, func(ctx context.Context) error {
		return inventory.RefreshHostList(ctx, s.links, s.db, h, kind)
	})
	if err != nil {
		return collectErr(err)
	}
	return nil
}
