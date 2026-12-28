package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Sources of login events, as the collector names them.
const (
	AuthSourceUtmp    = "utmp"
	AuthSourceWtmp    = "wtmp"
	AuthSourceBtmp    = "btmp"
	AuthSourceJournal = "journal"
	AuthSourceAuthLog = "auth_log"
	// AuthSourceLog is the row of host_auth_sources for the journal and
	// the text logs, which are read together: the text logs for what the
	// journal does not cover.
	AuthSourceLog = "log"
)

// Kinds of login events that the server treats in a special way.
const (
	AuthKindLogin         = "login"
	AuthKindLoginFailed   = "login_failed"
	AuthKindInvalidUser   = "invalid_user"
	AuthKindDisconnect    = "disconnect"
	AuthKindSessionActive = "session_active"
	AuthKindSudo          = "sudo"
	AuthKindSu            = "su"
)

// AuthEventKinds are the kinds the collector returns, but for
// session_active: who is logged in now is no event.
var AuthEventKinds = []string{
	AuthKindLogin, AuthKindLoginFailed, "logout", AuthKindInvalidUser, "login_denied", "max_attempts", AuthKindDisconnect,
	"session_opened", "session_closed", "pam_auth_failed", AuthKindSudo, AuthKindSu, "boot", "shutdown",
}

// AuthEventSources are the sources of stored events.
var AuthEventSources = []string{AuthSourceWtmp, AuthSourceBtmp, AuthSourceJournal, AuthSourceAuthLog}

// AuthEventDetails are the parts of an event that nothing searches.
type AuthEventDetails struct {
	// TsInferred: the log has no year or zone and they were worked out.
	TsInferred bool   `json:"ts_inferred,omitempty"`
	Service    string `json:"service,omitempty"`
	// LogHost is the host name in a line of a text log.
	LogHost string `json:"log_host,omitempty"`
	// UserKnown: whether User is an account; nil when the event has no
	// user or the accounts could not be read.
	UserKnown   *bool    `json:"user_known,omitempty"`
	TargetUser  string   `json:"target_user,omitempty"`
	TargetGroup string   `json:"target_group,omitempty"`
	RemotePort  int64    `json:"remote_port,omitempty"`
	Method      string   `json:"method,omitempty"`
	KeyType     string   `json:"key_type,omitempty"`
	Cwd         string   `json:"cwd,omitempty"`
	Command     string   `json:"command,omitempty"`
	Reason      string   `json:"reason,omitempty"`
	Flags       []string `json:"flags,omitempty"`
}

// AuthEvent is one record of a login log. The JSON is the collector's.
type AuthEvent struct {
	ID        string `json:"-"`
	HostID    string `json:"-"`
	ProjectID string `json:"-"`
	EventKey  string `json:"event_key"`
	Source    string `json:"source"`
	Kind      string `json:"kind"`
	// TsUs is in microseconds since 1970, by the host's clock.
	TsUs int64 `json:"ts_us"`
	// User logged in or tried to; for sudo and su, who ran it.
	User string `json:"user"`
	// NamePrivate: User may be a password typed in the wrong place.
	NamePrivate    bool   `json:"-"`
	Success        *bool  `json:"success"`
	RemoteIP       string `json:"remote_ip"`
	RemoteHost     string `json:"remote_host"`
	TTY            string `json:"tty"`
	PID            int64  `json:"pid"`
	KeyFingerprint string `json:"key_fingerprint"`
	// Count is how many times it happened, when that is more than once.
	Count int64 `json:"count"`
	// SumFromUs is set on a sum of Count failed logins of an hour: the time of
	// the first. TsUs is that of the last.
	SumFromUs int64 `json:"-"`
	// DupOf is the id of the event another source has of the same thing.
	DupOf string `json:"-"`
	AuthEventDetails

	// Sources are all that have the event, and Session is set on logins
	// whose end is known. Both are filled in when events are listed.
	Sources []string     `json:"-"`
	Session *AuthSession `json:"-"`
}

func (e *AuthEvent) key() []string { return []string{intKey(e.TsUs), e.ID} }

