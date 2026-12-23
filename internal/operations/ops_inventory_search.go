package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Fleet-wide inventory search and export (#464). Both run over the
// stored data of one project's live hosts, under the same permissions
// and redaction as the per-host views: inventory:read for environment
// variables (values masked unless the caller also holds
// inventory:secrets), inventory:history for command history (masked
// by each host's policy). Matching runs on the redacted text, so a
// search never reveals more than the caller could read on the host
// itself. Exports are the same queries with a larger bound, audited
// and rate limited separately.

// DefaultSearchLimit is the row bound of a search page; an export
// defaults to storage.MaxSearchLimit, which also caps both.
const DefaultSearchLimit = 200

// EnvSearchRequest filters environment variables across a project.
type EnvSearchRequest struct {
	Project string   `json:"project" jsonschema:"Project id."`
	HostIDs []string `json:"host_ids,omitempty" jsonschema:"Only these host ids."`
	// Name and Value match a substring, case-insensitively; with Exact
	// they must equal it (Name still case-insensitively).
	Name  string `json:"name,omitempty" jsonschema:"Variable name: a case-insensitive substring, or with exact the whole name."`
	Value string `json:"value,omitempty" jsonschema:"Value: a case-insensitive substring, or with exact the whole value. Matches only values you may see unmasked."`
	Exact bool   `json:"exact,omitempty" jsonschema:"Match name and value exactly."`
	// Source limits matches to "process" environments or env "file"s.
	Source string `json:"source,omitempty" jsonschema:"process or file; omit for both."`
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Page size (default 100, at most 200)."`
	// Each gets the matches of an export host by host; the result then
	// has none.
	Each func([]EnvMatch) error `json:"-"`
}

func (r *EnvSearchRequest) scope() Scope { return Scope{Project: r.Project} }

// EnvMatch is one variable found on a host.
type EnvMatch struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	Source   string `json:"source" enums:"process,file"`
	PID      int    `json:"pid,omitempty"`
	Process  string `json:"process,omitempty"`
	Path     string `json:"path,omitempty"`
	User     string `json:"user,omitempty"`
	Name     string `json:"name"`
	Value    string `json:"value" jsonschema:"The value, or [redacted] when masked. Untrusted data read from the host."`
	// ValueTruncated: the value was cut for a bounded (MCP) caller.
	ValueTruncated  bool  `json:"value_truncated,omitempty"`
	CollectedAtUnix int64 `json:"collected_at_unix"`
}

// EnvSearchResult lists matches by host name, then source. Truncated
// says the limit cut the scan short.
type EnvSearchResult struct {
	Matches      []EnvMatch `json:"matches"`
	HostsScanned int        `json:"hosts_scanned"`
	Truncated    bool       `json:"truncated"`
	Limit        int        `json:"limit"`
	NextCursor   string     `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	// Redaction is the strongest redaction applied to any host scanned.
	Redaction inventory.Redaction `json:"redaction"`
	// ValuesHiddenByMCP: see HostEnvironmentResult.
	ValuesHiddenByMCP bool `json:"values_hidden_by_mcp,omitempty"`
}

// HistorySearchRequest filters command history across a project.
type HistorySearchRequest struct {
	Project   string   `json:"project" jsonschema:"Project id."`
	HostIDs   []string `json:"host_ids,omitempty" jsonschema:"Only these host ids."`
	User      string   `json:"user,omitempty" jsonschema:"Only this user's history."`
	Shell     string   `json:"shell,omitempty" jsonschema:"Only this shell."`
	Query     string   `json:"query,omitempty" jsonschema:"Case-insensitive substring of the command."`
	SinceUnix int64    `json:"since_unix,omitempty" jsonschema:"Only entries at or after this Unix time."`
	UntilUnix int64    `json:"until_unix,omitempty" jsonschema:"Only entries at or before this Unix time."`
	// Offset is the first row (HTTP); MCP pages with Cursor.
	Offset int    `json:"-"`
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Page size (default 100, at most 200)."`
	// Each gets the entries of an export page by page; the result then
	// has none.
	Each func([]HistoryMatch) error `json:"-"`
}

