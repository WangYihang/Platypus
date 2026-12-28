package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Sources of a host's timeline (docs/design/host-timeline.md).
const (
	TimelineChanges      = "changes"
	TimelineLogins       = "logins"
	TimelineFailedLogins = "failed_logins"
	TimelineCommands     = "commands"
	TimelineConnections  = "connections"
	TimelineAlerts       = "alerts"
	TimelinePlatypus     = "platypus"
)

// The kinds of login events of the timeline. disconnect, session_opened and
// session_closed are left out: the login says how long it lasted.
var (
	authKindsLogins = []string{AuthKindLogin, "logout", AuthKindSudo, AuthKindSu, "boot", "shutdown"}
	authKindsFailed = []string{AuthKindLoginFailed, AuthKindInvalidUser, "login_denied", "max_attempts", "pam_auth_failed"}
)

// TimelineFilter selects one page of the timeline of a host. Empty fields
// match everything, but Sources and AlertKinds name all that is read.
type TimelineFilter struct {
	// Reach is that of who reads it, for what tells of other hosts.
	Reach                      HostReach
	HostID, ProjectID, AgentID string
	Sources                    []string
	AlertKinds                 []string
	// SinceUs is inclusive, UntilUs is not. UntilUs must be set: the clock
	// of a host can be far ahead.
	SinceUs, UntilUs int64
	// Severities leaves only the sources that have one.
	Severities []string
	// ChangeKinds and Changes select changes, and leave only them.
	ChangeKinds, Changes []string
	// User is the account of a login or command, the owner of a changed
	// item or, by ActorID too, who did something in Platypus. It leaves only
	// the sources that have one.
	User, ActorID string
	Query         string
	// PrivateNames: User and Query match names that may be passwords, too.
	PrivateNames bool
	// FullCommands is that of ActivityFilter.
	FullCommands bool
	// NotActions are actions in Platypus to leave out.
	NotActions []string
	// Visible is that of CommandHistoryFilter, for the commands.
	Visible func(*CommandHistoryEntry) bool
	PageOpts
}

// TimelineEvent is a row of one of the sources: *InventoryChange, *AuthEvent,
// *CommandHistoryEntry, *HostConnection, *Alert or *Activity.
type TimelineEvent struct {
	AtUs   int64
	Source string
	Row    any
	// feed and cursor are its place in the timeline.
	feed   int
	cursor string
}

// HostConnection is that the agent of a host connected (Online), or was
// disconnected again.
type HostConnection struct {
	*Session
	Online bool
}

func (c *HostConnection) at() time.Time {
	if c.Online {
		return c.ConnectedAt
	}
	return *c.DisconnectedAt
}

// timelineFeed reads one kind of rows, newest first, through an index that
// starts with the host and has the time next. A source has several where one
// query would pass over many rows that are not wanted.
type timelineFeed struct {
	name, source string
	// severity and user: whether its rows have one.
	severity, user bool
	// unit of its times, and ties, what comes after the time in its cursor
	// to sort before all rows of that time.
	unit time.Duration
	ties []string
	// read returns the page of f after f.Cursor, a cursor of the feed, and
	// whether there is more.
	read func(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error)
}

// before is the cursor of what is older than us.
func (d *timelineFeed) before(us int64) string {
	at := us * int64(time.Microsecond/d.unit)
	if d.unit > time.Microsecond {
		n := int64(d.unit / time.Microsecond)
		at = (us + n - 1) / n
	}
	return encodeCursor(append([]string{intKey(at)}, d.ties...)...)
}

// timelineFeeds are in the order of events of the same time. The names are
// in cursors.
var timelineFeeds = slices.Concat(
	[]timelineFeed{{name: "changes", source: TimelineChanges, severity: true, user: true, unit: time.Second, ties: []string{""}, read: readChanges}},
	loginFeeds(TimelineLogins, authKindsLogins),
	loginFeeds(TimelineFailedLogins, authKindsFailed),
	[]timelineFeed{
		{name: "commands", source: TimelineCommands, user: true, unit: time.Second, ties: []string{"-1", "-1", ""}, read: readCommands},
		{name: "commands_undated", source: TimelineCommands, user: true, unit: time.Second, ties: []string{"-1", ""}, read: readUndatedCommands},
		{name: "online", source: TimelineConnections, unit: time.Nanosecond, ties: []string{""}, read: readConnections(true)},
		{name: "offline", source: TimelineConnections, unit: time.Nanosecond, ties: []string{""}, read: readConnections(false)},
		{name: "alerts", source: TimelineAlerts, severity: true, unit: time.Millisecond, ties: []string{""}, read: readAlerts},
		platypusFeed("platypus_host", "host", func(f *TimelineFilter) string { return f.HostID }),
		platypusFeed("platypus_agent", "agent", func(f *TimelineFilter) string { return f.AgentID }),
		// Transfers had the id of the host with the type of an agent.
		platypusFeed("platypus_transfer", "agent", func(f *TimelineFilter) string { return f.HostID }),
	},
)

