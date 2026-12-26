package storage

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// Activity is one row of the activity log, which has one for every action of a
// user, an agent or the server. What is only of one action is in Meta.
//
// ProjectID is nil for what happens outside a project, such as a login.
type Activity struct {
	ID           int64
	At           time.Time
	ProjectID    *string
	ActorType    string // "user" | "system" | "agent" | "api_token" | "anonymous"
	ActorUser    string
	ActorIP      string
	ActorUA      string
	ActorTokenID string
	Category     string
	Action       string
	TargetType   string
	TargetID     string
	TargetLabel  string
	Outcome      string // "success" | "denied" | "error"
	Error        string
	DurationMs   *int64
	RequestID    string
	SessionID    string
	Meta         string // JSON-encoded payload; "" when none

	// FullCommand is the complete command if Meta has it shortened, "" otherwise.
	// It may hold a password: a reader without ActivityFilter.FullCommands gets
	// FullCommandHidden instead.
	FullCommand       string
	FullCommandHidden bool

	// Count is how many calls this row stands for. 1 for an ordinary
	// row; > 1 when coalescible reads were folded into it.
	Count int64
	// LastAt is the time of the latest call folded into the row. Equal
	// to At when the row was never coalesced. At is the first call.
	LastAt time.Time

	// ActorName is what a reader calls the actor. It is not stored:
	// internal/operations fills it in for the rows it returns.
	ActorName string
}

// actor type constants.
const (
	ActorTypeUser      = "user"
	ActorTypeSystem    = "system"
	ActorTypeAgent     = "agent"
	ActorTypeAPIToken  = "api_token"
	ActorTypeAnonymous = "anonymous"
)

// outcome constants.
const (
	OutcomeSuccess = "success"
	OutcomeDenied  = "denied"
	OutcomeError   = "error"
)

// The categories in use. Others are accepted, but clients should prefer these.
const (
	CategoryAuth     = "auth"
	CategorySession  = "session"
	CategoryCommand  = "command"
	CategoryFile     = "file"
	CategoryTunnel   = "tunnel"
	CategoryListener = "listener"
	CategoryAgent    = "agent"
	CategoryAdmin    = "admin"
	CategoryProject  = "project"
	CategoryServer   = "server"
	CategoryUser     = "user"
	CategoryHTTP     = "http"
)

// Activities returns the repo handle. Kept short to match the rest of
// the storage API (db.Users(), db.Projects(), …).
func (db *DB) Activities() *ActivityRepo {
	return &ActivityRepo{db: db.DB, dialect: dialectOf(db)}
}

type ActivityRepo struct {
	db      *sql.DB
	dialect string
}

// Record inserts one activity row, or folds it into a recent
// matching row when the action is on the coalescible allow-list (see
// activity_coalesce.go) and the default window applies. The caller is
// expected to set At explicitly — we don't default here because some
// recorders want to preserve a start time measured earlier.
func (r *ActivityRepo) Record(ctx context.Context, e *Activity) error {
	_, err := r.RecordWithin(ctx, e, DefaultCoalesceWindow)
	return err
}

// RecordWithin is Record with an explicit coalescing window. A window
// <= 0 disables coalescing. Returns true when the event was folded
// into an existing row instead of inserted.
func (r *ActivityRepo) RecordWithin(ctx context.Context, e *Activity, window time.Duration) (bool, error) {
	if err := normalizeActivity(e); err != nil {
		return false, err
	}
	if window <= 0 || !coalescible(e) {
		return false, r.recordWithEvent(ctx, e)
	}
	return r.recordCoalesced(ctx, e, window)
}

// RecordAll is Record for several rows, in their order: all are stored or none.
// Rows without a count or a message to channels go in one statement each run, as
// each round trip is slow on a busy machine and holds up all other writers. When
// it is refused, Record tells which row it is for.
func (r *ActivityRepo) RecordAll(ctx context.Context, es []*Activity) error {
	if len(es) == 1 {
		return r.Record(ctx, es[0])
	}
	for _, e := range es {
		if err := normalizeActivity(e); err != nil {
			return err
		}
	}
	if !slices.ContainsFunc(es, notPlain) {
		return insertActivities(ctx, r.db, es)
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error { return recordMixed(ctx, tx, es) })
}

