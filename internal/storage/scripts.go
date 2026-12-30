package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// Why a run that was due was left out (Script.Skipped).
const (
	// ScriptSkippedOverlap: hosts of the run before were not finished.
	ScriptSkippedOverlap = "overlap"
	// ScriptSkippedLate: the server came back too late.
	ScriptSkippedLate = "late"
	// ScriptSkippedNoHosts: no host was in scope.
	ScriptSkippedNoHosts = "no_hosts"
	// ScriptSkippedError: it could not be started.
	ScriptSkippedError = "error"
)

var (
	ErrTooManyScripts = errors.New("scripts: the project has too many")
	// ErrScriptChanged: somebody saved the script since it was read.
	ErrScriptChanged = errors.New("scripts: changed meanwhile")
)

// Script is a row of scripts. Times are Unix milliseconds, 0 when unset.
type Script struct {
	ID        string
	ProjectID string
	Name      string
	// Text is sealed at rest. Unreadable: this server's key cannot open it.
	Text        string
	Unreadable  bool
	Interpreter string
	TimeoutSec  int64
	Scope       AlertScope
	Schedule    Schedule
	NextRunAt   int64
	// NewHosts: it runs once on each host that comes from now on.
	NewHosts bool
	// StoppedAt is when it stopped to run by itself, because UpdatedBy may no
	// longer run commands.
	StoppedAt int64
	// Skipped is why the run due at SkippedAt was left out.
	Skipped   string
	SkippedAt int64
	// Revision goes up with every save.
	Revision  int64
	CreatedBy string
	CreatedAt int64
	// UpdatedBy saved it last, TokenID is the access token they used. The
	// schedule runs with their right.
	UpdatedBy string
	TokenID   string
	UpdatedAt int64
}

// ScriptsRepo stores scripts. Their runs are bulk tasks.
type ScriptsRepo struct{ db *Pool }

func (db *DB) Scripts() *ScriptsRepo { return &ScriptsRepo{db: db.Pool} }

const scriptCols = `id, project_id, name, body, interpreter, timeout_sec, scope, schedule, next_run_at, new_hosts, stopped_at, skipped, skipped_at,
	revision, created_by, created_at, updated_by, token_id, updated_at`

func scanScript(s rowScanner) (*Script, error) {
	v := &Script{}
	var body, scope, schedule string
	if err := s.Scan(&v.ID, &v.ProjectID, &v.Name, &body, &v.Interpreter, &v.TimeoutSec, &scope, &schedule, &v.NextRunAt, &v.NewHosts, &v.StoppedAt, &v.Skipped, &v.SkippedAt,
		&v.Revision, &v.CreatedBy, &v.CreatedAt, &v.UpdatedBy, &v.TokenID, &v.UpdatedAt); err != nil {
		return nil, err
	}
	// One that cannot be opened must not hide the script.
	var err error
	v.Text, err = openText(body)
	v.Unreadable = err != nil
	err = json.Unmarshal([]byte(scope), &v.Scope)
	if schedule != "" {
		err = errors.Join(err, json.Unmarshal([]byte(schedule), &v.Schedule))
	}
	return v, err
}

// columns are the text, the scope and the schedule as they are stored.
func (s *Script) columns() (body, scope, schedule string, err error) {
	if body, err = sealText(s.Text); err != nil {
		return
	}
	raw, err := json.Marshal(s.Scope)
	if err != nil {
		return
	}
	schedule, err = s.Schedule.column()
	return body, string(raw), schedule, err
}