// AuthSession is how a login ended: with a logout, with the machine
// (boot, shutdown) or, for the logs of sshd, session_closed.
type AuthSession struct {
	EndUs int64
	End   string
}

// AuthEventRepo stores host_auth_events and host_auth_sources.
type AuthEventRepo struct {
	db *Pool
}

func (db *DB) AuthEvents() *AuthEventRepo { return &AuthEventRepo{db: db.Pool} }

const (
	authEventsTable = "host_auth_events"
	authEventCols   = `id, host_id, project_id, event_key, source, kind, ts_us, username, name_private, success, remote_ip,
		remote_host, tty, pid, key_fingerprint, times, dup_of, collected_at_unix, details, sum_from_us`
	// authNameMax bounds what is indexed. The collector cuts names
	// there too; an agent of someone else's may not.
	authNameMax = 256
)

// nameMayBePassword says whether the event's user name was typed by
// someone who did not get in and is not known to be an account: people
// type their password there. Every other kind says that the name is one.
func (e *AuthEvent) nameMayBePassword() bool {
	if e.User == "" || e.UserKnown != nil && *e.UserKnown {
		return false
	}
	switch e.Kind {
	case AuthKindLogin, "logout", "session_opened", "session_closed", AuthKindSessionActive, AuthKindSudo, AuthKindSu:
		return false
	}
	return true
}

// Normalize makes e fit to store: bounded, with one spelling per
// address, and storable, as the names are compared.
func (e *AuthEvent) Normalize() {
	if ip, err := netip.ParseAddr(e.RemoteIP); err == nil {
		e.RemoteIP = ip.Unmap().String()
	}
	for _, s := range []*string{
		&e.EventKey, &e.Source, &e.Kind, &e.User, &e.RemoteIP, &e.RemoteHost, &e.TTY, &e.KeyFingerprint,
	} {
		if len(*s) > authNameMax {
			*s = truncateUTF8(*s, authNameMax)
			e.Flags = append(e.Flags, "server_truncated")
		}
		*s = storableText(*s)
	}
	e.NamePrivate = e.nameMayBePassword()
}

func (e *AuthEvent) row(collectedAtUnix int64) []any {
	details, _ := json.Marshal(&e.AuthEventDetails)
	var success any
	if e.Success != nil {
		success = boolInt(*e.Success)
	}
	return []any{
		e.ID, e.HostID, e.ProjectID, e.EventKey, e.Source, e.Kind, e.TsUs, e.User, boolInt(e.NamePrivate), success, e.RemoteIP,
		e.RemoteHost, e.TTY, e.PID, e.KeyFingerprint, max(e.Count, 1), e.DupOf, collectedAtUnix, string(details), e.SumFromUs,
	}
}

