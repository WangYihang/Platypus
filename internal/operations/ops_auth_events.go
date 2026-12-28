package operations

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Login timeline: the logins, failed logins, sudo and su of a host or project.
//
// inventory:history shows all but two things. Commands are masked by the
// host's policy, as in the command history. A user name of a failed login that
// is no account of the host may be a password: only a caller who may see
// inventory values (canSeeValues) sees it, or finds an event by it.

const (
	// MaxAuthNameBytes and MaxAuthTextBytes cut names and commands for
	// bounded origins (MCP).
	MaxAuthNameBytes = 64
	MaxAuthTextBytes = 512
	// Days a summary covers.
	defaultAuthSummaryDays = 30
	maxAuthSummaryDays     = 365
	// Rows of a summary's lists.
	authTopRows   = 10
	authLastUsers = 100
)

// AuthEventFilter selects login events. Empty fields match everything.
type AuthEventFilter struct {
	Kind   string `json:"kind,omitempty" jsonschema:"login, login_failed, logout, invalid_user, login_denied, max_attempts, disconnect, session_opened, session_closed, pam_auth_failed, sudo, su, boot or shutdown."`
	Result string `json:"result,omitempty" jsonschema:"success or failure; omit for both and for events that have none."`
	User   string `json:"user,omitempty" jsonschema:"Exact user name. Does not match hidden names."`
	Remote string `json:"remote,omitempty" jsonschema:"Exact address, or host name, the login came from."`
	Source string `json:"source,omitempty" jsonschema:"wtmp, btmp, journal or auth_log. Then lists every record of that log, also those that another log has too."`
	Since  int64  `json:"since,omitempty" jsonschema:"Unix time in seconds, inclusive."`
	Until  int64  `json:"until,omitempty" jsonschema:"Unix time in seconds, inclusive."`
}

// maxAuthUnix keeps a time in microseconds within an int64.
const maxAuthUnix = math.MaxInt64/1_000_000 - 1

// storage checks f and makes a storage filter of it.
func (f *AuthEventFilter) storage(project string, privateNames bool) (storage.AuthEventFilter, error) {
	out := storage.AuthEventFilter{
		ProjectID: project, Kind: f.Kind, User: f.User, PrivateNames: privateNames, Remote: f.Remote, Source: f.Source,
	}
	switch {
	case f.Kind != "" && !slices.Contains(storage.AuthEventKinds, f.Kind):
		return out, Errorf(apierror.CodeInvalidArgument, "unknown kind")
	case f.Source != "" && !slices.Contains(storage.AuthEventSources, f.Source):
		return out, Errorf(apierror.CodeInvalidArgument, "source must be wtmp, btmp, journal or auth_log")
	case f.Since < 0 || f.Until < 0 || f.Since > maxAuthUnix || f.Until > maxAuthUnix:
		return out, Errorf(apierror.CodeInvalidArgument, "since and until must be unix times in seconds")
	case f.Until != 0 && f.Since > f.Until:
		return out, Errorf(apierror.CodeInvalidArgument, "since is after until")
	}
	switch f.Result {
	case "":
	case "success", "failure":
		ok := f.Result == "success"
		out.Success = &ok
	default:
		return out, Errorf(apierror.CodeInvalidArgument, "result must be success or failure")
	}
	out.SinceUs = f.Since * 1_000_000
	if f.Until != 0 {
		out.UntilUs = f.Until*1_000_000 + 999_999
	}
	return out, nil
}

// record puts the filter into the activity row, but for the user name:
// it may be a password someone is looking for.
func (f *AuthEventFilter) record(c *Call) {
	setSearchMeta(c, map[string]string{"kind": f.Kind, "result": f.Result, "remote": f.Remote, "source": f.Source})
	for name, at := range map[string]int64{"since": f.Since, "until": f.Until} {
		if at != 0 {
			c.setMeta(name, at)
		}
	}
	if f.User != "" {
		c.setMeta("user_query", true)
	}
}

// HostAuthEventsRequest pages a host's login events.
type HostAuthEventsRequest struct {
	HostTarget
	AuthEventFilter
	ListPage
}