func (d *timelineFeed) wanted(f *TimelineFilter) bool {
	if len(f.ChangeKinds)+len(f.Changes) > 0 && d.source != TimelineChanges {
		return false
	}
	return slices.Contains(f.Sources, d.source) && (len(f.Severities) == 0 || d.severity) && (f.User == "" || d.user)
}

// TimelineRepo reads what other repos write; it has no table.
type TimelineRepo struct{ db *DB }

// Timeline returns the repo handle.
func (db *DB) Timeline() *TimelineRepo { return &TimelineRepo{db: db} }

// List returns one page of the timeline, newest first, and the cursor of the
// next page. The cursor is the place of the last event, and every feed goes on
// from there, also one that did not exist when the cursor was made.
func (r *TimelineRepo) List(ctx context.Context, f TimelineFilter) ([]TimelineEvent, string, error) {
	from, err := parsePlace(&f)
	if err != nil {
		return nil, "", err
	}
	var events []TimelineEvent
	more := false
	for i := range timelineFeeds {
		feed := &timelineFeeds[i]
		if !feed.wanted(&f) {
			continue
		}
		page := f
		page.Limit, page.Cursor = f.Size(), from.cursorOf(i)
		rows, rest, err := feed.read(ctx, r.db, &page)
		if err != nil {
			return nil, "", fmt.Errorf("timeline: %s: %w", feed.name, err)
		}
		for j := range rows {
			rows[j].Source, rows[j].feed = feed.source, i
		}
		events, more = append(events, rows...), more || rest
	}
	// Stable: at the same time the order of the feeds and in each stays.
	slices.SortStableFunc(events, func(a, b TimelineEvent) int { return cmp.Compare(b.AtUs, a.AtUs) })
	next := ""
	if size := f.Size(); len(events) > size || more {
		events = events[:size]
		last := events[size-1]
		next = encodeCursor(intKey(last.AtUs), timelineFeeds[last.feed].name, last.cursor)
	}
	return events, next, r.completeLogins(ctx, events)
}

// timelinePlace is where a page starts: after the event that feed has at
// cursor, or before atUs if feed is -1.
type timelinePlace struct {
	atUs   int64
	feed   int
	cursor string
}

func parsePlace(f *TimelineFilter) (timelinePlace, error) {
	if f.Cursor == "" {
		return timelinePlace{atUs: f.UntilUs, feed: -1}, nil
	}
	key, err := decodeCursor(f.Cursor, 3)
	if err != nil {
		return timelinePlace{}, err
	}
	at, err := keyInt(key[0])
	if err != nil {
		return timelinePlace{}, err
	}
	feed := slices.IndexFunc(timelineFeeds, func(d timelineFeed) bool { return d.name == key[1] })
	if feed < 0 {
		return timelinePlace{}, fmt.Errorf("%w: unknown source", ErrInvalidCursor)
	}
	return timelinePlace{atUs: at, feed: feed, cursor: key[2]}, nil
}

func (p timelinePlace) cursorOf(feed int) string {
	switch {
	case feed == p.feed:
		return p.cursor
	case p.feed >= 0 && feed > p.feed:
		return timelineFeeds[feed].before(p.atUs + 1) // its events of that time come next
	}
	return timelineFeeds[feed].before(p.atUs)
}

func (r *TimelineRepo) completeLogins(ctx context.Context, events []TimelineEvent) error {
	var logins []*AuthEvent
	for _, e := range events {
		if l, ok := e.Row.(*AuthEvent); ok {
			logins = append(logins, l)
		}
	}
	return r.db.AuthEvents().completeAll(ctx, logins, true)
}