// Insert stores the events of a host that are not there yet and returns how
// many that were.
//
// An event that another source already has gets that one's id as DupOf: the
// nearest in time within authDupWindow of the same kind, user, address and,
// for sudo and su, target and command. Each event stands for at most as many
// of every other source as it counts, so five quick attempts in two logs stay
// five.
func (r *AuthEventRepo) Insert(ctx context.Context, hostID, projectID string, events []*AuthEvent, collectedAtUnix int64) (int, error) {
	if hostID == "" || projectID == "" {
		return 0, errors.New("host_auth_events: host_id + project_id required")
	}
	for _, e := range events {
		e.Normalize()
		if e.EventKey == "" || e.Source == "" || e.Kind == "" {
			return 0, errors.New("host_auth_events: event without a key, source or kind")
		}
	}
	total, failed := 0, failedByPair(events)
	for part := range slices.Chunk(events, authEventsAtOnce) {
		n, err := r.insertPart(ctx, hostID, projectID, part, failed, collectedAtUnix)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// authEventsAtOnce is how many events one transaction stores. Nobody else can
// write during it, 7 ms for 100 events with PostgreSQL. If the collection
// breaks off between two parts, the next one leaves out what is there.
const authEventsAtOnce = 1000

func (r *AuthEventRepo) insertPart(
	ctx context.Context, hostID, projectID string, events []*AuthEvent, failed map[string][]*AuthEvent, collectedAtUnix int64,
) (int, error) {
	// On PostgreSQL two collections of a host can write at once. Rows
	// the other one wrote first are left out by the conflict, and a
	// duplicate of such a row would refer to nothing: start again, now
	// seeing them.
	for range 5 {
		n, ok, err := r.insertOnce(ctx, hostID, projectID, events, failed, collectedAtUnix)
		if ok || err != nil {
			return n, err
		}
	}
	return 0, errors.New("host_auth_events: another collection kept writing the same events")
}

func (r *AuthEventRepo) insertOnce(
	ctx context.Context, hostID, projectID string, events []*AuthEvent, failed map[string][]*AuthEvent, collectedAtUnix int64,
) (int, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, fmt.Errorf("host_auth_events: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	near, err := loadNearEvents(ctx, tx, hostID, events)
	if err != nil {
		return 0, false, err
	}
	near.countAttempts(events, failed)
	rows := make([][]any, 0, len(events))
	for _, e := range events {
		if near.known[e.EventKey] {
			continue
		}
		id, err := uuid.NewV7()
		if err != nil {
			return 0, false, err
		}
		e.ID, e.HostID, e.ProjectID = id.String(), hostID, projectID
		near.add(e, near.match(e))
		rows = append(rows, e.row(collectedAtUnix))
	}
	n, err := insertRows(ctx, tx, authEventsTable, authEventCols, "ON CONFLICT(host_id, event_key) DO NOTHING", rows)
	if err != nil {
		return 0, false, err
	}
	if n != int64(len(rows)) {
		return 0, false, nil
	}
	if err := tx.Commit(); err != nil {
		return 0, false, fmt.Errorf("host_auth_events: commit: %w", err)
	}
	return len(rows), true, nil
}

// authDupWindow is how far apart two sources may have the same event.
// sshd writes wtmp and its log line within a second of each other; a
// text log has whole seconds.
const authDupWindow = 5 * int64(time.Second/time.Microsecond)

// nearEvents are the events around those being inserted.
type nearEvents struct {
	stored []*AuthEvent
	known  map[string]bool
	// primaries by pairKey, and who already is a duplicate of them.
	primaries map[string][]*AuthEvent
	claimed   map[[2]string]int64
}

// pairKey is what two records of one event have in common.
func (e *AuthEvent) pairKey() string {
	key := []string{e.Kind, e.User, e.RemoteIP}
	if e.Kind == AuthKindSudo || e.Kind == AuthKindSu {
		key = append(key, e.TargetUser, e.Command)
	}
	return strings.Join(key, "\x00")
}

func (n *nearEvents) add(e *AuthEvent, dupOf string) {
	n.known[e.EventKey] = true
	e.DupOf = dupOf
	if dupOf != "" {
		n.claimed[[2]string{dupOf, e.Source}] += max(e.Count, 1)
		return
	}
	key := e.pairKey()
	n.primaries[key] = append(n.primaries[key], e)
}

// match finds the event of another source that e is a duplicate of.
func (n *nearEvents) match(e *AuthEvent) string {
	id := n.nearest(e, e.pairKey())
	if id == "" && e.Source == AuthSourceBtmp {
		// For a name without an account sshd writes one to btmp before any password.
		first := *e
		first.Kind = AuthKindInvalidUser
		id = n.nearest(e, first.pairKey())
	}
	return id
}

func (n *nearEvents) nearest(e *AuthEvent, key string) string {
	best, id := authDupWindow+1, ""
	for _, p := range n.primaries[key] {
		apart := max(p.TsUs-e.TsUs, e.TsUs-p.TsUs)
		if apart < best && p.Source != e.Source && n.claimed[[2]string{p.ID, e.Source}] < max(p.Count, 1) {
			best, id = apart, p.ID
		}
	}
	return id
}

// loadNearEvents reads what is stored within twice the window of events:
// a possible primary, and its other duplicates; and the rest of the connection of
// an attempt that failed without a password.
func loadNearEvents(ctx context.Context, tx *sql.Tx, hostID string, events []*AuthEvent) (*nearEvents, error) {
	n := &nearEvents{known: map[string]bool{}, primaries: map[string][]*AuthEvent{}, claimed: map[[2]string]int64{}}
	spans := timeSpans(events, 2*authDupWindow)
	for len(spans) > 0 {
		chunk := spans[:min(historyChunk, len(spans))]
		spans = spans[len(chunk):]
		if err := n.load(ctx, tx, hostID, chunk); err != nil {
			return nil, fmt.Errorf("host_auth_events: near: %w", err)
		}
	}
	return n, nil
}

// nearEventsQuery reads the events of a host within any of spans times. Its
// arguments are these, the host, and the first and last time of all.
//
// CROSS JOIN: SQLite then looks each span up in the index. PostgreSQL does not:
// without the first and last time it would read all events of the host, or of
// all hosts, while nothing else can be written.
func nearEventsQuery(spans int) string {
	return `
		WITH span(lo, hi) AS (VALUES ` + valuesList(spans, "(CAST(? AS BIGINT), CAST(? AS BIGINT))") + `)
		SELECT e.id, e.event_key, e.source, e.kind, e.ts_us, e.username, e.remote_ip, e.pid, e.times, e.dup_of,
		       CASE WHEN e.kind IN ('sudo', 'su') THEN e.details ELSE '' END
		  FROM span CROSS JOIN host_auth_events e
		 WHERE e.host_id = ? AND e.ts_us BETWEEN ? AND ? AND e.ts_us BETWEEN span.lo AND span.hi`
}

func (n *nearEvents) load(ctx context.Context, tx *sql.Tx, hostID string, spans [][2]int64) error {
	args := make([]any, 0, 2*len(spans)+3)
	for _, s := range spans {
		args = append(args, s[0], s[1])
	}
	args = append(args, hostID, spans[0][0], spans[len(spans)-1][1])
	rows, err := tx.QueryContext(ctx, nearEventsQuery(len(spans)), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		e := &AuthEvent{}
		var details, dupOf string
		if err := rows.Scan(&e.ID, &e.EventKey, &e.Source, &e.Kind, &e.TsUs, &e.User, &e.RemoteIP, &e.PID, &e.Count, &dupOf, &details); err != nil {
			return err
		}
		if details != "" {
			_ = json.Unmarshal([]byte(details), &e.AuthEventDetails)
		}
		n.stored = append(n.stored, e)
		n.add(e, dupOf)
	}
	return rows.Err()
}

// timeSpans are the times within margin of events, without overlaps.
func timeSpans(events []*AuthEvent, margin int64) [][2]int64 {
	spans := make([][2]int64, len(events))
	for i, e := range events {
		spans[i] = [2]int64{e.TsUs - margin, e.TsUs + margin}
		if e.attemptReason() != "" {
			spans[i] = [2]int64{e.TsUs - authConnection, e.TsUs + authConnection}
		}
	}
	slices.SortFunc(spans, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	var out [][2]int64
	for _, s := range spans {
		if n := len(out); n > 0 && s[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], s[1])
		} else {
			out = append(out, s)
		}
	}
	return out
}

// --- reading ---

// AuthEventFilter selects events of a project, or of the host HostID
// whatever its project. Archived hosts are left out of the former. Empty fields
// match everything.
type AuthEventFilter struct {
	ProjectID string
	HostID    string
	// HostIDs narrows a project's events to these hosts.
	HostIDs []string
	Kind    string
	Success *bool
	// User matches exactly. Names that may be passwords match only with
	// PrivateNames.
	User         string
	PrivateNames bool
	// Remote is an address, or a host name, exactly.
	Remote string
	// Source also lists the events that are duplicates of another
	// source's, one row per record.
	Source      string
	Fingerprint string
	// Query is a case-insensitive substring of the user, as User matches it,
	// or of where the login came from.
	Query string
	// SinceUs and UntilUs are inclusive; 0 is no limit.
	SinceUs, UntilUs int64
}

func (f AuthEventFilter) where(reach HostReach) (string, []any) {
	where, args := f.scope()
	reached, reachArgs := reach.ofRows("e")
	where, args = where+reached, append(args, reachArgs...)
	add := func(cond string, vals ...any) {
		where += " AND " + cond
		args = append(args, vals...)
	}
	if f.Source == "" {
		add("e.dup_of = ''")
	} else {
		add("e.source = ?", f.Source)
	}
	if f.Kind != "" {
		add("e.kind = ?", f.Kind)
	}
	if f.Success != nil {
		add("e.success = ?", boolInt(*f.Success))
	}
	if f.User != "" {
		// "<> ''" lets the planner use the partial index.
		add("e.username = ? AND e.username <> ''", f.User)
		if !f.PrivateNames {
			add("e.name_private = 0")
		}
	}
	if ip, err := netip.ParseAddr(f.Remote); err == nil {
		add("e.remote_ip = ? AND e.remote_ip <> ''", ip.Unmap().String())
	} else if f.Remote != "" {
		add("e.remote_host = ?", f.Remote)
	}
	if f.Fingerprint != "" {
		add("e.key_fingerprint = ? AND e.key_fingerprint <> ''", f.Fingerprint)
	}
	if f.SinceUs != 0 {
		add("e.ts_us >= ?", f.SinceUs)
	}
	if f.UntilUs != 0 {
		add("e.ts_us <= ?", f.UntilUs)
	}
	user := "e.username"
	if !f.PrivateNames {
		user = "CASE WHEN e.name_private = 0 THEN e.username ELSE '' END"
	}
	return anyLike(where, args, f.Query, []string{user, "e.remote_ip", "e.remote_host"})
}

// scope is the part of where that says on which hosts.
func (f AuthEventFilter) scope() (string, []any) {
	if f.HostID != "" {
		// Not the project too: PostgreSQL would read its index, past the
		// events of every busier host.
		return "e.host_id = ?", []any{f.HostID}
	}
	where := "e.project_id = ? AND EXISTS (SELECT 1 FROM hosts h WHERE h.id = e.host_id AND h.archived_at IS NULL)"
	args := []any{f.ProjectID}
	if len(f.HostIDs) > 0 {
		in, ids := inList(f.HostIDs)
		where += " AND e.host_id IN (" + in + ")"
		args = append(args, ids...)
	}
	return where, args
}

const authEventSelect = `SELECT e.id, e.host_id, e.project_id, e.source, e.kind, e.ts_us, e.username, e.name_private, e.success,
	       e.remote_ip, e.remote_host, e.tty, e.pid, e.key_fingerprint, e.times, e.dup_of, e.details, e.sum_from_us
	  FROM host_auth_events e WHERE `

func scanAuthEvent(row rowScanner) (*AuthEvent, error) {
	var (
		e       AuthEvent
		success sql.NullInt64
		details string
	)
	if err := row.Scan(&e.ID, &e.HostID, &e.ProjectID, &e.Source, &e.Kind, &e.TsUs, &e.User, &e.NamePrivate, &success,
		&e.RemoteIP, &e.RemoteHost, &e.TTY, &e.PID, &e.KeyFingerprint, &e.Count, &e.DupOf, &details, &e.SumFromUs); err != nil {
		return nil, err
	}
	if success.Valid {
		ok := success.Int64 == 1
		e.Success = &ok
	}
	if err := json.Unmarshal([]byte(details), &e.AuthEventDetails); err != nil {
		return nil, fmt.Errorf("details of %s: %w", e.ID, err)
	}
	return &e, nil
}

// List returns one page of size events matching f, newest first, and the
// cursor of the next page. What another source has of an event is merged
// into it, unless f names a source.
func (r *AuthEventRepo) List(ctx context.Context, reach HostReach, f AuthEventFilter, cursor string, size int) ([]*AuthEvent, string, error) {
	events, next, err := r.records(ctx, reach, f, cursor, size)
	if err != nil {
		return nil, "", err
	}
	if err := r.completeAll(ctx, events, f.Source == ""); err != nil {
		return nil, "", err
	}
	return events, next, nil
}

// records is List without what other rows know of the events.
func (r *AuthEventRepo) records(ctx context.Context, reach HostReach, f AuthEventFilter, cursor string, size int) ([]*AuthEvent, string, error) {
	if f.ProjectID == "" && f.HostID == "" {
		return nil, "", errors.New("host_auth_events: a project or host is required")
	}
	where, args := f.where(reach)
	if cursor != "" {
		key, err := decodeCursor(cursor, 2)
		if err != nil {
			return nil, "", err
		}
		at, err := keyInt(key[0])
		if err != nil {
			return nil, "", err
		}
		where += " AND (e.ts_us, e.id) < (?, ?)"
		args = append(args, at, key[1])
	}
	events, next, err := queryPage(ctx, r.db, authEventSelect+where+` ORDER BY e.ts_us DESC, e.id DESC`, args, size,
		scanAuthEvent, (*AuthEvent).key)
	if err != nil {
		return nil, "", fmt.Errorf("host_auth_events: list: %w", err)
	}
	return events, next, nil
}

func (r *AuthEventRepo) completeAll(ctx context.Context, events []*AuthEvent, merge bool) error {
	for chunk := range slices.Chunk(events, MaxPageLimit) {
		if err := r.complete(ctx, chunk, merge); err != nil {
			return fmt.Errorf("host_auth_events: complete: %w", err)
		}
	}
	return nil
}

// complete adds to events what their duplicates know, and how logins
// ended.
func (r *AuthEventRepo) complete(ctx context.Context, events []*AuthEvent, merge bool) error {
	byID := make(map[string]*AuthEvent, len(events))
	ids := make([]string, len(events))
	for i, e := range events {
		e.Sources = []string{e.Source}
		byID[e.ID], ids[i] = e, e.ID
	}
	records := events
	if merge {
		in, args := inList(ids)
		dups, _, err := queryPage(ctx, r.db, authEventSelect+`e.dup_of IN (`+in+`) AND e.dup_of <> '' ORDER BY e.ts_us, e.id`,
			args, len(ids)*len(AuthEventSources), scanAuthEvent, func(e *AuthEvent) []string { return nil })
		if err != nil {
			return err
		}
		records = slices.Concat(events, dups)
		for _, d := range dups {
			byID[d.DupOf].merge(d)
		}
	}
	return r.addSessions(ctx, records, byID)
}

func setIfEmpty[T comparable](to *T, v T) {
	var zero T
	if *to == zero {
		*to = v
	}
}

// merge takes from d, a record of the same event, what e lacks. The pid
// is left alone: wtmp has another one than the log.
func (e *AuthEvent) merge(d *AuthEvent) {
	if !slices.Contains(e.Sources, d.Source) {
		e.Sources = append(e.Sources, d.Source)
	}
	setIfEmpty(&e.RemoteHost, d.RemoteHost)
	setIfEmpty(&e.TTY, d.TTY)
	setIfEmpty(&e.KeyFingerprint, d.KeyFingerprint)
	setIfEmpty(&e.Service, d.Service)
	setIfEmpty(&e.LogHost, d.LogHost)
	setIfEmpty(&e.UserKnown, d.UserKnown)
	setIfEmpty(&e.Success, d.Success)
	setIfEmpty(&e.TargetUser, d.TargetUser)
	setIfEmpty(&e.TargetGroup, d.TargetGroup)
	setIfEmpty(&e.RemotePort, d.RemotePort)
	setIfEmpty(&e.Method, d.Method)
	setIfEmpty(&e.KeyType, d.KeyType)
	setIfEmpty(&e.Cwd, d.Cwd)
	setIfEmpty(&e.Command, d.Command)
	setIfEmpty(&e.Reason, d.Reason)
	for _, f := range d.Flags {
		if !slices.Contains(e.Flags, f) {
			e.Flags = append(e.Flags, f)
		}
	}
}

// addSessions finds the end of the logins in records and puts it on the
// event in byID each belongs to. In wtmp a session ends with the next
// record of its terminal, if that is a logout, or when the machine goes
// down; in the logs, when the process that logged the login says so.
func (r *AuthEventRepo) addSessions(ctx context.Context, records []*AuthEvent, byID map[string]*AuthEvent) error {
	logins, args := loginsToEnd(records, byID)
	if len(logins) == 0 {
		return nil
	}
	first := func(cond string) string {
		return ` SELECT l.id, e.kind, e.ts_us FROM l JOIN host_auth_events e ON e.id = (
			SELECT x.id FROM host_auth_events x WHERE x.host_id = l.host_id AND x.ts_us > l.since AND ` + cond + ` ORDER BY x.ts_us LIMIT 1)`
	}
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		WITH l(id, host_id, since, tty, pid) AS (VALUES `+valuesList(len(logins), "(?, ?, CAST(? AS BIGINT), ?, CAST(? AS BIGINT))")+`)`+
		first(`x.tty = l.tty AND x.source = 'wtmp' AND l.tty <> '' AND x.kind IN ('login', 'logout')`)+` UNION ALL`+
		// The machine's records have no terminal.
		first(`x.tty = '' AND x.source = 'wtmp' AND x.kind IN ('boot', 'shutdown')`)+` UNION ALL`+
		first(`x.pid = l.pid AND x.kind = 'session_closed' AND l.pid > 0`), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	ends := map[*AuthEvent]AuthSession{}
	for rows.Next() {
		var id string
		var s AuthSession
		if err := rows.Scan(&id, &s.End, &s.EndUs); err != nil {
			return err
		}
		e := logins[id]
		if was, ok := ends[e]; !ok || s.EndUs < was.EndUs {
			ends[e] = s
		}
	}
	for e, s := range ends {
		// The terminal was used again and the log does not say since
		// when it was free.
		if s.End != AuthKindLogin {
			e.Session = &s
		}
	}
	return rows.Err()
}

// loginsToEnd returns the event of each login record by its id, and the
// rows of what addSessions looks for: the terminal for wtmp, the process
// for the logs.
func loginsToEnd(records []*AuthEvent, byID map[string]*AuthEvent) (map[string]*AuthEvent, []any) {
	var args []any
	logins := map[string]*AuthEvent{}
	for _, e := range records {
		if e.Kind != AuthKindLogin {
			continue
		}
		tty, pid := "", int64(0)
		if e.Source == AuthSourceWtmp {
			tty = e.TTY
		} else {
			pid = e.PID
		}
		logins[e.ID] = byID[cmp.Or(e.DupOf, e.ID)]
		if logins[e.ID] == nil { // with a source filter
			logins[e.ID] = byID[e.ID]
		}
		args = append(args, e.ID, e.HostID, e.TsUs, tty, pid)
	}
	return logins, args
}

// AuthKeyUse is the last login with a key, in microseconds since 1970; 0
// when there is none.
type AuthKeyUse struct {
	Host, Project int64
}

// LastKeyUse looks up when keys, pairs of a host id and a fingerprint,
// last logged someone in, on that host and on any that reach has in the project.
func (r *AuthEventRepo) LastKeyUse(ctx context.Context, reach HostReach, projectID string, keys [][2]string) (map[[2]string]AuthKeyUse, error) {
	out := make(map[[2]string]AuthKeyUse, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	args := make([]any, 0, 2*len(keys)+1)
	for _, k := range keys {
		args = append(args, k[0], k[1])
	}
	last := func(cond string) string {
		return `COALESCE((SELECT e.ts_us FROM host_auth_events e WHERE ` + cond + ` AND e.key_fingerprint = k.print
			AND e.key_fingerprint <> '' AND e.kind = 'login' ORDER BY e.ts_us DESC LIMIT 1), 0)`
	}
	reached, reachArgs := reach.ofRows("e")
	args = append(append(args, projectID), reachArgs...)
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		WITH k(host_id, print) AS (VALUES `+valuesList(len(keys), "(?, ?)")+`)
		SELECT k.host_id, k.print, `+last("e.host_id = k.host_id")+`, `+last("e.project_id = ?"+reached)+` FROM k`, args...)
	if err != nil {
		return nil, fmt.Errorf("host_auth_events: key use: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k [2]string
		var u AuthKeyUse
		if err := rows.Scan(&k[0], &k[1], &u.Host, &u.Project); err != nil {
			return nil, err
		}
		out[k] = u
	}
	return out, rows.Err()
}

// --- retention ---

// DeleteBefore deletes events older than cutoffUnix, on every host.
// Returns the rows deleted.
func (r *AuthEventRepo) DeleteBefore(ctx context.Context, cutoffUnix int64, batch int) (int64, error) {
	hosts, err := hostsOver(ctx, r.db, "host_auth_sources", 0)
	if err != nil {
		return 0, err
	}
	var total int64
	for host := range hosts {
		n, err := deleteWhere(ctx, r.db, authEventsTable, "host_id = ? AND ts_us < ?", []any{host, cutoffUnix * 1_000_000}, batch)
		total += n
		if err == nil && n > 0 {
			err = r.setPruned(ctx, host, cutoffUnix)
		}
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// TrimPerHost keeps the newest maxPerHost events of each host. Returns
// the rows deleted.
func (r *AuthEventRepo) TrimPerHost(ctx context.Context, maxPerHost int) (int64, error) {
	n, hosts, err := trimPerHost(ctx, r.db, authEventsTable, "ts_us DESC, id DESC", maxPerHost)
	for _, host := range hosts {
		var oldest int64
		if serr := r.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(ts_us), 0) FROM host_auth_events WHERE host_id = ?`, host).Scan(&oldest); serr != nil {
			return n, errors.Join(err, serr)
		}
		// Others of that second may be gone.
		if serr := r.setPruned(ctx, host, oldest/1_000_000+1); serr != nil {
			return n, errors.Join(err, serr)
		}
	}
	return n, err
}

func (r *AuthEventRepo) setPruned(ctx context.Context, hostID string, beforeUnix int64) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE host_auth_sources SET pruned_before_unix = ? WHERE host_id = ? AND pruned_before_unix < ?`, beforeUnix, hostID, beforeUnix)
	if err != nil {
		return fmt.Errorf("host_auth_sources: pruned: %w", err)
	}
	return nil
}

// LoginAttempt is a login or a failed login, in short.
type LoginAttempt struct {
	TsUs     int64
	RemoteIP string
	Success  bool
	// User is set on logins: it is an account then.
	User  string
	Times int64
}

// loginAttempts selects the logins and failed logins of a host, each
// once, whatever logs have it.
const loginAttempts = ` FROM host_auth_events WHERE host_id = ? AND dup_of = '' AND kind IN ('` + AuthKindLogin + `', '` + AuthKindLoginFailed + `')`

// CollectedSpan returns the first and last time of the login attempts
// that were collected at collectedFrom or later (Unix seconds) and are
// not older than tsFrom; 0, 0 without any.
func (r *AuthEventRepo) CollectedSpan(ctx context.Context, hostID string, collectedFrom, tsFrom int64) (first, last int64, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(ts_us), 0), COALESCE(MAX(ts_us), 0)`+loginAttempts+
		` AND collected_at_unix >= ? AND ts_us >= ?`, hostID, collectedFrom, tsFrom).Scan(&first, &last)
	if err != nil {
		return 0, 0, fmt.Errorf("host_auth_events: collected span: %w", err)
	}
	return first, last, nil
}

// LoginAttempts returns the host's login attempts from one time to
// another, both included, in the order they happened: the first limit of
// them, or all when it is 0.
func (r *AuthEventRepo) LoginAttempts(ctx context.Context, hostID string, fromUs, toUs int64, limit int) ([]LoginAttempt, error) {
	if limit == 0 {
		limit = math.MaxInt32
	}
	rows, err := r.db.QueryContext(ctx, `SELECT ts_us, remote_ip, kind = '`+AuthKindLogin+`',
		CASE WHEN kind = '`+AuthKindLogin+`' AND name_private = 0 THEN username ELSE '' END, times`+loginAttempts+
		` AND ts_us BETWEEN ? AND ? ORDER BY ts_us, id LIMIT ?`, hostID, fromUs, toUs, limit)
	if err != nil {
		return nil, fmt.Errorf("host_auth_events: login attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []LoginAttempt
	for rows.Next() {
		var a LoginAttempt
		if err := rows.Scan(&a.TsUs, &a.RemoteIP, &a.Success, &a.User, &a.Times); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
