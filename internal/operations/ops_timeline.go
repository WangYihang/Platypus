package operations

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The timeline of a host: what happened on it and to it, by time, from
// the sources that have pages of their own. Each is checked with its own
// permission, and its rows are made and masked as on its page. See
// docs/design/host-timeline.md.

const (
	// timelineAhead is how far ahead a host's clock may be before its events
	// are left out.
	timelineAhead = 5 * time.Minute
	// timelineSearchDays is how far back a search looks without a range:
	// no index serves it.
	timelineSearchDays = 30
)

// timelineSources are the sources and what each needs, in the order the
// answer lists them. Failed logins are only read when asked for: a host on the
// internet has thousands a day.
var timelineSources = []struct {
	name  string
	needs authz.Action
	asked bool
}{
	{name: storage.TimelineChanges, needs: authz.InventoryRead},
	{name: storage.TimelineLogins, needs: authz.InventoryHistory},
	{name: storage.TimelineFailedLogins, needs: authz.InventoryHistory, asked: true},
	{name: storage.TimelineCommands, needs: authz.InventoryHistory},
	{name: storage.TimelineConnections, needs: authz.HostsRead},
	{name: storage.TimelineAlerts, needs: authz.HostsRead},
	{name: storage.TimelinePlatypus, needs: authz.ActivityRead},
}

// HostTimelineRequest pages a host's timeline.
type HostTimelineRequest struct {
	HostTarget
	Sources    []string `json:"sources,omitempty" jsonschema:"Only these: changes, logins, failed_logins, commands, connections, alerts, platypus (what people did through Platypus). Default: all you may read but failed_logins."`
	Severities []string `json:"severities,omitempty" jsonschema:"critical, high, medium, low or info. Leaves only changes and alerts."`
	Kinds      []string `json:"change_kinds,omitempty" jsonschema:"Only changes of these inventory kinds: autostart, containers, credential_files, developer_tools, environment, git_repositories, hardware, network_security, package_audit, ssh_audit."`
	Changes    []string `json:"changes,omitempty" jsonschema:"Only changes of these: added, removed, changed, many (more than are listed)."`
	User       string   `json:"user,omitempty" jsonschema:"Exact name: the account of a login or command, the owner of a changed item, or a Platypus user. Leaves out connections and alerts."`
	Query      string   `json:"query,omitempty" jsonschema:"Case-insensitive substring. Looks at the 30 days before until unless since_unix is given."`
	SinceUnix  int64    `json:"since_unix,omitempty" jsonschema:"At this time or later, Unix seconds."`
	UntilUnix  int64    `json:"until_unix,omitempty" jsonschema:"Before this time, Unix seconds. Default: 5 minutes from now, so that events of a clock that is ahead do not come first."`
	ListPage
}

