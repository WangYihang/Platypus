package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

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
	Project string   `json:"project"`
	HostIDs []string `json:"host_ids,omitempty"`
	// Name and Value match a substring, case-insensitively; with Exact
	// they must equal it (Name still case-insensitively).
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
	Exact bool   `json:"exact,omitempty"`
	// Source limits matches to "process" environments or env "file"s.
	Source string `json:"source,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func (r *EnvSearchRequest) scope() Scope { return Scope{Project: r.Project} }

// EnvMatch is one variable found on a host.
type EnvMatch struct {
	HostID          string `json:"host_id"`
	Hostname        string `json:"hostname"`
	Source          string `json:"source"`
	PID             int    `json:"pid,omitempty"`
	Process         string `json:"process,omitempty"`
	Path            string `json:"path,omitempty"`
	User            string `json:"user,omitempty"`
	Name            string `json:"name"`
	Value           string `json:"value"`
	CollectedAtUnix int64  `json:"collected_at_unix"`
}

// EnvSearchResult lists matches by host name, then source. Truncated
// says the limit cut the scan short.
type EnvSearchResult struct {
	Matches      []EnvMatch `json:"matches"`
	HostsScanned int        `json:"hosts_scanned"`
	Truncated    bool       `json:"truncated"`
	Limit        int        `json:"limit"`
	// Redaction is the strongest redaction applied to any host scanned.
	Redaction inventory.Redaction `json:"redaction"`
}

// HistorySearchRequest filters command history across a project.
type HistorySearchRequest struct {
	Project   string   `json:"project"`
	HostIDs   []string `json:"host_ids,omitempty"`
	User      string   `json:"user,omitempty"`
	Shell     string   `json:"shell,omitempty"`
	Query     string   `json:"query,omitempty"`
	SinceUnix int64    `json:"since_unix,omitempty"`
	UntilUnix int64    `json:"until_unix,omitempty"`
	Offset    int      `json:"offset,omitempty"`
	Limit     int      `json:"limit,omitempty"`
}

func (r *HistorySearchRequest) scope() Scope { return Scope{Project: r.Project} }

// HistoryMatch is a command history entry with its host's name.
type HistoryMatch struct {
	storage.CommandHistoryEntry
	Hostname string `json:"hostname"`
}

// HistorySearchResult is one page of matching entries, newest first.
// Withheld counts entries of this page left out: the query matched
// them only inside a part the host's policy masks, or their host is
// archived. Total excludes them.
type HistorySearchResult struct {
	Entries   []HistoryMatch      `json:"entries"`
	Total     int                 `json:"total"`
	Offset    int                 `json:"offset"`
	Limit     int                 `json:"limit"`
	Withheld  int                 `json:"withheld,omitempty"`
	Redaction inventory.Redaction `json:"redaction"`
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
// the maximum for an export.
func searchLimit(limit int, export bool) int {
	switch {
	case limit > 0:
		return min(limit, storage.MaxSearchLimit)
	case export:
		return storage.MaxSearchLimit
	}
	return DefaultSearchLimit
}

func validLimit(limit int) error {
	if limit < 0 || limit > storage.MaxSearchLimit {
		return Errorf(KindInvalidArgument, "limit must be between 0 and %d", storage.MaxSearchLimit)
	}
	return nil
}

// projectHosts returns the project's live hosts, narrowed to ids when
// given.
func (s *Service) projectHosts(ctx context.Context, project string, ids []string) ([]*storage.Host, error) {
	hosts, err := s.db.Hosts().ListByProject(ctx, project)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list hosts", Err: err}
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
	// build makes a host's redactor from its effective policy.
	build  func(*storage.InventoryPolicy) *inventory.Redactor
	byHost map[string]*inventory.Redactor
	level  inventory.Redaction
}

func (s *Service) newHostRedactors(build func(*storage.InventoryPolicy) *inventory.Redactor) *hostRedactors {
	return &hostRedactors{s: s, build: build, byHost: map[string]*inventory.Redactor{}, level: inventory.RedactNone}
}

func (h *hostRedactors) get(ctx context.Context, host *storage.Host) (*inventory.Redactor, error) {
	if r := h.byHost[host.ID]; r != nil {
		return r, nil
	}
	pol, err := h.s.db.InventoryPolicies().Effective(ctx, host.ProjectID, host.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load inventory policy", Err: err}
	}
	r := h.build(pol)
	h.byHost[host.ID] = r
	if redactionRank[r.Level()] > redactionRank[h.level] {
		h.level = r.Level()
	}
	return r, nil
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

func validEnvSearch(req *EnvSearchRequest) error {
	switch req.Source {
	case "", "process", "file":
	default:
		return Errorf(KindInvalidArgument, "source must be process or file")
	}
	return validLimit(req.Limit)
}

func (s *Service) searchEnvironment(export bool) func(context.Context, *Call, *EnvSearchRequest) (*EnvSearchResult, error) {
	return func(ctx context.Context, c *Call, req *EnvSearchRequest) (*EnvSearchResult, error) {
		if err := validEnvSearch(req); err != nil {
			return nil, err
		}
		// The value searched for is not logged: it may be a secret.
		setSearchMeta(c, map[string]string{"name": req.Name, "source": req.Source})
		if req.Value != "" {
			c.setMeta("value_query", true)
		}
		hosts, err := s.projectHosts(ctx, req.Project, req.HostIDs)
		if err != nil {
			return nil, err
		}
		canSee, err := s.authz.Can(ctx, &c.Caller.Principal, authz.InventorySecrets, c.Resource)
		if err != nil {
			return nil, &Error{Kind: KindInternal, Msg: "authorization lookup", Err: err}
		}
		reds := s.newHostRedactors(func(p *storage.InventoryPolicy) *inventory.Redactor { return inventory.NewRedactor(p, canSee) })
		out := &EnvSearchResult{Matches: []EnvMatch{}, Limit: searchLimit(req.Limit, export)}
		if err := s.scanEnv(ctx, hosts, reds, req, out); err != nil {
			return nil, err
		}
		c.setMeta("redaction", string(out.Redaction))
		c.setMeta("matches", len(out.Matches))
		return out, nil
	}
}

// scanEnv scans hosts in order until the limit is reached.
func (s *Service) scanEnv(ctx context.Context, hosts []*storage.Host, reds *hostRedactors, req *EnvSearchRequest, out *EnvSearchResult) error {
	m := newEnvMatcher(req)
	for _, h := range hosts {
		if out.Truncated {
			break
		}
		if err := s.scanHostEnv(ctx, h, reds, m, req.Source, out); err != nil {
			return err
		}
	}
	out.Redaction = reds.level
	return nil
}

// scanHostEnv appends a host's matching variables to out.
func (s *Service) scanHostEnv(
	ctx context.Context, h *storage.Host, reds *hostRedactors, m envMatcher, source string, out *EnvSearchResult,
) error {
	snap, err := s.db.EnvSnapshots().Get(ctx, h.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return &Error{Kind: KindInternal, Msg: "load environment snapshot", Err: err}
	}
	var decoded inventory.Snapshot
	if json.Unmarshal(snap.Payload, &decoded) != nil {
		return nil
	}
	red, err := reds.get(ctx, h)
	if err != nil {
		return err
	}
	out.HostsScanned++
	view := red.Snapshot(&decoded)
	base := EnvMatch{HostID: h.ID, Hostname: h.Hostname, CollectedAtUnix: snap.CollectedAtUnix}
	if source != "file" && !appendProcessVars(out, base, view.Processes, m) {
		return nil
	}
	if source != "process" {
		for _, f := range view.Files {
			row := base
			row.Source, row.Path, row.User = "file", f.Path, f.User
			if !appendVars(out, row, f.Variables, m) {
				return nil
			}
		}
	}
	return nil
}

func appendProcessVars(out *EnvSearchResult, base EnvMatch, procs []inventory.EnvProcess, m envMatcher) bool {
	for _, p := range procs {
		row := base
		row.Source, row.PID, row.Process, row.User = "process", p.PID, p.Name, p.User
		if !appendVars(out, row, p.Environment, m) {
			return false
		}
	}
	return true
}

// appendVars adds the variables matching m, in name order; false once
// the limit is reached.
func appendVars(out *EnvSearchResult, row EnvMatch, vars map[string]string, m envMatcher) bool {
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		if !m.match(k, vars[k]) {
			continue
		}
		if len(out.Matches) >= out.Limit {
			out.Truncated = true
			return false
		}
		row.Name, row.Value = k, vars[k]
		out.Matches = append(out.Matches, row)
	}
	return true
}

// --- command history ---

func validHistorySearch(req *HistorySearchRequest) error {
	switch {
	case req.Offset < 0:
		return Errorf(KindInvalidArgument, "offset must not be negative")
	case req.SinceUnix > 0 && req.UntilUnix > 0 && req.SinceUnix > req.UntilUnix:
		return Errorf(KindInvalidArgument, "since is after until")
	}
	return validLimit(req.Limit)
}

func (s *Service) searchCommandHistory(export bool) func(context.Context, *Call, *HistorySearchRequest) (*HistorySearchResult, error) {
	return func(ctx context.Context, c *Call, req *HistorySearchRequest) (*HistorySearchResult, error) {
		if err := validHistorySearch(req); err != nil {
			return nil, err
		}
		setSearchMeta(c, map[string]string{"user": req.User, "shell": req.Shell, "query": req.Query})
		hosts, err := s.projectHosts(ctx, req.Project, nil)
		if err != nil {
			return nil, err
		}
		page, err := s.db.CommandHistory().Search(ctx, storage.CommandHistorySearch{
			ProjectID: req.Project, HostIDs: req.HostIDs, User: req.User, Shell: req.Shell, Query: req.Query,
			SinceUnix: req.SinceUnix, UntilUnix: req.UntilUnix, Offset: req.Offset, Limit: searchLimit(req.Limit, export),
		})
		if err != nil {
			return nil, &Error{Kind: KindInternal, Msg: "search command history", Err: err}
		}
		out, err := s.redactHistory(ctx, page, hosts, strings.ToLower(strings.TrimSpace(req.Query)))
		if err != nil {
			return nil, err
		}
		c.setMeta("matches", len(out.Entries))
		return out, nil
	}
}

// redactHistory masks each entry under its host's policy. An entry the
// query matched only inside a masked part is withheld: showing it
// would confirm the secret.
func (s *Service) redactHistory(
	ctx context.Context, page *storage.CommandHistoryPage, hosts []*storage.Host, query string,
) (*HistorySearchResult, error) {
	byID := make(map[string]*storage.Host, len(hosts))
	for _, h := range hosts {
		byID[h.ID] = h
	}
	reds := s.newHostRedactors(historyRedactor)
	out := &HistorySearchResult{Entries: []HistoryMatch{}, Offset: page.Offset, Limit: page.Limit}
	for _, e := range page.Entries {
		h := byID[e.HostID]
		if h == nil {
			out.Withheld++
			continue
		}
		red, err := reds.get(ctx, h)
		if err != nil {
			return nil, err
		}
		e.Command = red.Command(e.Command)
		if query != "" && !strings.Contains(strings.ToLower(e.Command), query) {
			out.Withheld++
			continue
		}
		out.Entries = append(out.Entries, HistoryMatch{CommandHistoryEntry: e, Hostname: h.Hostname})
	}
	out.Total = page.Total - out.Withheld
	out.Redaction = reds.level
	return out, nil
}