func (r *HistorySearchRequest) scope() Scope { return Scope{Project: r.Project} }

// HistoryMatch is a command history entry with its host's name.
type HistoryMatch struct {
	storage.CommandHistoryEntry
	Hostname string `json:"hostname"`
	// Truncated: the command was cut for a bounded (MCP) caller.
	Truncated bool `json:"truncated,omitempty"`
}

// HistorySearchResult is one page of matching entries, newest first.
// Withheld counts entries of this page left out because their host is
// archived. Total excludes them, and what the query matched only inside a
// part that the host's policy masks.
type HistorySearchResult struct {
	Entries []HistoryMatch `json:"entries"`
	// Every match, but for those of this page that were withheld.
	Total  int `json:"total"`
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
	// Matches of this page on hosts that are archived.
	Withheld   int                 `json:"withheld,omitempty"`
	NextCursor string              `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Redaction  inventory.Redaction `json:"redaction"`
	// matches and masked are for the activity row: the entries, also those
	// that went to Each, and the values masked.
	matches, masked int
}

func (s *Service) registerInventorySearch() {
	s.SearchEnvironment = define(s, Spec{
		Name:   "search_environment",
		Action: authz.InventoryRead,
		Audit:  &AuditSpec{Category: storage.CategoryProject, Action: "inventory.env.search"},
	}, s.searchEnvironment(false))
	s.ExportEnvironment = define(s, Spec{
		Name:        "export_environment",
		Action:      authz.InventoryRead,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryProject, Action: "inventory.env.export"},
	}, s.searchEnvironment(true))
	s.SearchCommandHistory = define(s, Spec{
		Name:   "search_command_history",
		Action: authz.InventoryHistory,
		Audit:  &AuditSpec{Category: storage.CategoryProject, Action: "inventory.history.search"},
	}, s.searchCommandHistory(false))
	s.ExportCommandHistory = define(s, Spec{
		Name:        "export_command_history",
		Action:      authz.InventoryHistory,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryProject, Action: "inventory.history.export"},
	}, s.searchCommandHistory(true))
}

// searchLimit is a request's row bound: the default for a search page,
// the maximum for an export. A bounded caller's search pages are
// clamped to searchPages.
func searchLimit(limit int, export, bounded bool) int {
	switch {
	case bounded && !export:
		return boundedLimit(limit, searchPages)
	case limit > 0:
		return min(limit, storage.MaxSearchLimit)
	case export:
		return storage.MaxSearchLimit
	}
	return DefaultSearchLimit
}

func validLimit(limit int) error {
	if limit < 0 || limit > storage.MaxSearchLimit {
		return Errorf(apierror.CodeInvalidArgument, "limit must be between 0 and %d", storage.MaxSearchLimit)
	}
	return nil
}

// projectHosts returns the project's live hosts, narrowed to ids when
// given.
func (s *Service) projectHosts(ctx context.Context, project string, ids []string) ([]*storage.Host, error) {
	hosts, err := s.db.Hosts().ListByProject(ctx, project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	if len(ids) == 0 {
		return hosts, nil
	}
	return slices.DeleteFunc(hosts, func(h *storage.Host) bool { return !slices.Contains(ids, h.ID) }), nil
}

func setSearchMeta(c *Call, kv map[string]string) {
	for k, v := range kv {
		if v != "" {
			c.setMeta(k, v)
		}
	}
}

// hostRedactors builds one redactor per host, under that host's own
// policy, and remembers the strongest level applied.
type hostRedactors struct {
	s *Service
	c *Call
	// build makes a host's redactor from its effective policy.
	build  func(*storage.InventoryPolicy) *inventory.Redactor
	byHost map[string]*inventory.Redactor
	level  inventory.Redaction
}

func (s *Service) newHostRedactors(c *Call, build func(*storage.InventoryPolicy) *inventory.Redactor) *hostRedactors {
	return &hostRedactors{s: s, c: c, build: build, byHost: map[string]*inventory.Redactor{}, level: inventory.RedactNone}
}

func (h *hostRedactors) get(ctx context.Context, host *storage.Host) (*inventory.Redactor, error) {
	if r := h.byHost[host.ID]; r != nil {
		return r, nil
	}
	pol, err := h.s.redactionPolicy(ctx, h.c, host)
	if err != nil {
		return nil, err
	}
	r := h.build(pol)
	h.byHost[host.ID] = r
	if redactionRank[r.Level()] > redactionRank[h.level] {
		h.level = r.Level()
	}
	return r, nil
}

// masked is the number of values masked over every host.
func (h *hostRedactors) masked() int {
	n := 0
	for _, r := range h.byHost {
		n += r.Masked()
	}
	return n
}

var redactionRank = map[inventory.Redaction]int{inventory.RedactNone: 0, inventory.RedactPolicy: 1, inventory.RedactAll: 2}

// --- environment ---

// envMatcher decides whether one (redacted) variable matches.
type envMatcher struct {
	name, value string
	exact       bool
}

func newEnvMatcher(req *EnvSearchRequest) envMatcher {
	m := envMatcher{name: strings.TrimSpace(req.Name), value: req.Value, exact: req.Exact}
	if !m.exact {
		m.name, m.value = strings.ToLower(m.name), strings.ToLower(m.value)
	}
	return m
}

func (m envMatcher) match(name, value string) bool {
	if m.exact {
		return (m.name == "" || strings.EqualFold(name, m.name)) && (m.value == "" || value == m.value)
	}
	return (m.name == "" || strings.Contains(strings.ToLower(name), m.name)) &&
		(m.value == "" || strings.Contains(strings.ToLower(value), m.value))
}

// unescaped is ASCII text that is the same in JSON.
var unescaped = regexp.MustCompile(`^[ !#-%'-;=?-\[\]-~]+$`)

// in reports whether a stored snapshot can have a match: false when the
// name or value is nowhere in its text. Decoding it takes longer than all
// the rest.
func (m envMatcher) in(payload []byte) bool {
	lower := bytes.ToLower(payload)
	for _, part := range []string{m.name, m.value} {
		if unescaped.MatchString(part) && !bytes.Contains(lower, []byte(strings.ToLower(part))) {
			return false
		}
	}
	return true
}

func validSource(source string) error {
	switch source {
	case "", "process", "file":
		return nil
	}
	return Errorf(apierror.CodeInvalidArgument, "source must be process or file")
}

// validEnvSearch checks a request; a bounded caller's limit is clamped
// rather than refused.
func validEnvSearch(req *EnvSearchRequest, bounded bool) error {
	if err := validSource(req.Source); err != nil {
		return err
	}
	if bounded {
		return nil
	}
	return validLimit(req.Limit)
}

func (s *Service) searchEnvironment(export bool) func(context.Context, *Call, *EnvSearchRequest) (*EnvSearchResult, error) {
	return func(ctx context.Context, c *Call, req *EnvSearchRequest) (*EnvSearchResult, error) {
		bounded := c.Caller.Origin.bounded() && !export
		start, err := envSearchStart(c, req, bounded)
		if err != nil {
			return nil, err
		}
		hosts, err := s.projectHosts(ctx, req.Project, req.HostIDs)
		if err != nil {
			return nil, err
		}
		reds, err := s.valueRedactors(ctx, c)
		if err != nil {
			return nil, err
		}
		out := &EnvSearchResult{Limit: searchLimit(req.Limit, export, c.Caller.Origin.bounded()), ValuesHiddenByMCP: c.Caller.MaskInventoryValues}
		sink := newEnvSink(start, out.Limit, bounded)
		sink.each = req.Each
		if out.HostsScanned, err = s.scanEnv(ctx, hosts, reds, newEnvMatcher(req), req.Source, sink); err != nil {
			return nil, err
		}
		out.Matches, out.Truncated, out.Redaction = sink.rows, sink.full, reds.level
		if sink.full && !export {
			out.NextCursor = strconv.Itoa(start + sink.kept)
		}
		c.setMeta("matches", sink.kept)
		setViewMeta(c, out.Redaction, reds.masked(), sink.kept, sink.clipped)
		return out, nil
	}
}

// envSearchStart checks a search, records its filters and returns the
// first match of the page. The value searched for is not logged: it
// may be a secret.
func envSearchStart(c *Call, req *EnvSearchRequest, bounded bool) (int, error) {
	if err := validEnvSearch(req, bounded); err != nil {
		return 0, err
	}
	start, err := cursorOffset(req.Cursor, 0)
	if err != nil {
		return 0, err
	}
	setSearchMeta(c, map[string]string{"name": req.Name, "source": req.Source})
	if req.Value != "" {
		c.setMeta("value_query", true)
	}
	return start, nil
}

// valueRedactors builds per-host redactors for environment values the
// caller may or may not see (canSeeValues).
func (s *Service) valueRedactors(ctx context.Context, c *Call) (*hostRedactors, error) {
	canSee, err := s.canSeeValues(ctx, c)
	if err != nil {
		return nil, err
	}
	return s.newHostRedactors(c, func(p *storage.InventoryPolicy) *inventory.Redactor { return inventory.NewRedactor(p, canSee) }), nil
}

// scanEnv scans hosts in order until sink is full and returns how many
// hosts had a snapshot.
func (s *Service) scanEnv(ctx context.Context, hosts []*storage.Host, reds *hostRedactors, m envMatcher, source string, sink *envSink) (int, error) {
	scanned := 0
	for _, h := range hosts {
		if sink.full {
			break
		}
		ok, _, err := s.scanHostEnv(ctx, h, reds, m, source, sink)
		if err == nil {
			err = sink.flush()
		}
		if err != nil {
			return 0, err
		}
		scanned += boolInt(ok)
	}
	return scanned, nil
}

// envSink collects matching variables: it skips the first skip
// matches, keeps limit rows (0: all) with values cut at clip bytes
// (0: whole), and once full either stops the scan or, with countAll,
// keeps counting matches in seen.
type envSink struct {
	skip, limit, clip int
	countAll          bool
	rows              []EnvMatch
	// each, if set, gets the rows at each flush.
	each func([]EnvMatch) error
	// seen counts matches, skipped ones included; kept those that became
	// rows; clipped the values cut.
	seen, kept, clipped int
	// full: a match was found past the limit.
	full bool
}

// newEnvSink is a sink for the page at start of limit rows; a bounded
// caller's values are cut at MaxInventoryValueBytes.
func newEnvSink(start, limit int, bounded bool) *envSink {
	k := &envSink{skip: start, limit: limit, rows: []EnvMatch{}}
	if bounded {
		k.clip = MaxInventoryValueBytes
	}
	return k
}

func (k *envSink) flush() error {
	if k.each == nil || len(k.rows) == 0 {
		return nil
	}
	rows := k.rows
	k.rows = rows[:0]
	return k.each(rows)
}

// add offers one matching row; false stops the scan.
func (k *envSink) add(row EnvMatch) bool {
	k.seen++
	if k.seen <= k.skip {
		return true
	}
	if k.limit > 0 && k.kept >= k.limit {
		k.full = true
		return k.countAll
	}
	if k.clip > 0 {
		row.Value, row.ValueTruncated = clipText(row.Value, k.clip)
		k.clipped += boolInt(row.ValueTruncated)
	}
	k.rows = append(k.rows, row)
	k.kept++
	return true
}

// scanHostEnv offers a host's matching variables to sink. It reports
// whether the host had a readable snapshot and when it was collected.
func (s *Service) scanHostEnv(
	ctx context.Context, h *storage.Host, reds *hostRedactors, m envMatcher, source string, sink *envSink,
) (bool, int64, error) {
	snap, err := s.db.EnvSnapshots().Get(ctx, h.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, &Error{Kind: apierror.CodeInternal, Msg: "load environment snapshot", Err: err}
	}
	red, err := reds.get(ctx, h)
	if err != nil {
		return false, 0, err
	}
	// Only for who may see the values: the text has them, and the time a
	// search takes would tell others what is in them.
	if red.Level() == inventory.RedactNone && !m.in(snap.Payload) {
		return true, snap.CollectedAtUnix, nil
	}
	var decoded inventory.Snapshot
	if json.Unmarshal(snap.Payload, &decoded) != nil {
		return false, 0, nil
	}
	view := red.Snapshot(&decoded)
	base := EnvMatch{HostID: h.ID, Hostname: h.Hostname, CollectedAtUnix: snap.CollectedAtUnix}
	if source != "file" && !appendProcessVars(sink, base, view.Processes, m) {
		return true, snap.CollectedAtUnix, nil
	}
	if source != "process" {
		for _, f := range view.Files {
			row := base
			row.Source, row.Path, row.User = "file", f.Path, f.User
			if !appendVars(sink, row, f.Variables, m) {
				break
			}
		}
	}
	return true, snap.CollectedAtUnix, nil
}

func appendProcessVars(sink *envSink, base EnvMatch, procs []inventory.EnvProcess, m envMatcher) bool {
	for _, p := range procs {
		row := base
		row.Source, row.PID, row.Process, row.User = "process", p.PID, p.Name, p.User
		if !appendVars(sink, row, p.Environment, m) {
			return false
		}
	}
	return true
}

// appendVars offers the variables matching m, in name order; false
// once the sink stops the scan.
func appendVars(sink *envSink, row EnvMatch, vars map[string]string, m envMatcher) bool {
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		if !m.match(k, vars[k]) {
			continue
		}
		row.Name, row.Value = k, vars[k]
		if !sink.add(row) {
			return false
		}
	}
	return true
}

// --- command history ---

func validHistorySearch(req *HistorySearchRequest, bounded bool) error {
	switch {
	case req.Offset < 0:
		return Errorf(apierror.CodeInvalidArgument, "offset must not be negative")
	case req.SinceUnix > 0 && req.UntilUnix > 0 && req.SinceUnix > req.UntilUnix:
		return Errorf(apierror.CodeInvalidArgument, "since is after until")
	case bounded:
		return nil
	}
	return validLimit(req.Limit)
}

func (s *Service) searchCommandHistory(export bool) func(context.Context, *Call, *HistorySearchRequest) (*HistorySearchResult, error) {
	return func(ctx context.Context, c *Call, req *HistorySearchRequest) (*HistorySearchResult, error) {
		bounded := c.Caller.Origin.bounded() && !export
		if err := validHistorySearch(req, bounded); err != nil {
			return nil, err
		}
		start, err := cursorOffset(req.Cursor, req.Offset)
		if err != nil {
			return nil, err
		}
		setSearchMeta(c, map[string]string{"user": req.User, "shell": req.Shell, "query": req.Query})
		hosts, err := s.projectHosts(ctx, req.Project, nil)
		if err != nil {
			return nil, err
		}
		visible, err := s.visibleHistory(ctx, c, hosts, req.Query)
		if err != nil {
			return nil, err
		}
		search := storage.CommandHistorySearch{
			ProjectID: req.Project, HostIDs: req.HostIDs, User: req.User, Shell: req.Shell, Query: req.Query,
			SinceUnix: req.SinceUnix, UntilUnix: req.UntilUnix, Offset: start, Visible: visible,
			Limit: searchLimit(req.Limit, export, c.Caller.Origin.bounded()),
		}
		out, page, err := s.readHistory(ctx, c, search, hosts, req.Each)
		if err != nil {
			return nil, err
		}
		cut := 0
		if bounded {
			cut = clipHistoryMatches(out.Entries)
			out.NextCursor = nextCursor(start, len(page.Entries), page.Total)
		}
		c.setMeta("matches", out.matches)
		setViewMeta(c, out.Redaction, out.masked, out.matches, cut)
		return out, nil
	}
}

// clipHistoryMatches cuts each command at MaxHistoryCommandBytes and
// returns how many it cut.
func clipHistoryMatches(entries []HistoryMatch) int {
	cut := 0
	for i := range entries {
		entries[i].Command, entries[i].Truncated = clipText(entries[i].Command, MaxHistoryCommandBytes)
		cut += boolInt(entries[i].Truncated)
	}
	return cut
}

// visibleHistory is visibleMatches with the policy of each host, nil if
// every match may be shown.
func (s *Service) visibleHistory(ctx context.Context, c *Call, hosts []*storage.Host, query string) (func(*storage.CommandHistoryEntry) bool, error) {
	policies, err := s.db.InventoryPolicies().All(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policies", Err: err}
	}
	byHost := map[string]func(*storage.CommandHistoryEntry) bool{}
	for _, h := range hosts {
		if visible := visibleMatches(query, c.masking(policies.Effective(h.ProjectID, h.ID)), false); visible != nil {
			byHost[h.ID] = visible
		}
	}
	if len(byHost) == 0 {
		return nil, nil
	}
	return func(e *storage.CommandHistoryEntry) bool {
		visible := byHost[e.HostID]
		return visible == nil || visible(e)
	}, nil
}

// readHistory searches command history and masks it. With each, the entries
// go there page by page.
func (s *Service) readHistory(
	ctx context.Context, c *Call, f storage.CommandHistorySearch, hosts []*storage.Host, each func([]HistoryMatch) error,
) (*HistorySearchResult, *storage.CommandHistoryPage, error) {
	m := historyMask{reds: s.newHostRedactors(c, historyRedactor), hosts: make(map[string]*storage.Host, len(hosts))}
	for _, h := range hosts {
		m.hosts[h.ID] = h
	}
	out := &HistorySearchResult{Entries: []HistoryMatch{}}
	var page *storage.CommandHistoryPage
	var err error
	if each == nil {
		if page, err = s.db.CommandHistory().Search(ctx, f); err == nil {
			out.Entries, err = m.apply(ctx, page.Entries)
		}
	} else {
		page, err = s.db.CommandHistory().SearchEach(ctx, f, func(entries []storage.CommandHistoryEntry) error {
			shown, err := m.apply(ctx, entries)
			if err != nil {
				return err
			}
			return each(shown)
		})
	}
	if err != nil {
		return nil, nil, &Error{Kind: apierror.CodeInternal, Msg: "search command history", Err: err}
	}
	out.Withheld, out.Total, out.Offset, out.Limit = m.withheld, page.Total-m.withheld, page.Offset, page.Limit
	out.Redaction, out.matches, out.masked = m.reds.level, m.shown, m.reds.masked()
	return out, page, nil
}

// historyMask masks each entry under its host's policy.
type historyMask struct {
	reds            *hostRedactors
	hosts           map[string]*storage.Host
	shown, withheld int
}

// apply returns entries as the caller may see them. Those of a host that is
// not in m are withheld.
func (m *historyMask) apply(ctx context.Context, entries []storage.CommandHistoryEntry) ([]HistoryMatch, error) {
	out := make([]HistoryMatch, 0, len(entries))
	for _, e := range entries {
		h := m.hosts[e.HostID]
		if h == nil {
			m.withheld++
			continue
		}
		red, err := m.reds.get(ctx, h)
		if err != nil {
			return nil, err
		}
		e.Command = red.Command(e.Command)
		out = append(out, HistoryMatch{CommandHistoryEntry: e, Hostname: h.Hostname})
	}
	m.shown += len(out)
	return out, nil
}