func recordMixed(ctx context.Context, tx *sql.Tx, es []*Activity) error {
	for len(es) > 0 {
		n := slices.IndexFunc(es, notPlain)
		if n < 0 {
			n = len(es)
		}
		if n > 0 {
			if err := insertActivities(ctx, tx, es[:n]); err != nil {
				return err
			}
			es = es[n:]
			continue
		}
		if err := recordOther(ctx, tx, es[0]); err != nil {
			return err
		}
		es = es[1:]
	}
	return nil
}

// notPlain reports whether e takes more than its row.
func notPlain(e *Activity) bool {
	event, _, _ := activityEvent(e)
	return event != "" || coalescible(e)
}

func recordOther(ctx context.Context, tx *sql.Tx, e *Activity) error {
	if coalescible(e) {
		_, err := coalesce(ctx, tx, e, DefaultCoalesceWindow)
		return err
	}
	if err := insertActivity(ctx, tx, e, ""); err != nil {
		return err
	}
	return noteActivityEvent(ctx, tx, e)
}

// recordWithEvent inserts e and, in the same transaction, tells channels of
// the event it stands for. While the database is busy or away neither happens,
// for the caller to try again. If only the channels can never be told, the row
// is stored alone.
func (r *ActivityRepo) recordWithEvent(ctx context.Context, e *Activity) error {
	if event, _, _ := activityEvent(e); event == "" {
		return insertActivity(ctx, r.db, e, "")
	}
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := insertActivity(ctx, tx, e, ""); err != nil {
			return err
		}
		return noteActivityEvent(ctx, tx, e)
	})
	if err == nil || !IsRefused(err) {
		return err
	}
	if alone := insertActivity(ctx, r.db, e, ""); alone != nil {
		return alone
	}
	slog.ErrorContext(ctx, "activity.event_lost", "action", e.Action, "target_id", e.TargetID, "target", e.TargetLabel,
		"actor", e.ActorUser, "error", err.Error())
	return nil
}

func inTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// normalizeActivity fills defaults and rejects rows missing required
// fields.
func normalizeActivity(e *Activity) error {
	if e == nil {
		return fmt.Errorf("%w: activities: nil event", ErrRefused)
	}
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	if e.ActorType == "" {
		e.ActorType = ActorTypeSystem
	}
	if e.Outcome == "" {
		e.Outcome = OutcomeSuccess
	}
	if e.Category == "" {
		return fmt.Errorf("%w: activities: category required", ErrRefused)
	}
	if e.Action == "" {
		return fmt.Errorf("%w: activities: action required", ErrRefused)
	}
	if e.ProjectID != nil {
		id := storableText(*e.ProjectID)
		e.ProjectID = &id
	}
	for _, s := range []*string{
		&e.ActorUser, &e.ActorIP, &e.ActorUA, &e.ActorTokenID, &e.Action, &e.TargetType, &e.TargetID,
		&e.TargetLabel, &e.Error, &e.RequestID, &e.SessionID, &e.Meta, &e.FullCommand,
	} {
		*s = storableText(*s)
	}
	if e.ProjectID != nil {
		*e.ProjectID = truncateUTF8(*e.ProjectID, maxActivityID)
	}
	for _, s := range []*string{&e.ActorUser, &e.ActorUA, &e.RequestID, &e.TargetType, &e.TargetID, &e.SessionID} {
		*s = truncateUTF8(*s, maxActivityID)
	}
	return nil
}

// maxActivityID bounds the ids of a row, and what comes from headers of the
// request: an index of PostgreSQL holds 2704 bytes, with two of them in some.
const maxActivityID = 1024