func (r *HostAuthEventsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// AuthEventSearchRequest searches a project's login events. An export
// takes a limit of up to storage.MaxSearchLimit, which is its default.
type AuthEventSearchRequest struct {
	Project string   `json:"project" jsonschema:"Project id."`
	HostIDs []string `json:"host_ids,omitempty" jsonschema:"Only these host ids."`
	AuthEventFilter
	Fingerprint string `json:"fingerprint,omitempty" jsonschema:"Exact SHA256 fingerprint of the SSH key used to log in, with or without SHA256:."`
	ListPage
	// Each gets the events of an export page by page; the result then has
	// none.
	Each func([]AuthEventView) error `json:"-"`
}

func (r *AuthEventSearchRequest) scope() Scope { return Scope{Project: r.Project} }

// AuthSessionView is how a login ended.
type AuthSessionView struct {
	EndedUs int64 `json:"ended_us"`
	Seconds int64 `json:"seconds"`
	// End is logout, session_closed, or boot or shutdown when the
	// machine went down.
	End string `json:"end"`
}

// AuthEventView is one login event as the caller may see it.
type AuthEventView struct {
	ID       string `json:"id"`
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	TsUs     int64  `json:"ts_us" jsonschema:"Microseconds since 1970, by the host's clock."`
	// TsInferred: the log has no year or zone and they were worked out.
	TsInferred bool   `json:"ts_inferred,omitempty"`
	Kind       string `json:"kind" enums:"login,login_failed,logout,invalid_user,login_denied,max_attempts,disconnect,session_opened,session_closed,pam_auth_failed,sudo,su,boot,shutdown"`
	Success    *bool  `json:"success,omitempty"`
	User       string `json:"user,omitempty" jsonschema:"Who logged in or tried to; for sudo and su, who ran it. Untrusted: anyone who can reach sshd can choose it."`
	// UserHidden: User reads [redacted], because it is no account and
	// may be a password.
	UserHidden     bool   `json:"user_hidden,omitempty"`
	UserKnown      *bool  `json:"user_known,omitempty" jsonschema:"Whether user is an account on the host; absent when not known."`
	TargetUser     string `json:"target_user,omitempty" jsonschema:"For sudo and su: as whom."`
	TargetGroup    string `json:"target_group,omitempty"`
	RemoteIP       string `json:"remote_ip,omitempty"`
	RemoteHost     string `json:"remote_host,omitempty"`
	RemotePort     int64  `json:"remote_port,omitempty"`
	Service        string `json:"service,omitempty"`
	TTY            string `json:"tty,omitempty"`
	PID            int64  `json:"pid,omitempty"`
	Method         string `json:"method,omitempty"`
	KeyType        string `json:"key_type,omitempty"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
	Command        string `json:"command,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
	Reason         string `json:"reason,omitempty"`
	LogHost        string `json:"log_host,omitempty" jsonschema:"The host name in the line of a text log."`
	// Count is how many times it happened, when that is more than once.
	Count int64 `json:"count,omitempty"`
	// SumFromUs is set on a sum: count failed logins with this user from this
	// address in one hour, the first at sum_from_us and the last at ts_us.
	// Those older than a month are kept so.
	SumFromUs int64 `json:"sum_from_us,omitempty" jsonschema:"Set on a sum of failed logins (older than a month: one row per hour, address and user): the time of the first; ts_us is the last."`
	// Sources are the logs that have the event.
	Sources []string `json:"sources"`
	// DuplicateOf is the id of the event that this record is part of;
	// only with a source filter, which lists records as they are.
	DuplicateOf string           `json:"duplicate_of,omitempty"`
	Flags       []string         `json:"flags,omitempty"`
	Session     *AuthSessionView `json:"session,omitempty"`
	// Truncated: names or texts were cut for a bounded (MCP) caller.
	Truncated bool `json:"truncated,omitempty"`
}

// AuthRedaction says what a result hides.
type AuthRedaction struct {
	// Redaction of commands: none, or policy.
	Redaction inventory.Redaction `json:"redaction"`
	// MaskedValues counts masked parts of commands, and hidden names.
	MaskedValues int `json:"masked_values,omitempty"`
	// NamesHidden: names that may be passwords read [redacted].
	NamesHidden      bool `json:"names_hidden"`
	NamesHiddenByMCP bool `json:"names_hidden_by_mcp,omitempty"`
}

// AuthGapView is a time of which a log was not read.
type AuthGapView struct {
	Log      string `json:"log"`
	FromUnix int64  `json:"from_unix"`
	ToUnix   int64  `json:"to_unix"`
	Reason   string `json:"reason"`
	// Open: the next collection goes on there. False: it stays.
	Open bool `json:"open"`
}

// AuthSourceView is one log.
type AuthSourceView struct {
	Source    string `json:"source"`
	Path      string `json:"path"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	// CoversFromUnix is how far back the log went when it was read last.
	CoversFromUnix *int64 `json:"covers_from_unix,omitempty"`
	// CompleteFromUnix is as in AuthCoverageView, for this log. The
	// journal and the text logs count as one.
	CompleteFromUnix *int64 `json:"complete_from_unix,omitempty"`
	ReadAtUnix       int64  `json:"read_at_unix,omitempty"`
}

// AuthCoverageView says since when a host's timeline is complete.
type AuthCoverageView struct {
	// CompleteFromUnix: every event from then to CompleteToUnix that a
	// readable log had is stored. Absent when not known.
	CompleteFromUnix *int64           `json:"complete_from_unix,omitempty" jsonschema:"From this unix time to complete_to_unix the timeline has every event of the logs that can be read; before it, and where it is absent, events may be missing."`
	CompleteToUnix   int64            `json:"complete_to_unix,omitempty"`
	Sources          []AuthSourceView `json:"sources"`
	Gaps             []AuthGapView    `json:"gaps,omitempty"`
}

// HostAuthEvents is one page of a host's login events, newest first.
type HostAuthEvents struct {
	HostID string          `json:"host_id"`
	Events []AuthEventView `json:"events"`
	// Coverage comes with the first page only.
	Coverage *AuthCoverageView `json:"coverage,omitempty"`
	AuthRedaction
	NextCursor string `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

// AuthEventSearchResult is one page of a project's login events, newest
// first.
type AuthEventSearchResult struct {
	Events []AuthEventView `json:"events"`
	AuthRedaction
	NextCursor string `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

// AuthEventsSummaryRequest names the host to summarize.
type AuthEventsSummaryRequest struct {
	HostTarget
	Days int `json:"days,omitempty" jsonschema:"Days to count, today included, in UTC: default 30, at most 365."`
}

func (r *AuthEventsSummaryRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// AuthDay counts a day's events by kind.
type AuthDay struct {
	Day    string           `json:"day"`
	Counts map[string]int64 `json:"counts"`
}

// AuthTally is an address or a name, and how often it failed to log in.
type AuthTally struct {
	Value    string `json:"value"`
	Failures int64  `json:"failures"`
	LastUs   int64  `json:"last_us"`
}

// AuthLogin is who logged in when from where.
type AuthLogin struct {
	User       string `json:"user"`
	TsUs       int64  `json:"ts_us"`
	TTY        string `json:"tty,omitempty"`
	RemoteIP   string `json:"remote_ip,omitempty"`
	RemoteHost string `json:"remote_host,omitempty"`
}

// AuthEventsSummary sums up a host's login events since SinceUnix.
type AuthEventsSummary struct {
	HostID    string `json:"host_id"`
	SinceUnix int64  `json:"since_unix"`
	// Counts are the events by kind, Days the same per day in UTC. A day
	// without events is left out; an event counts as often as its log
	// says it happened, and once if two logs have it.
	Counts map[string]int64 `json:"counts"`
	Days   []AuthDay        `json:"days"`
	// The addresses and names with the most failed logins.
	TopFailedRemotes []AuthTally `json:"top_failed_remotes"`
	TopFailedUsers   []AuthTally `json:"top_failed_users"`
	// HiddenNameFailures are failed logins with a hidden name.
	HiddenNameFailures int64 `json:"hidden_name_failures,omitempty"`
	// Sessions are who was logged in at SessionsAtUnix; null when that
	// could not be read.
	Sessions          []AuthLogin `json:"sessions" jsonschema:"Who was logged in when the host was last collected (sessions_at_unix); null when not known." extensions:"x-nullable"`
	SessionsAtUnix    int64       `json:"sessions_at_unix,omitempty"`
	SessionsTruncated bool        `json:"sessions_truncated,omitempty"`
	// LastLogins has each user's newest login in the whole timeline.
	LastLogins          []AuthLogin      `json:"last_logins"`
	LastLoginsTruncated bool             `json:"last_logins_truncated,omitempty"`
	Coverage            AuthCoverageView `json:"coverage"`
	NamesHidden         bool             `json:"names_hidden"`
	NamesHiddenByMCP    bool             `json:"names_hidden_by_mcp,omitempty"`
	// Truncated: names were cut for a bounded (MCP) caller.
	Truncated bool `json:"truncated,omitempty"`
}

// AuthEventsRefreshed sums up a collection.
type AuthEventsRefreshed struct {
	HostID    string           `json:"host_id"`
	NewEvents int              `json:"new_events"`
	Coverage  AuthCoverageView `json:"coverage"`
	// Warnings: what the collection could not read or left out, as in
	// the collection status.
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Service) registerAuthEvents() {
	s.ListAuthEvents = define(s, Spec{
		Name:   "list_auth_events",
		Action: authz.InventoryHistory,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.auth.view", Target: TargetHost},
	}, s.listAuthEvents)
	s.GetAuthEventsSummary = define(s, Spec{
		Name:   "get_auth_events_summary",
		Action: authz.InventoryHistory,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.auth.summary", Target: TargetHost},
	}, s.getAuthEventsSummary)
	s.SearchAuthEvents = define(s, Spec{
		Name:   "search_auth_events",
		Action: authz.InventoryHistory,
		Reach:  ReachFiltered,
		Audit:  &AuditSpec{Category: storage.CategoryProject, Action: "inventory.auth.search"},
	}, s.searchAuthEvents(false))
	s.ExportAuthEvents = define(s, Spec{
		Name:        "export_auth_events",
		Action:      authz.InventoryHistory,
		Reach:       ReachFiltered,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryProject, Action: "inventory.auth.export"},
	}, s.searchAuthEvents(true))
	s.RefreshAuthEvents = define(s, Spec{
		Name:        "refresh_auth_events",
		Action:      authz.InventoryRefresh,
		Reach:       ReachHost,
		SideEffect:  Additive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.auth.refresh", Target: TargetHost},
	}, s.refreshAuthEvents)
}

// authEventPage reads size events as the caller may see them, each under
// its host's policy. hostnames is by host id. With each it reads them page
// by page, gives them to each and returns none.
func (s *Service) authEventPage(
	ctx context.Context, c *Call, f *AuthEventFilter, narrow func(*storage.AuthEventFilter), cursor string, size int, hostnames map[string]string,
	each func([]AuthEventView) error,
) ([]AuthEventView, string, AuthRedaction, error) {
	red := AuthRedaction{}
	f.record(c)
	canSee, err := s.canSeeValues(ctx, c)
	if err != nil {
		return nil, "", red, err
	}
	sf, err := f.storage(c.Resource.ProjectID, canSee)
	if err != nil {
		return nil, "", red, err
	}
	narrow(&sf)
	reds := s.newHostRedactors(c, historyRedactor)
	hidden, cut, returned := 0, 0, 0
	read := func(n int) ([]AuthEventView, error) {
		events, next, err := s.db.AuthEvents().List(ctx, c.visible(), sf, cursor, n)
		if err != nil {
			return nil, listError("list login events", err)
		}
		out := make([]AuthEventView, len(events))
		for i, e := range events {
			r, err := reds.get(ctx, &storage.Host{ID: e.HostID, ProjectID: e.ProjectID})
			if err != nil {
				return nil, err
			}
			out[i] = authEventFor(c, r, e, canSee)
			out[i].Hostname = hostnames[e.HostID]
			hidden += boolInt(out[i].UserHidden)
			cut += boolInt(out[i].Truncated)
		}
		cursor, returned = next, returned+len(out)
		return out, nil
	}
	out := []AuthEventView{}
	if each == nil {
		out, err = read(size)
	} else {
		err = readPages(size, read, each, func() bool { return cursor != "" })
	}
	if err != nil {
		return nil, "", red, err
	}
	red = AuthRedaction{
		Redaction: reds.level, MaskedValues: reds.masked() + hidden,
		NamesHidden: !canSee, NamesHiddenByMCP: c.Caller.MaskInventoryValues,
	}
	setViewMeta(c, red.Redaction, red.MaskedValues, returned, cut)
	return out, cursor, red, nil
}

// readPages gives size rows to each in pages, as long as there are more.
func readPages[T any](size int, read func(n int) ([]T, error), each func([]T) error, more func() bool) error {
	for {
		rows, err := read(min(size, storage.MaxPageLimit))
		if err == nil {
			err = each(rows)
		}
		if size -= len(rows); err != nil || size <= 0 || !more() {
			return err
		}
	}
}

// authEventFor is e as the call may see it, its command masked by r.
func authEventFor(c *Call, r *inventory.Redactor, e *storage.AuthEvent, privateNames bool) AuthEventView {
	e.Command = r.Command(e.Command)
	v := authEventView(e, privateNames)
	if c.Caller.Origin.bounded() {
		v.bound()
	}
	return v
}

func authEventView(e *storage.AuthEvent, privateNames bool) AuthEventView {
	v := AuthEventView{
		ID: e.ID, HostID: e.HostID, TsUs: e.TsUs, TsInferred: e.TsInferred, Kind: e.Kind, Success: e.Success,
		User: e.User, UserKnown: e.UserKnown, TargetUser: e.TargetUser, TargetGroup: e.TargetGroup,
		RemoteIP: e.RemoteIP, RemoteHost: e.RemoteHost, RemotePort: e.RemotePort,
		Service: e.Service, TTY: e.TTY, PID: e.PID, Method: e.Method, KeyType: e.KeyType, KeyFingerprint: e.KeyFingerprint,
		Command: e.Command, Cwd: e.Cwd, Reason: e.Reason, LogHost: e.LogHost,
		Sources: e.Sources, DuplicateOf: e.DupOf, Flags: e.Flags, SumFromUs: e.SumFromUs,
	}
	if e.NamePrivate && !privateNames {
		v.User, v.UserHidden = inventory.Mask, true
	}
	if e.Count > 1 {
		v.Count = e.Count
	}
	if e.Session != nil {
		v.Session = &AuthSessionView{EndedUs: e.Session.EndUs, Seconds: (e.Session.EndUs - e.TsUs) / 1_000_000, End: e.Session.End}
	}
	return v
}

// clipAll cuts texts at n bytes and says whether it did.
func clipAll(n int, texts ...*string) bool {
	did := false
	for _, t := range texts {
		short, cut := clipText(*t, n)
		*t = short
		did = did || cut
	}
	return did
}

func (v *AuthEventView) bound() {
	names := clipAll(MaxAuthNameBytes, &v.User, &v.TargetUser, &v.TargetGroup, &v.RemoteHost, &v.LogHost, &v.TTY)
	v.Truncated = clipAll(MaxAuthTextBytes, &v.Command, &v.Cwd, &v.Reason) || names
}

func (s *Service) listAuthEvents(ctx context.Context, c *Call, req *HostAuthEventsRequest) (*HostAuthEvents, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	out := &HostAuthEvents{HostID: c.Host.ID}
	out.Events, out.NextCursor, out.AuthRedaction, err = s.authEventPage(ctx, c, &req.AuthEventFilter,
		func(f *storage.AuthEventFilter) { f.HostID = c.Host.ID },
		req.Cursor, page.Size(), map[string]string{c.Host.ID: c.Host.Hostname}, nil)
	if err != nil {
		return nil, err
	}
	if req.Cursor == "" {
		states, err := s.authStates(ctx, c.Host.ID)
		if err != nil {
			return nil, err
		}
		cov := authCoverage(states)
		out.Coverage = &cov
	}
	return out, nil
}

func (s *Service) searchAuthEvents(export bool) func(context.Context, *Call, *AuthEventSearchRequest) (*AuthEventSearchResult, error) {
	return func(ctx context.Context, c *Call, req *AuthEventSearchRequest) (*AuthEventSearchResult, error) {
		page, err := req.page()
		if err != nil {
			return nil, err
		}
		size := page.Size()
		if export {
			if err := validLimit(page.Limit); err != nil {
				return nil, err
			}
			size = searchLimit(page.Limit, true, false)
		}
		hosts, err := s.projectHosts(ctx, c, req.Project, req.HostIDs)
		if err != nil {
			return nil, err
		}
		names := make(map[string]string, len(hosts))
		for _, h := range hosts {
			names[h.ID] = h.Hostname
		}
		fingerprint := sshFingerprint(req.Fingerprint)
		setSearchMeta(c, map[string]string{"fingerprint": fingerprint})
		out := &AuthEventSearchResult{}
		out.Events, out.NextCursor, out.AuthRedaction, err = s.authEventPage(ctx, c, &req.AuthEventFilter,
			func(f *storage.AuthEventFilter) { f.HostIDs, f.Fingerprint = req.HostIDs, fingerprint },
			req.Cursor, size, names, req.Each)
		if err != nil {
			return nil, err
		}
		return out, nil
	}
}

func (s *Service) authStates(ctx context.Context, hostID string) (map[string]*storage.AuthSourceState, error) {
	states, err := s.db.AuthEvents().Sources(ctx, hostID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load login sources", Err: err}
	}
	return states, nil
}

func authCoverage(states map[string]*storage.AuthSourceState) AuthCoverageView {
	all, logs := inventory.AuthEventsCoverage(states)
	out := AuthCoverageView{CompleteFromUnix: all.FromUnix, CompleteToUnix: all.ToUnix, Sources: []AuthSourceView{}}
	for name, st := range states {
		for _, src := range st.Statuses {
			out.Sources = append(out.Sources, AuthSourceView{
				Source: src.Source, Path: src.Path, Available: src.Available, Reason: src.Reason,
				CoversFromUnix: src.CoversFromTs, CompleteFromUnix: logs[name].FromUnix, ReadAtUnix: st.ReadAtUnix,
			})
		}
		for _, g := range st.Gaps {
			out.Gaps = append(out.Gaps, AuthGapView{Log: name, FromUnix: g.FromUnix, ToUnix: g.ToUnix, Reason: g.Reason, Open: g.Cursor != ""})
		}
	}
	slices.SortFunc(out.Sources, func(a, b AuthSourceView) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Path, b.Path))
	})
	slices.SortFunc(out.Gaps, func(a, b AuthGapView) int { return cmp.Compare(b.ToUnix, a.ToUnix) })
	return out
}

func (s *Service) getAuthEventsSummary(ctx context.Context, c *Call, req *AuthEventsSummaryRequest) (*AuthEventsSummary, error) {
	if req.Days < 0 || req.Days > maxAuthSummaryDays {
		return nil, Errorf(apierror.CodeInvalidArgument, "days must be between 1 and %d", maxAuthSummaryDays)
	}
	days := cmp.Or(req.Days, defaultAuthSummaryDays)
	c.setMeta("days", days)
	canSee, err := s.canSeeValues(ctx, c)
	if err != nil {
		return nil, err
	}
	since := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-days)
	out := &AuthEventsSummary{
		HostID: c.Host.ID, SinceUnix: since.Unix(), Counts: map[string]int64{}, Days: []AuthDay{},
		NamesHidden: !canSee, NamesHiddenByMCP: c.Caller.MaskInventoryValues,
	}
	states, err := s.authStates(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out.Coverage = authCoverage(states)
	out.setSessions(states[storage.AuthSourceUtmp])
	if err := s.fillAuthSummary(ctx, out, c.Host.ID, since.UnixMicro(), canSee); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "summarize login events", Err: err}
	}
	if c.Caller.Origin.bounded() {
		out.bound()
	}
	return out, nil
}

func (out *AuthEventsSummary) setSessions(utmp *storage.AuthSourceState) {
	if utmp == nil || utmp.ReadAtUnix == 0 {
		return
	}
	out.SessionsAtUnix, out.SessionsTruncated = utmp.ReadAtUnix, utmp.SessionsTruncated
	out.Sessions = make([]AuthLogin, len(utmp.Sessions))
	for i, e := range utmp.Sessions {
		out.Sessions[i] = AuthLogin{User: e.User, TsUs: e.TsUs, TTY: e.TTY, RemoteIP: e.RemoteIP, RemoteHost: e.RemoteHost}
	}
}

func (s *Service) fillAuthSummary(ctx context.Context, out *AuthEventsSummary, hostID string, sinceUs int64, privateNames bool) error {
	repo := s.db.AuthEvents()
	counts, err := repo.CountsByDay(ctx, hostID, sinceUs)
	if err != nil {
		return err
	}
	for _, n := range counts {
		day := time.Unix(n.Day*24*3600, 0).UTC().Format(time.DateOnly)
		if len(out.Days) == 0 || out.Days[len(out.Days)-1].Day != day {
			out.Days = append(out.Days, AuthDay{Day: day, Counts: map[string]int64{}})
		}
		out.Days[len(out.Days)-1].Counts[n.Kind] = n.Count
		out.Counts[n.Kind] += n.Count
	}
	remotes, err := repo.TopFailedRemotes(ctx, hostID, sinceUs, authTopRows)
	if err != nil {
		return err
	}
	users, hidden, err := repo.TopFailedUsers(ctx, hostID, sinceUs, authTopRows, privateNames)
	if err != nil {
		return err
	}
	out.TopFailedRemotes, out.TopFailedUsers, out.HiddenNameFailures = authTallies(remotes), authTallies(users), hidden
	last, err := repo.LastLogins(ctx, hostID, authLastUsers+1)
	if err != nil {
		return err
	}
	if len(last) > authLastUsers {
		last, out.LastLoginsTruncated = last[:authLastUsers], true
	}
	out.LastLogins = make([]AuthLogin, len(last))
	for i, l := range last {
		out.LastLogins[i] = AuthLogin{User: l.User, TsUs: l.TsUs, RemoteIP: l.RemoteIP, RemoteHost: l.RemoteHost}
	}
	return nil
}

func authTallies(in []storage.AuthTally) []AuthTally {
	out := make([]AuthTally, len(in))
	for i, t := range in {
		out[i] = AuthTally{Value: t.Value, Failures: t.Count, LastUs: t.LastUs}
	}
	return out
}

func (out *AuthEventsSummary) bound() {
	if n := authLastUsers; len(out.Sessions) > n {
		out.Sessions, out.SessionsTruncated = out.Sessions[:n], true
	}
	for _, list := range [][]AuthLogin{out.Sessions, out.LastLogins} {
		for i := range list {
			out.Truncated = clipAll(MaxAuthNameBytes, &list[i].User, &list[i].TTY, &list[i].RemoteHost) || out.Truncated
		}
	}
	for _, list := range [][]AuthTally{out.TopFailedRemotes, out.TopFailedUsers} {
		for i := range list {
			out.Truncated = clipAll(MaxAuthNameBytes, &list[i].Value) || out.Truncated
		}
	}
}

func (s *Service) refreshAuthEvents(ctx context.Context, c *Call, _ *RefreshRequest) (*AuthEventsRefreshed, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	var res inventory.AuthCollection
	err := s.collect(ctx, c, storage.InventoryKindAuthEvents, func(ctx context.Context) error {
		got, err := inventory.RefreshAuthEvents(ctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
		res = got
		return err
	})
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindAuthEvents, err)
	}
	c.setMeta("new_events", res.NewEvents)
	states, err := s.authStates(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	return &AuthEventsRefreshed{HostID: c.Host.ID, NewEvents: res.NewEvents, Coverage: authCoverage(states), Warnings: res.Warnings}, nil
}

// addKeyUse sets when the authorized keys among keys were last used, for
// a caller who may read the login events.
func (s *Service) addKeyUse(ctx context.Context, c *Call, keys []SSHKeyView) error {
	may, err := s.authz.Uses(ctx, &c.Caller.Principal, authz.InventoryHistory, c.Resource)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	if !may {
		return nil
	}
	var pairs [][2]string
	for _, k := range keys {
		if k.Kind == storage.SSHKeyAuthorized && k.Fingerprint != "" {
			pairs = append(pairs, [2]string{k.HostID, k.Fingerprint})
		}
	}
	uses, err := s.db.AuthEvents().LastKeyUse(ctx, c.visible(), c.Resource.ProjectID, pairs)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "look up key use", Err: err}
	}
	for i := range keys {
		if u, ok := uses[[2]string{keys[i].HostID, keys[i].Fingerprint}]; ok && keys[i].Kind == storage.SSHKeyAuthorized {
			keys[i].LastLogin = &SSHKeyLastLogin{HostUs: u.Host, ProjectUs: u.Project}
		}
	}
	return nil
}
