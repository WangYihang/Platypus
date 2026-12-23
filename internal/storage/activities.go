package storage

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"
)

// Activity is one row in the unified activities log. Every meaningful
// action in the system — user, admin, agent, server — writes exactly one
// of these. Common fields are promoted to columns so they can participate
// in indexes and filters; anything that varies per action lives in the
// Meta JSON blob.
//
// ProjectID is a pointer because many events (user.login,
// project.create, server.start) happen outside any project scope. A nil
// pointer means "global event"; the repo writes SQL NULL for it.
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

// ActivityCategory enumerates the common categories; free-form strings
// are accepted at write time, but clients should prefer these values.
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

// recordWithEvent inserts e and, in the same transaction, tells channels of
// the event it stands for. The row must not depend on them: when they
// cannot be told, it is stored alone.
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
	if err == nil {
		return nil
	}
	slog.WarnContext(ctx, "channels not told of an event", slog.String("action", e.Action), slog.String("error", err.Error()))
	// The time of ctx may be used up.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return insertActivity(ctx, r.db, e, "")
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
		return errors.New("activities: nil event")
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
		return errors.New("activities: category required")
	}
	if e.Action == "" {
		return errors.New("activities: action required")
	}
	return nil
}

// queryRower is the subset of *sql.DB / *sql.Tx insertActivity needs.
type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// insertActivity writes e as a new row. coalesceKey is "" for rows that
// never coalesce (stored as NULL, so they stay out of the partial
// coalescing index).
func insertActivity(ctx context.Context, x queryRower, e *Activity, coalesceKey string) error {
	var projectID any
	if e.ProjectID != nil && *e.ProjectID != "" {
		projectID = *e.ProjectID
	}
	var duration any
	if e.DurationMs != nil {
		duration = *e.DurationMs
	}

	// RETURNING (SQLite 3.35+, PostgreSQL) rather than LastInsertId,
	// which the pgx driver does not support.
	err := x.QueryRowContext(ctx, `
		INSERT INTO activities (
			at, project_id, actor_type, actor_user, actor_ip, actor_ua,
			actor_token_id, category, action, target_type, target_id,
			target_label, outcome, error, duration_ms, request_id,
			session_id, meta, coalesce_key
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`,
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
		nullableString(coalesceKey),
	).Scan(&e.ID)
	if err != nil {
		return err
	}
	if e.Count == 0 {
		e.Count = 1
	}
	return nil
}

// Complete writes the outcome, the meta and the duration of a row whose event went on
// after it was recorded.
func (r *ActivityRepo) Complete(ctx context.Context, id int64, outcome, meta string, duration time.Duration) error {
	res, err := r.db.ExecContext(ctx, `UPDATE activities SET outcome = ?, meta = ?, duration_ms = ? WHERE id = ?`,
		outcome, meta, duration.Milliseconds(), id)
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
	// ActorTypes narrows by the originating principal class:
	// "user"/"api_token" → human-driven, "agent" → link lifecycle
	// emitted by an agent, "system" → server-side background work,
	// "anonymous" → pre-auth events. Empty slice means no filter.
	// The dimension is what powers the "Users / Agents / System"
	// segment on the activities page — keep that mapping in sync
	// when introducing a new actor type.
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
	From         time.Time
	To           time.Time
	Limit        int
	Cursor       string // opaque keyset cursor from a prior page
}

// DefaultActivityListLimit is applied when Filter.Limit <= 0.
const DefaultActivityListLimit = 50

// MaxActivityListLimit caps runaway requests at the handler boundary.
const MaxActivityListLimit = 200

// List returns a page of activities matching the filter, newest first,
// plus an opaque cursor that the caller can pass back to fetch the next
// page. When there are no more rows the returned cursor is "".
func (r *ActivityRepo) List(ctx context.Context, f ActivityFilter) ([]*Activity, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultActivityListLimit
	}
	if limit > MaxActivityListLimit {
		limit = MaxActivityListLimit
	}

	q := `
		SELECT id, at, project_id, actor_type, actor_user, actor_ip,
		       actor_ua, actor_token_id, category, action, target_type,
		       target_id, target_label, outcome, error, duration_ms,
		       request_id, session_id, meta, count, last_at
		  FROM activities`
	where, args := activityWhere(f, r.dialect)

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

	rows, err := r.db.QueryContext(ctx, q, args...)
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
// retention window.
func (r *ActivityRepo) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM activities WHERE at < ?`, cutoff.UTC())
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
func (r *ActivityRepo) Count(ctx context.Context, f ActivityFilter) (n int64, capped bool, err error) {
	f.Cursor = ""
	where, args := activityWhere(f, r.dialect)
	q := appendWhere(`SELECT 1 FROM activities`, where) + ` LIMIT ?`
	args = append(args, ActivityCountCap+1)
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM (`+q+`)`, args...).Scan(&n); err != nil {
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
	)
	if err := row.Scan(
		&a.ID, &a.At, &projectID, &a.ActorType, &actorUser, &actorIP,
		&actorUA, &actorTokenID, &a.Category, &a.Action, &targetType,
		&targetID, &targetLabel, &a.Outcome, &errStr, &duration,
		&requestID, &sessionID, &meta, &a.Count, &lastAt,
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
	out := q + ` WHERE `
	for i, c := range clauses {
		if i > 0 {
			out += ` AND `
		}
		out += c
	}
	return out
}