// storableText is s with a mark for what PostgreSQL does not take as text, so
// that no row is lost for it. SQLite takes all, but the log is to be the same.
func storableText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}

// queryRower is the subset of *sql.DB / *sql.Tx insertActivity needs.
type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const (
	activityInsert = `
		INSERT INTO activities (
			at, project_id, actor_type, actor_user, actor_ip, actor_ua,
			actor_token_id, category, action, target_type, target_id,
			target_label, outcome, error, duration_ms, request_id,
			session_id, meta, full_command, coalesce_key
		) VALUES `
	activityRow = `(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
)

// activityValues are the values of activityRow. coalesceKey is "" for rows that
// never coalesce (stored as NULL, so they stay out of the partial
// coalescing index).
func activityValues(e *Activity, coalesceKey string) []any {
	var projectID any
	if e.ProjectID != nil && *e.ProjectID != "" {
		projectID = *e.ProjectID
	}
	var duration any
	if e.DurationMs != nil {
		duration = *e.DurationMs
	}
	return []any{
		e.At.UTC(),
		projectID,
		e.ActorType,
		nullableString(e.ActorUser),
		nullableString(e.ActorIP),
		nullableString(e.ActorUA),
		nullableString(e.ActorTokenID),
		e.Category,
		e.Action,
		nullableString(e.TargetType),
		nullableString(e.TargetID),
		nullableString(e.TargetLabel),
		e.Outcome,
		nullableString(e.Error),
		duration,
		nullableString(e.RequestID),
		nullableString(e.SessionID),
		nullableString(e.Meta),
		nullableString(e.FullCommand),
		nullableString(coalesceKey),
	}
}

// insertActivity writes e as a new row and sets its id.
func insertActivity(ctx context.Context, x queryRower, e *Activity, coalesceKey string) error {
	// RETURNING (SQLite 3.35+, PostgreSQL) rather than LastInsertId,
	// which the pgx driver does not support.
	if err := x.QueryRowContext(ctx, activityInsert+activityRow+` RETURNING id`, activityValues(e, coalesceKey)...).Scan(&e.ID); err != nil {
		return err
	}
	if e.Count == 0 {
		e.Count = 1
	}
	return nil
}

// insertActivities writes es as new rows with ids in their order, which it does
// not set.
func insertActivities(ctx context.Context, x interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, es []*Activity) error {
	var args []any
	for _, e := range es {
		args = append(args, activityValues(e, "")...)
	}
	_, err := x.ExecContext(ctx, activityInsert+strings.Repeat(`, `+activityRow, len(es))[2:], args...)
	return err
}

// Complete writes the outcome, the meta and the duration of a row whose event went on
// after it was recorded.
func (r *ActivityRepo) Complete(ctx context.Context, id int64, outcome, meta string, duration time.Duration) error {
	res, err := r.db.ExecContext(ctx, `UPDATE activities SET outcome = ?, meta = ?, duration_ms = ? WHERE id = ?`,
		outcome, storableText(meta), duration.Milliseconds(), id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// ActivityFilter bounds a List query. Zero values mean "no filter on
// that dimension". ProjectID has three states: nil (no project filter),
// pointer to "" (only global events, project_id IS NULL), pointer to a
// specific id (that project; optionally merge global via IncludeGlobal).
type ActivityFilter struct {
	ProjectID     *string
	IncludeGlobal bool // when ProjectID is set, also include project_id IS NULL rows
	// GlobalActor, when set with IncludeGlobal, limits the merged
	// project_id IS NULL rows to those of this actor_user: the global
	// rows a caller who may not read the whole global log sees.
	GlobalActor string
	Categories  []string
	Actions     []string
	// NotActions leaves these actions out.
	NotActions []string
	// Unrepeated leaves out reads that may share a row (coalescibleActions).
	Unrepeated bool
	// ActorTypes keeps only rows of these actors: "user" and "api_token" are
	// people, "agent" is a link, "system" the server, "anonymous" before a
	// login. Empty keeps all. The activities page groups them into users,
	// agents and system; add a new type there too.
	ActorTypes []string
	ActorUser  string
	// ActorUserID also matches: the id of the user called ActorUser.
	ActorUserID string
	Outcome     string
	SessionID   string
	// ActorTokenID is the id of the personal access token used.
	ActorTokenID string
	TargetType   string
	TargetID     string
	Search       string // full-text (FTS5) match against action / target_label / meta
	// FullCommands: the caller may see complete commands. Without it the rows
	// lack them, and Search does not find what is only there.
	FullCommands bool
	// Viewer is the id of the user who asks: what they did themselves is there
	// also when they do not reach the host.
	Viewer string
	From   time.Time
	To     time.Time
	Limit  int
	Cursor string // opaque keyset cursor from a prior page
}

// DefaultActivityListLimit is applied when Filter.Limit <= 0.
const DefaultActivityListLimit = 50

// MaxActivityListLimit caps runaway requests at the handler boundary.
const MaxActivityListLimit = 200

// selectActivity reads what scanActivity takes, with complete commands or a
// mark that there is one.
func selectActivity(fullCommands bool) string {
	command := `NULL`
	if fullCommands {
		command = `full_command`
	}
	return `
		SELECT id, at, project_id, actor_type, actor_user, actor_ip,
		       actor_ua, actor_token_id, category, action, target_type,
		       target_id, target_label, outcome, error, duration_ms,
		       request_id, session_id, meta, count, last_at,
		       ` + command + `, full_command IS NOT NULL
		  FROM activities`
}

// ByIDs returns the rows that are still there of ids, in no order.
func (r *ActivityRepo) ByIDs(ctx context.Context, ids []int64, fullCommands bool) ([]*Activity, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	q := selectActivity(fullCommands) + ` WHERE id IN (` + placeholders(len(ids)) + `)`
	return queryRows(ctx, r.db, q, args, len(ids), scanActivity)
}

// List returns a page of activities matching the filter, newest first, those
// about hosts in reach (see Viewer), plus an opaque cursor that the caller can pass back to fetch the next
// page. When there are no more rows the returned cursor is "".
func (r *ActivityRepo) List(ctx context.Context, reach HostReach, f ActivityFilter) ([]*Activity, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultActivityListLimit
	}
	if limit > MaxActivityListLimit {
		limit = MaxActivityListLimit
	}

	q := selectActivity(f.FullCommands)
	where, args := activityWhere(reach, f, r.dialect)

	// Keyset cursor: (at DESC, id DESC). The cursor encodes the last row
	// returned; WHERE (at, id) < (cursor.at, cursor.id) in the reverse
	// ordering is "strictly older than cursor".
	if f.Cursor != "" {
		cursorAt, cursorID, err := activityPlace(f.Cursor)
		if err != nil {
			return nil, "", err
		}
		// The implied leading comparison lets an index seek, as in afterKeyID.
		where = append(where, `at <= ? AND (at < ? OR (at = ? AND id < ?))`)
		args = append(args, cursorAt, cursorAt, cursorAt, cursorID)
	}

	q = appendWhere(q, where)
	q += ` ORDER BY at DESC, id DESC LIMIT ?`
	args = append(args, limit+1) // over-fetch one to detect "more"

	rows, err := r.db.QueryContext(ctx, q, activityArgs(f, r.dialect, args)...)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = rows.Close() }()

	out := make([]*Activity, 0, limit)
	for rows.Next() {
		a, err := scanActivity(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	var cursor string
	if len(out) > limit {
		last := out[limit-1]
		cursor = encodeCursor(last.key()...)
		out = out[:limit]
	}
	return out, cursor, nil
}

// DeleteOlderThan removes every activity row with at < cutoff and
// returns the number of rows deleted. Used by the retention reaper
// to keep the audit log bounded when admins configure a non-zero
// retention window. An edition can keep some (EditionSchema.KeepActivity).
func (r *ActivityRepo) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	//nolint:gosec // G202: from the program
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM activities WHERE at < ?`+notKept(), cutoff.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ActivityCountCap bounds Count: counting stops after this many rows so
// a header total never scans the whole log. A capped count is shown as
// "10,000+".
const ActivityCountCap = 10000

// Count returns the number of matching rows, ignoring Limit/Cursor, up
// to ActivityCountCap. capped is true when more rows match than the
// cap; n is then ActivityCountCap. Useful for the header count; callers
// may skip it on hot paths.
func (r *ActivityRepo) Count(ctx context.Context, reach HostReach, f ActivityFilter) (n int64, capped bool, err error) {
	f.Cursor = ""
	where, args := activityWhere(reach, f, r.dialect)
	q := appendWhere(`SELECT 1 FROM activities`, where) + ` LIMIT ?`
	args = append(args, ActivityCountCap+1)
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM (`+q+`)`, activityArgs(f, r.dialect, args)...).Scan(&n); err != nil {
		return 0, false, err
	}
	if n > ActivityCountCap {
		return ActivityCountCap, true, nil
	}
	return n, false, nil
}

func scanActivity(row rowScanner) (*Activity, error) {
	var (
		a            Activity
		projectID    sql.NullString
		actorUser    sql.NullString
		actorIP      sql.NullString
		actorUA      sql.NullString
		actorTokenID sql.NullString
		targetType   sql.NullString
		targetID     sql.NullString
		targetLabel  sql.NullString
		errStr       sql.NullString
		duration     sql.NullInt64
		requestID    sql.NullString
		sessionID    sql.NullString
		meta         sql.NullString
		lastAt       sql.NullTime
		command      sql.NullString
		hasCommand   bool
	)
	if err := row.Scan(
		&a.ID, &a.At, &projectID, &a.ActorType, &actorUser, &actorIP,
		&actorUA, &actorTokenID, &a.Category, &a.Action, &targetType,
		&targetID, &targetLabel, &a.Outcome, &errStr, &duration,
		&requestID, &sessionID, &meta, &a.Count, &lastAt, &command, &hasCommand,
	); err != nil {
		return nil, err
	}
	if projectID.Valid {
		v := projectID.String
		a.ProjectID = &v
	}
	a.ActorUser = actorUser.String
	a.ActorIP = actorIP.String
	a.ActorUA = actorUA.String
	a.ActorTokenID = actorTokenID.String
	a.TargetType = targetType.String
	a.TargetID = targetID.String
	a.TargetLabel = targetLabel.String
	a.Error = errStr.String
	if duration.Valid {
		v := duration.Int64
		a.DurationMs = &v
	}
	a.RequestID = requestID.String
	a.SessionID = sessionID.String
	a.Meta = meta.String
	a.FullCommand, a.FullCommandHidden = command.String, hasCommand && !command.Valid
	a.LastAt = a.At
	if lastAt.Valid && lastAt.Time.After(a.At) {
		a.LastAt = lastAt.Time
	}
	return &a, nil
}

func (a *Activity) key() []string { return []string{timeKey(a.At), intKey(a.ID)} }

// activityPlace is the key in a cursor.
func activityPlace(cursor string) (at time.Time, id int64, err error) {
	key, err := decodeCursor(cursor, 2)
	if err != nil {
		return at, 0, err
	}
	if at, err = keyTime(key[0]); err != nil {
		return at, 0, err
	}
	id, err = keyInt(key[1])
	return at, id, err
}

// appendWhere glues optional predicates onto a base query. Kept tiny
// rather than pulling in a query-builder dependency — the set of queries
// that need it is small and well-known.
func appendWhere(q string, clauses []string) string {
	if len(clauses) == 0 {
		return q
	}
	var out strings.Builder
	out.WriteString(q + ` WHERE `)
	for i, c := range clauses {
		if i > 0 {
			out.WriteString(` AND `)
		}
		out.WriteString(c)
	}
	return out.String()
}