func (r *HostTimelineRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// TimelineRow is one event. One of Change to Activity is set, by Source, as
// the source's own list has it.
type TimelineRow struct {
	AtUs   int64  `json:"at_us" jsonschema:"Microseconds since 1970."`
	Source string `json:"source" enums:"changes,logins,failed_logins,commands,connections,alerts,platypus"`
	// Time says what AtUs is: when it happened, or when a collection first
	// saw it. It then happened before that, and after AfterUs if that is known.
	Time    string `json:"time" enums:"occurred,seen" jsonschema:"occurred: when it happened. seen: when a collection first saw it; it happened before that, and after after_us when given."`
	AfterUs int64  `json:"after_us,omitempty"`
	// Clock is whose time that is. The clock of a host can be wrong.
	Clock string `json:"clock" enums:"host,server"`

	Change     *InventoryChangeView `json:"change,omitempty"`
	Login      *AuthEventView       `json:"login,omitempty"`
	Command    *HistoryEntry        `json:"command,omitempty"`
	Connection *TimelineConnection  `json:"connection,omitempty"`
	Alert      *AlertView           `json:"alert,omitempty"`
	Activity   *ActivityView        `json:"activity,omitempty"`
}

// TimelineConnection is that the agent connected (Online), or was
// disconnected again.
type TimelineConnection struct {
	Online  bool        `json:"online"`
	Session SessionView `json:"session"`
}

// TimelineSource says what the timeline has of a source.
type TimelineSource struct {
	Source string `json:"source" enums:"changes,logins,failed_logins,commands,connections,alerts,platypus"`
	// Allowed: the caller may read it. Shown: it was asked for, too.
	Allowed bool `json:"allowed"`
	Shown   bool `json:"shown"`
	// Needs is the permission it takes. AlsoNeeds are those of alerts that
	// the caller lacks; alerts of these kinds are not shown.
	Needs string `json:"needs"`
	// Permissions for alerts the caller does not see.
	AlsoNeeds []string `json:"also_needs,omitempty"`
	// SinceUs is how far back it goes, absent when it has nothing.
	SinceUs int64 `json:"since_us,omitempty" jsonschema:"How far back it goes; before that nothing is known. Only on the first page."`
	// NotCollected are the inventory kinds of changes that nothing was
	// collected of, so that their changes are not known.
	NotCollected []string `json:"not_collected,omitempty" enums:"autostart,containers,credential_files,developer_tools,environment,git_repositories,hardware,network_security,package_audit,ssh_audit" jsonschema:"Of changes: the inventory kinds that were not collected yet. Only on the first page."`
	// Limited are those of which the host has more than is compared.
	Limited []string `json:"limited,omitempty" enums:"autostart,containers,credential_files,developer_tools,environment,git_repositories,hardware,network_security,package_audit,ssh_audit" jsonschema:"Of changes: the inventory kinds of which the host has more than the 50,000 items that are compared; changes of the rest are not recorded. Only on the first page."`
}

// HostTimeline is one page of a host's timeline, newest first.
type HostTimeline struct {
	HostID  string           `json:"host_id"`
	Events  []TimelineRow    `json:"events"`
	Sources []TimelineSource `json:"sources"`
	// SinceUnix is the start of the range that was read, if it has one.
	SinceUnix int64 `json:"since_unix,omitempty"`
	// Ahead counts events later than the timeline shows, as a host writes
	// them whose clock is ahead. AheadFromUnix is where they begin.
	Ahead         int   `json:"ahead,omitempty" jsonschema:"Events that the host dates more than 5 minutes into the future, at most 1000 per source. They are not listed; to see them pass a later until_unix. Only on the first page."`
	AheadFromUnix int64 `json:"ahead_from_unix,omitempty"`
	// UndatedUntilUnix: commands that have no time and were first seen then or
	// before are left out. They came with the first collection.
	UndatedUntilUnix int64  `json:"undated_until_unix,omitempty" jsonschema:"Commands without a time that were first seen at this time or before are left out: nobody knows when they were run. The command history has them."`
	NextCursor       string `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	ValueRedaction
	NamesHidden bool          `json:"names_hidden,omitempty" jsonschema:"Names that may be passwords read [redacted]."`
	Cut         *InventoryCut `json:"cut,omitempty"`
}

func (s *Service) registerTimeline() {
	s.ListHostTimeline = define(s, Spec{
		Name: "list_host_timeline", Action: authz.HostsRead, Reach: ReachHost,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "timeline.view", Target: TargetHost},
	}, s.listHostTimeline)
}

func (s *Service) listHostTimeline(ctx context.Context, c *Call, req *HostTimelineRequest) (*HostTimeline, error) {
	f, err := s.timelineFilter(ctx, c, req)
	if err != nil {
		return nil, err
	}
	out := &HostTimeline{HostID: c.Host.ID, SinceUnix: f.SinceUs / 1_000_000}
	if out.Sources, err = s.timelineAccess(ctx, c, req, f); err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{
		"sources": strings.Join(f.Sources, ","), "severities": strings.Join(req.Severities, ","),
		"kinds": strings.Join(req.Kinds, ","), "changes": strings.Join(req.Changes, ","),
	})
	if req.User != "" || req.Query != "" {
		c.setMeta("searched", true) // for what may be a password: see AuthEventFilter.record
	}
	events, next, err := s.db.Timeline().List(ctx, *f)
	if err != nil {
		return nil, listError("list the timeline", err)
	}
	out.NextCursor = next
	if err := s.timelineRows(ctx, c, f, out, events); err != nil {
		return nil, err
	}
	if req.Cursor == "" {
		if err := s.timelineReach(ctx, req, f, out); err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "how far the timeline goes", Err: err}
		}
	}
	return out, nil
}

// timelineFilter checks req. The sources are still missing.
func (s *Service) timelineFilter(ctx context.Context, c *Call, req *HostTimelineRequest) (*storage.TimelineFilter, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(timelineSources))
	for i, src := range timelineSources {
		names[i] = src.name
	}
	if err := allIn("source", req.Sources, names); err != nil {
		return nil, err
	}
	if err := checkChangeFilter(req.Kinds, req.Changes, req.Severities); err != nil {
		return nil, err
	}
	since, until, err := s.timelineRange(req)
	if err != nil {
		return nil, err
	}
	canSee, err := s.canSeeValues(ctx, c)
	if err != nil {
		return nil, err
	}
	fullCommands, err := s.seesCommands(ctx, c)
	if err != nil {
		return nil, err
	}
	pol, err := s.redactionPolicy(ctx, c, c.Host)
	if err != nil {
		return nil, err
	}
	actor := storage.ActivityFilter{ActorUser: req.User}
	if err := s.findActor(ctx, &actor); err != nil {
		return nil, err
	}
	return &storage.TimelineFilter{
		Reach: c.visible(), HostID: c.Host.ID, ProjectID: c.Host.ProjectID, AgentID: c.Host.AgentID,
		SinceUs: since * 1_000_000, UntilUs: until * 1_000_000, Severities: req.Severities,
		ChangeKinds: req.Kinds, Changes: req.Changes,
		User: req.User, ActorID: actor.ActorUserID, Query: req.Query, PrivateNames: canSee, FullCommands: fullCommands,
		NotActions: s.timelineNotActions(), Visible: visibleMatches(req.Query, pol, false), PageOpts: page,
	}, nil
}

// timelineRange is the time that req asks for. A search without a beginning
// goes back timelineSearchDays.
func (s *Service) timelineRange(req *HostTimelineRequest) (since, until int64, err error) {
	since, until = req.SinceUnix, req.UntilUnix
	if since < 0 || until < 0 || since > maxAuthUnix || until > maxAuthUnix {
		return 0, 0, Errorf(apierror.CodeInvalidArgument, "since and until must be Unix times in seconds")
	}
	if until == 0 {
		until = s.now().Add(timelineAhead).Unix()
	}
	if since == 0 && strings.TrimSpace(req.Query) != "" {
		since = max(until-timelineSearchDays*24*3600, 0)
	}
	return since, until, nil
}

// timelineNotActions are the actions the timeline leaves out: the views of a
// host's pages, also those that never share a row, and that its agent
// connected, which is in the connections.
func (s *Service) timelineNotActions() []string {
	out := []string{"session.start", "session.end"}
	for _, spec := range s.specs {
		a := spec.Audit
		if a != nil && spec.SideEffect == ReadOnly && (a.Reads || a.Category == storage.CategoryAgent) && !slices.Contains(out, a.Action) {
			out = append(out, a.Action)
		}
	}
	return out
}

// timelineAccess sets the sources of f: those req asks for, or all the caller
// may read. One that it asks for and the caller may not read is refused.
func (s *Service) timelineAccess(ctx context.Context, c *Call, req *HostTimelineRequest, f *storage.TimelineFilter) ([]TimelineSource, error) {
	out := make([]TimelineSource, len(timelineSources))
	for i, src := range timelineSources {
		asked := slices.Contains(req.Sources, src.name)
		ok, err := s.allowed(ctx, c, src.needs)
		if err != nil {
			return nil, err
		}
		if asked && !ok {
			return nil, fromAuthz(s.mayInProject(ctx, c.Caller, src.needs, c.Resource.ProjectID))
		}
		out[i] = TimelineSource{
			Source: src.name, Allowed: ok, Needs: string(src.needs),
			Shown: ok && (asked || len(req.Sources) == 0 && !src.asked),
		}
		if out[i].Shown {
			f.Sources = append(f.Sources, src.name)
		}
	}
	var err error
	if f.AlertKinds, err = s.visibleAlertKinds(ctx, c); err != nil {
		return nil, err
	}
	at := slices.IndexFunc(out, func(src TimelineSource) bool { return src.Source == storage.TimelineAlerts })
	out[at].AlsoNeeds = missingFor(f.AlertKinds)
	return out, nil
}

// missingFor are the permissions it takes to see alerts of other kinds.
func missingFor(kinds []string) []string {
	var out []string
	for _, k := range alerts.Kinds {
		if !slices.Contains(kinds, k.Name) && !slices.Contains(out, string(k.Reads)) {
			out = append(out, string(k.Reads))
		}
	}
	return out
}

// timelineReach adds to out what lies outside of the list.
func (s *Service) timelineReach(ctx context.Context, req *HostTimelineRequest, f *storage.TimelineFilter, out *HostTimeline) error {
	oldest, err := s.db.Timeline().Oldest(ctx, *f)
	if err != nil {
		return err
	}
	if slices.Contains(f.Sources, storage.TimelineChanges) {
		// Before the first change nothing had changed, once that is recorded.
		since, err := s.db.InventoryChanges().Since(ctx, f.HostID)
		if err != nil {
			return err
		}
		if first := slices.Sorted(maps.Values(since)); len(first) > 0 {
			oldest[storage.TimelineChanges] = first[0] * 1_000_000
		}
		at := slices.IndexFunc(out.Sources, func(src TimelineSource) bool { return src.Source == storage.TimelineChanges })
		out.Sources[at].NotCollected = slices.DeleteFunc(changes.Kinds(), func(kind string) bool { return since[kind] != 0 })
		if out.Sources[at].Limited, err = s.db.InventoryChanges().Limited(ctx, f.HostID); err != nil {
			return err
		}
	}
	for i := range out.Sources {
		out.Sources[i].SinceUs = oldest[out.Sources[i].Source]
	}
	if slices.Contains(f.Sources, storage.TimelineCommands) {
		if out.UndatedUntilUnix, err = s.db.CommandHistory().UndatedFrom(ctx, f.HostID); err != nil {
			return err
		}
	}
	// Only logins and commands can be ahead.
	if req.UntilUnix != 0 || len(req.Kinds)+len(req.Changes)+len(req.Severities) > 0 {
		return nil
	}
	if out.Ahead, err = s.db.Timeline().CountAhead(ctx, *f, f.UntilUs); out.Ahead > 0 {
		out.AheadFromUnix = f.UntilUs / 1_000_000
	}
	return err
}

// timelineRows makes the rows of out, each as its own list would.
func (s *Service) timelineRows(ctx context.Context, c *Call, f *storage.TimelineFilter, out *HostTimeline, events []storage.TimelineEvent) error {
	var activities []*storage.Activity
	for _, e := range events {
		if a, ok := e.Row.(*storage.Activity); ok {
			activities = append(activities, a)
		}
	}
	if err := nameActors(ctx, s.db, activities); err != nil {
		return err
	}
	pol, err := s.redactionPolicy(ctx, c, c.Host)
	if err != nil {
		return err
	}
	values, commands := inventory.NewRedactor(pol, f.PrivateNames), historyRedactor(pol)
	cut, hidden, names := &InventoryCut{Rows: map[string]int{}}, 0, map[string]string{}
	out.Events = make([]TimelineRow, len(events))
	for i, e := range events {
		v := &out.Events[i]
		*v = TimelineRow{AtUs: e.AtUs, Source: e.Source, Time: "occurred", Clock: "server"}
		switch row := e.Row.(type) {
		case *storage.InventoryChange:
			change := changeFor(c, values, row, cut)
			v.Change, v.Time, v.AfterUs = &change, "seen", row.AfterAt*1_000_000
		case *storage.AuthEvent:
			login := authEventFor(c, commands, row, f.PrivateNames)
			login.Hostname = c.Host.Hostname
			v.Login, v.Clock = &login, "host"
			hidden += boolInt(login.UserHidden)
			cut.Values += boolInt(login.Truncated)
		case *storage.CommandHistoryEntry:
			entry := historyEntryFor(c, commands, *row)
			v.Command = &entry
			if row.OccurredAtUnix > 0 {
				v.Clock = "host"
			} else {
				v.Time = "seen"
			}
			cut.Values += boolInt(entry.Truncated)
		case *storage.HostConnection:
			v.Connection = &TimelineConnection{Online: row.Online, Session: NewSessionView(row.Session)}
		case *storage.Alert:
			alert := s.alertView(ctx, row, names)
			v.Alert = &alert
		case *storage.Activity:
			v.Activity = timelineActivity(c, row, cut)
		}
	}
	out.Cut = cut.orNil()
	out.ValueRedaction = valueRedaction(c, values.Level(), values.Masked()+commands.Masked()+hidden)
	out.NamesHidden = !f.PrivateNames
	setViewMeta(c, out.Redaction, out.MaskedValues, len(events), cut.Values)
	return nil
}

// timelineActivity is a as the call may see it: a bounded caller gets it
// without the details, which can be long and hold what someone typed.
func timelineActivity(c *Call, a *storage.Activity, cut *InventoryCut) *ActivityView {
	v := NewActivityView(a)
	if c.Caller.Origin.bounded() {
		if v.Meta != nil {
			v.Meta, v.FullCommand, v.FullCommandHidden = nil, "", false
			cut.Values++
		}
		cut.text(MaxInventoryTextBytes, &v.TargetLabel, &v.Error, &v.ActorUA)
	}
	return &v
}