// timelineStart finds the oldest event of a source: q selects its time, in unit
// or, if that is 0, as a timestamp.
type timelineStart struct {
	source, q string
	args      []any
	unit      time.Duration
}

func timelineStarts(f *TimelineFilter) []timelineStart {
	kinds, kindArgs := inList(f.AlertKinds)
	if len(f.AlertKinds) == 0 {
		kinds = "NULL"
	}
	const activity = `SELECT at FROM activities WHERE target_type = ? AND target_id = ? AND coalesce_key IS NULL ORDER BY at LIMIT 1`
	host := []any{f.HostID}
	return []timelineStart{
		{TimelineChanges, `SELECT seen_at_unix FROM host_inventory_changes WHERE host_id = ? ORDER BY seen_at_unix LIMIT 1`, host, time.Second},
		{TimelineLogins, `SELECT ts_us FROM host_auth_events WHERE host_id = ? ORDER BY ts_us LIMIT 1`, host, time.Microsecond},
		{TimelineCommands, `SELECT occurred_at_unix FROM host_command_history WHERE host_id = ? AND occurred_at_unix > 0 ORDER BY occurred_at_unix LIMIT 1`, host, time.Second},
		{TimelineAlerts, `SELECT opened_at FROM alerts WHERE host_id = ? AND kind IN (` + kinds + `) ORDER BY opened_at LIMIT 1`, append(slices.Clone(host), kindArgs...), time.Millisecond},
		{TimelineConnections, `SELECT connected_at FROM sessions WHERE host_id = ? ORDER BY connected_at LIMIT 1`, host, 0},
		{TimelinePlatypus, activity, []any{"host", f.HostID}, 0},
		{TimelinePlatypus, activity, []any{"agent", f.AgentID}, 0},
		{TimelinePlatypus, activity, []any{"agent", f.HostID}, 0},
	}
}

func (q *timelineStart) atUs(ctx context.Context, db *Pool) (int64, error) {
	row := db.QueryRowContext(ctx, q.q, q.args...)
	if q.unit == 0 {
		var at time.Time
		if err := row.Scan(&at); err != nil {
			return 0, err
		}
		return at.UnixMicro(), nil
	}
	var at int64
	err := row.Scan(&at)
	return at * int64(q.unit/time.Microsecond), err
}

// Oldest returns the time of the oldest event of each of f's sources but the
// failed logins; one without events is missing. What f searches for does not
// matter.
func (r *TimelineRepo) Oldest(ctx context.Context, f TimelineFilter) (map[string]int64, error) {
	out := map[string]int64{}
	for _, q := range timelineStarts(&f) {
		if !slices.Contains(f.Sources, q.source) {
			continue
		}
		us, err := q.atUs(ctx, r.db.Pool)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("timeline: oldest of %s: %w", q.source, err)
		}
		if old, ok := out[q.source]; !ok || us < old {
			out[q.source] = us
		}
	}
	return out, nil
}

// MaxTimelineAhead is how far CountAhead counts per source.
const MaxTimelineAhead = 1000