// Create stores a new script of s.UpdatedBy, unless the project has limit of
// them.
func (r *ScriptsRepo) Create(ctx context.Context, s *Script, limit int, now time.Time) error {
	body, scope, schedule, err := s.columns()
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	s.ID, s.Revision, s.CreatedBy, s.CreatedAt, s.UpdatedAt = id.String(), 1, s.UpdatedBy, now.UnixMilli(), now.UnixMilli()
	return r.saveTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO scripts (id, project_id, name, body, interpreter, timeout_sec, scope, schedule, next_run_at, new_hosts,
			created_by, created_at, updated_by, token_id, updated_at)
		SELECT ?, id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM projects WHERE id = ? AND (SELECT COUNT(*) FROM scripts WHERE project_id = ?) < ?`,
			s.ID, s.Name, body, s.Interpreter, s.TimeoutSec, scope, schedule, s.NextRunAt, boolInt(s.NewHosts),
			s.CreatedBy, s.CreatedAt, s.UpdatedBy, s.TokenID, s.UpdatedAt, s.ProjectID, s.ProjectID, limit)
		if err := changedOne(res, err, "create", ErrTooManyScripts); err != nil {
			return err
		}
		return notNewHosts(ctx, tx, presentHosts, s.ID)
	})
}

// presentHosts, for notNewHosts, are the hosts that are there when script ?
// begins to run on new ones.
const presentHosts = `s.id = ? AND h.approval_status = 'approved'`

// saveTx stores what somebody saved.
func (r *ScriptsRepo) saveTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return fmt.Errorf("scripts: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Update stores s over revision s.Revision, and is ErrScriptChanged when that
// is not the present one. The next run keeps its time while the schedule does,
// as the leader may have moved it since s was read; one that had stopped
// starts again.
func (r *ScriptsRepo) Update(ctx context.Context, s *Script, now time.Time) error {
	body, scope, schedule, err := s.columns()
	if err != nil {
		return err
	}
	s.UpdatedAt = now.UnixMilli()
	err = r.saveTx(ctx, func(tx *sql.Tx) error {
		// The hosts that came while it did not run on new ones are not new.
		var had bool
		if err := tx.QueryRowContext(ctx, `SELECT new_hosts FROM scripts WHERE id = ?`, s.ID).Scan(&had); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("scripts: update: %w", err)
		}
		res, err := tx.ExecContext(ctx, `UPDATE scripts SET name = ?, body = ?, interpreter = ?, timeout_sec = ?, scope = ?,
			next_run_at = CASE WHEN schedule = ? AND stopped_at = 0 THEN next_run_at ELSE CAST(? AS BIGINT) END,
			schedule = ?, new_hosts = ?, stopped_at = 0, skipped = '', skipped_at = 0, revision = revision + 1, updated_by = ?, token_id = ?, updated_at = ?
		WHERE id = ? AND revision = ?`,
			s.Name, body, s.Interpreter, s.TimeoutSec, scope, schedule, s.NextRunAt, schedule, boolInt(s.NewHosts), s.UpdatedBy, s.TokenID, s.UpdatedAt, s.ID, s.Revision)
		if err := changedOne(res, err, "update", ErrScriptChanged); err != nil || had {
			return err
		}
		return notNewHosts(ctx, tx, presentHosts, s.ID)
	})
	if err != nil {
		return err
	}
	s.Revision++
	s.StoppedAt, s.Skipped, s.SkippedAt = 0, "", 0
	return nil
}

// changedOne is none when a statement changed no row.
func changedOne(res sql.Result, err error, what string, none error) error {
	if err != nil {
		return fmt.Errorf("scripts: %s: %w", what, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, none)
	}
	return nil
}

// Get returns a script, or ErrNotFound.
func (r *ScriptsRepo) Get(ctx context.Context, id string) (*Script, error) {
	s, err := scanScript(r.db.QueryRowContext(ctx, `SELECT `+scriptCols+` FROM scripts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scripts: get: %w", err)
	}
	return s, nil
}

// List returns one page of the project's scripts, the oldest first.
func (r *ScriptsRepo) List(ctx context.Context, projectID string, page PageOpts) ([]*Script, string, error) {
	by := listOrder{name: "created", expr: "created_at", parse: anyKey(keyInt)}
	return childPage(ctx, r.db, `SELECT `+scriptCols+` FROM scripts WHERE project_id = ?`, projectID, by, page, scanScript,
		func(s *Script) []string { return by.cursor(intKey(s.CreatedAt), s.ID) })
}