// CountAhead counts the logins and commands of f's sources at us or later, as
// a host whose clock is ahead writes them.
func (r *TimelineRepo) CountAhead(ctx context.Context, f TimelineFilter, us int64) (int, error) {
	total := 0
	count := func(from string, args ...any) error {
		n := 0
		//nolint:gosec // G202: constant fragments, values bound
		err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM `+from+` LIMIT ?) x`, append(args, MaxTimelineAhead)...).Scan(&n)
		total += n
		return err
	}
	for source, kinds := range map[string][]string{TimelineLogins: authKindsLogins, TimelineFailedLogins: authKindsFailed} {
		if !slices.Contains(f.Sources, source) {
			continue
		}
		in, args := inList(kinds)
		if err := count(`host_auth_events WHERE host_id = ? AND ts_us >= ? AND dup_of = '' AND kind IN (`+in+`)`, append([]any{f.HostID, us}, args...)...); err != nil {
			return 0, fmt.Errorf("timeline: count %s ahead: %w", source, err)
		}
	}
	if slices.Contains(f.Sources, TimelineCommands) {
		if err := count(`host_command_history WHERE host_id = ? AND occurred_at_unix >= ?`, f.HostID, secondsFrom(us)); err != nil {
			return 0, fmt.Errorf("timeline: count commands ahead: %w", err)
		}
	}
	return total, nil
}

func timelineEvents[T any](rows []T, next string, err error, atUs func(T) int64, key func(T) []string) ([]TimelineEvent, bool, error) {
	if err != nil {
		return nil, false, err
	}
	out := make([]TimelineEvent, len(rows))
	for i, row := range rows {
		out[i] = TimelineEvent{AtUs: atUs(row), Row: row, cursor: encodeCursor(key(row)...)}
	}
	return out, next != "", nil
}

// secondsFrom is the first full second that is not before us.
func secondsFrom(us int64) int64 { return (us + 999_999) / 1_000_000 }

func sinceTime(us int64) *time.Time {
	if us == 0 {
		return nil
	}
	t := time.UnixMicro(us).UTC()
	return &t
}

func readChanges(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error) {
	rows, next, err := db.InventoryChanges().List(ctx, AllHosts(), InventoryChangeFilter{
		ProjectID: f.ProjectID, HostID: f.HostID, Kinds: f.ChangeKinds, Changes: f.Changes, Severities: f.Severities,
		User: f.User, Query: f.Query, Since: secondsFrom(f.SinceUs), PageOpts: f.PageOpts,
	})
	return timelineEvents(rows, next, err, func(c *InventoryChange) int64 { return c.SeenAt * 1_000_000 }, (*InventoryChange).key)
}

func loginFeeds(source string, kinds []string) []timelineFeed {
	feeds := make([]timelineFeed, len(kinds))
	for i, kind := range kinds {
		read := func(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error) {
			rows, next, err := db.AuthEvents().records(ctx, AllHosts(), AuthEventFilter{
				HostID: f.HostID, Kind: kind, User: f.User, PrivateNames: f.PrivateNames, Query: f.Query, SinceUs: f.SinceUs,
			}, f.Cursor, f.Limit)
			return timelineEvents(rows, next, err, func(e *AuthEvent) int64 { return e.TsUs }, (*AuthEvent).key)
		}
		feeds[i] = timelineFeed{name: kind, source: source, user: true, unit: time.Microsecond, ties: []string{""}, read: read}
	}
	return feeds
}

func readCommands(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error) {
	key := func(e *CommandHistoryEntry) []string {
		return []string{intKey(e.OccurredAtUnix), intKey(e.FirstSeenAtUnix), intKey(e.EntryIndex), e.ID}
	}
	rows, next, err := db.CommandHistory().newest(ctx, f, []string{"occurred_at_unix", "first_seen_at_unix", "entry_index", "id"},
		"occurred_at_unix > 0", nil, key)
	return timelineEvents(rows, next, err, func(e *CommandHistoryEntry) int64 { return e.OccurredAtUnix * 1_000_000 }, key)
}

func readUndatedCommands(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error) {
	from, err := db.CommandHistory().UndatedFrom(ctx, f.HostID)
	if err != nil {
		return nil, false, err
	}
	key := func(e *CommandHistoryEntry) []string {
		return []string{intKey(e.FirstSeenAtUnix), intKey(e.EntryIndex), e.ID}
	}
	rows, next, err := db.CommandHistory().newest(ctx, f, []string{"first_seen_at_unix", "entry_index", "id"},
		"occurred_at_unix = 0 AND first_seen_at_unix > ?", []any{from}, key)
	return timelineEvents(rows, next, err, func(e *CommandHistoryEntry) int64 { return e.FirstSeenAtUnix * 1_000_000 }, key)
}

// UndatedFrom is when the first commands without a time were collected that
// are still kept, 0 without any. When those were run nobody knows.
func (r *CommandHistoryRepo) UndatedFrom(ctx context.Context, hostID string) (int64, error) {
	var at int64
	err := r.db.QueryRowContext(ctx, `SELECT first_seen_at_unix FROM host_command_history
		WHERE host_id = ? AND occurred_at_unix = 0 ORDER BY first_seen_at_unix LIMIT 1`, hostID).Scan(&at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("host_command_history: first without a time: %w", err)
	}
	return at, nil
}

// newest returns a page of f's commands that match cond, ordered by cols, the
// first of which is their time. key are the values of cols of an entry.
func (r *CommandHistoryRepo) newest(
	ctx context.Context, f *TimelineFilter, cols []string, cond string, condArgs []any, key func(*CommandHistoryEntry) []string,
) ([]*CommandHistoryEntry, string, error) {
	where, args := equal("host_id = ? AND "+cond, append([]any{f.HostID}, condArgs...), "username", f.User)
	where, args = anyLike(where, args, f.Query, []string{"command"})
	if f.SinceUs > 0 {
		where, args = where+" AND "+cols[0]+" >= ?", append(args, secondsFrom(f.SinceUs))
	}
	after, err := decodeCursor(f.Cursor, len(cols))
	if err != nil {
		return nil, "", err
	}
	vals := make([]any, len(after))
	for i, v := range after {
		if vals[i] = v; i < len(after)-1 {
			if vals[i], err = keyInt(v); err != nil {
				return nil, "", err
			}
		}
	}
	// The leading comparison is one the index can seek to, as in afterKeyID.
	where += " AND " + cols[0] + " <= ? AND (" + strings.Join(cols, ", ") + ") < (" + placeholders(len(vals)) + ")"
	args = append(append(args, vals[0]), vals...)
	//nolint:gosec // G202: constant fragments, values bound
	q := `SELECT ` + historyCols + ` FROM host_command_history WHERE ` + where + ` ORDER BY ` + strings.Join(cols, " DESC, ") + ` DESC`
	return queryPageOf(ctx, r.db, q, args, f.Size(), f.Visible, scanHistoryEntry, key)
}

func readConnections(online bool) func(context.Context, *DB, *TimelineFilter) ([]TimelineEvent, bool, error) {
	col := "disconnected_at"
	if online {
		col = "connected_at"
	}
	key := func(c *HostConnection) []string { return []string{timeKey(c.at()), c.ID} }
	return func(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error) {
		where, args := "host_id = ? AND "+col+" IS NOT NULL", []any{f.HostID}
		where, args = anyLike(where, args, f.Query, []string{"id", "ingress_addr", "COALESCE(remote_addr, '')", "COALESCE(version, '')"})
		if since := sinceTime(f.SinceUs); since != nil {
			where, args = where+" AND "+col+" >= ?", append(args, *since)
		}
		after, afterArgs, err := afterTimeID(f.Cursor, col, "id")
		if err != nil {
			return nil, false, err
		}
		//nolint:gosec // G202: constant fragments, values bound
		q := sessionSelect + ` WHERE ` + where + ` AND ` + after + ` ORDER BY ` + col + ` DESC, id DESC`
		rows, next, err := queryPage(ctx, db.Pool, q, append(args, afterArgs...), f.Size(), func(s rowScanner) (*HostConnection, error) {
			row, err := scanSession(s)
			return &HostConnection{Session: row, Online: online}, err
		}, key)
		return timelineEvents(rows, next, err, func(c *HostConnection) int64 { return c.at().UnixMicro() }, key)
	}
}

func readAlerts(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error) {
	rows, next, err := db.Alerts().List(ctx, f.Reach, AlertFilter{
		ProjectID: f.ProjectID, HostID: f.HostID, Kinds: f.AlertKinds, Severities: f.Severities, Query: f.Query,
		ByOpened: true, OpenedFrom: (f.SinceUs + 999) / 1000, PageOpts: f.PageOpts,
	})
	return timelineEvents(rows, next, err, func(a *Alert) int64 { return a.OpenedAt * 1000 }, (*Alert).openedKey)
}

func platypusFeed(name, targetType string, id func(*TimelineFilter) string) timelineFeed {
	read := func(ctx context.Context, db *DB, f *TimelineFilter) ([]TimelineEvent, bool, error) {
		if id(f) == "" {
			return nil, false, nil // the host never had an agent
		}
		af := ActivityFilter{
			ProjectID: &f.ProjectID, TargetType: targetType, TargetID: id(f), ActorUser: f.User, ActorUserID: f.ActorID,
			NotActions: f.NotActions, Unrepeated: true, Search: f.Query, FullCommands: f.FullCommands, Limit: f.Size(), Cursor: f.Cursor,
		}
		if since := sinceTime(f.SinceUs); since != nil {
			af.From = *since
		}
		rows, next, err := db.Activities().List(ctx, AllHosts(), af)
		return timelineEvents(rows, next, err, func(a *Activity) int64 { return a.At.UnixMicro() }, (*Activity).key)
	}
	return timelineFeed{name: name, source: TimelinePlatypus, user: true, unit: time.Nanosecond, ties: []string{"0"}, read: read}
}