// Delete removes a script. Its runs stay.
func (r *ScriptsRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM scripts WHERE id = ?`, id)
	return changedOne(res, err, "delete", ErrNotFound)
}

// Due are the scripts whose time has come, of every project.
func (r *ScriptsRepo) Due(ctx context.Context, now time.Time) ([]*Script, error) {
	due, _, err := queryPage(ctx, r.db, `SELECT `+scriptCols+` FROM scripts WHERE next_run_at > 0 AND next_run_at <= ? ORDER BY next_run_at, id`,
		[]any{now.UnixMilli()}, MaxPageLimit, scanScript, func(*Script) []string { return nil })
	if err != nil {
		return nil, fmt.Errorf("scripts: due: %w", err)
	}
	return due, nil
}

// Advance moves the next run of s, which is due, to next. It reports false when
// another server did, or the script was saved since s was read. Whoever it
// reports true to starts the run: a crash in between loses it, and none
// starts twice.
func (r *ScriptsRepo) Advance(ctx context.Context, s *Script, next time.Time) (bool, error) {
	err := r.onSchedule(ctx, s, `next_run_at = ?, skipped = '', skipped_at = 0`, []any{next.UnixMilli()}, ` AND next_run_at = ?`, s.NextRunAt)
	return err == nil, notFoundIsNil(err)
}

// Skip notes that the run of s that was due at was left out.
func (r *ScriptsRepo) Skip(ctx context.Context, s *Script, why string, at int64) error {
	return notFoundIsNil(r.onSchedule(ctx, s, `skipped = ?, skipped_at = ?`, []any{why, at}, ``))
}

// Stop ends that s runs by itself until somebody saves the script.
func (r *ScriptsRepo) Stop(ctx context.Context, s *Script, now time.Time) error {
	return notFoundIsNil(r.onSchedule(ctx, s, `next_run_at = 0, stopped_at = ?`, []any{now.UnixMilli()}, ``))
}

// onSchedule changes s while it has the revision that was read, else it is
// ErrNotFound.
func (r *ScriptsRepo) onSchedule(ctx context.Context, s *Script, set string, args []any, and string, more ...any) error {
	res, err := r.db.ExecContext(ctx, `UPDATE scripts SET `+set+` WHERE id = ? AND revision = ?`+and, append(append(args, s.ID, s.Revision), more...)...) //nolint:gosec // G202: constant fragments
	return changedOne(res, err, "schedule", ErrNotFound)
}

func notFoundIsNil(err error) error {
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// ScriptHost is a host that a script may run on.
type ScriptHost struct {
	ID, AgentID, Name, OS string
	// AgentSupport is as in Host.
	AgentSupport *plugincompat.Advertisement
}

// Hosts are the project's approved hosts in reach and in scope by name, or with
// agents those of them that are in the project, whatever the scope.
func (r *ScriptsRepo) Hosts(ctx context.Context, reach HostReach, projectID string, scope AlertScope, agents []string) ([]ScriptHost, error) {
	q, args := scope.within(reach)
	if agents != nil {
		in, ids := inList(agents)
		reached, reachArgs := reach.ofHosts()
		q, args = ` AND agent_id IN (`+in+`)`+reached, append(ids, reachArgs...)
	}
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT id, agent_id, `+hostNameExpr+` AS name, os, agent_support`+inAlertScope+q+` ORDER BY name, id`, append([]any{projectID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("scripts: hosts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ScriptHost
	for rows.Next() {
		var h ScriptHost
		var support sql.NullString
		if err := rows.Scan(&h.ID, &h.AgentID, &h.Name, &h.OS, &support); err != nil {
			return nil, err
		}
		if h.AgentSupport, err = decodeAgentSupport(support); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
