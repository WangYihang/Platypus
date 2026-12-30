package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
)

// States of a host in a bulk task. A host leaves BulkQueued
// through one claim and never goes back.
const (
	BulkQueued    = "queued"
	BulkRunning   = "running"
	BulkSucceeded = "succeeded"
	BulkFailed    = "failed"
	// BulkOffline: the agent was not connected; nothing was sent.
	BulkOffline = "offline"
	// BulkCancelled: nothing was sent, and nothing will be.
	BulkCancelled = "cancelled"
	// BulkUnknown: the request may have reached the agent, and what
	// became of it is not known.
	BulkUnknown = "unknown"
)

// BulkStates lists every state of a host in a bulk task.
var BulkStates = []string{BulkQueued, BulkRunning, BulkSucceeded, BulkFailed, BulkOffline, BulkCancelled, BulkUnknown}

// activeBulkStates is the SQL list of the states of unfinished work. It
// matches the partial index idx_bulk_task_hosts_active.
const activeBulkStates = `'queued', 'running'`

// BulkCodeBusy is the code of a host whose agent had unfinished work in
// another task of an exclusive kind.
const BulkCodeBusy = "busy"

const (
	// BulkCodeNotSent: it failed before anything was sent.
	BulkCodeNotSent = "not_sent"
	// BulkCodeCancelled: a person cancelled it.
	BulkCodeCancelled = "cancelled"
	// BulkCodeLookOnly: the host is set to look only, so nothing runs there.
	// The agent uses the same word (internal/agent/lookonly, RefuseCode).
	BulkCodeLookOnly = "host_look_only"
)

var (
	// ErrBulkTaskSealed: a stored request cannot be opened with the
	// server's key-encryption key.
	ErrBulkTaskSealed = errors.New("bulk_tasks: the stored request cannot be opened with this server's key")
	// ErrBulkTaskExists: there is a task with this id.
	ErrBulkTaskExists = errors.New("bulk_tasks: the id is taken")
	// ErrBulkTaskRetrying: a retry of the same task is still running.
	ErrBulkTaskRetrying = errors.New("bulk_tasks: a retry of this task is still running")
	// ErrBulkTaskRetried: the task was retried before, and may be only once.
	ErrBulkTaskRetried = errors.New("bulk_tasks: this task was retried already")
)

// BulkTask is one bulk operation on many hosts (bulk_tasks). Times are
// Unix milliseconds, 0 when unset.
type BulkTask struct {
	ID        string
	ProjectID string
	// Kind names the operation, such as "exec".
	Kind string
	// Title is one line saying what the task does. Sealed at rest, as
	// Request is; "" when it cannot be opened.
	Title string
	// Request is the operation's request as JSON, without its secrets.
	// Only Get fills it.
	Request string
	// BuildKey is the object holding what the task brings to the hosts: a
	// plugin build, or a file.
	BuildKey       string
	Selector       string
	MaxConcurrency int
	// Exclusive, when set, is why a host with unfinished work in another
	// task of this kind may not run (that task's id is added): Create
	// stores such a host as failed, code BulkCodeBusy. Not stored.
	Exclusive string
	// RetryOnce refuses a second retry of RetryOf, also after the first ended.
	RetryOnce bool
	// OneWaiting refuses the task, which has one host, while another of its kind
	// and title waits for that host: BulkTaskWaitsError. Not stored.
	OneWaiting bool
	// StopAfter, unless it is 0, cancels the queued hosts once that many
	// failed or are unknown.
	StopAfter int
	// ScriptID is the script it runs, Scheduled whether its schedule began it.
	ScriptID  string
	Scheduled bool
	// NewHosts: it runs the script on hosts because they are new.
	NewHosts bool
	// RetryOf is the task this one repeats for some of its hosts.
	RetryOf   string
	CreatedBy string
	// HostUser is the user of the hosts that it runs as, "" for that of the
	// agent.
	HostUser string
	// TokenID is the personal access token it was created with.
	TokenID     string
	CreatedAt   int64
	CancelledAt int64
	CancelledBy string
	FinishedAt  int64
	// Counts is the number of hosts in each state, Codes that of each
	// code (absent: none). Get and List fill them. Hostname is that of the
	// only host in reach, "" if there are more, and Progress its result if it
	// runs or was cancelled.
	Hostname string
	Progress string
	Counts   map[string]int
	Codes    map[string]int
}

// Hosts is the number of hosts of the task.
func (t *BulkTask) Hosts() int {
	n := 0
	for _, k := range t.Counts {
		n += k
	}
	return n
}

// BulkTaskHost is one host of a bulk task (bulk_task_hosts).
type BulkTaskHost struct {
	TaskID   string
	Seq      int
	HostID   string
	AgentID  string
	Hostname string
	State    string
	// Code refines State for programs, such as "exit_nonzero"; Error is
	// for people.
	Code  string
	Error string
	// Result is the operation's answer as JSON, or how far it got while
	// the host is running.
	Result string
	// Runner is the server process that claimed the host.
	Runner     string
	DeadlineAt int64
	StartedAt  int64
	FinishedAt int64
}

// BulkTasksRepo is the bulk task repository.
type BulkTasksRepo struct{ db *Pool }

// BulkTasks returns the bulk task repository.
func (db *DB) BulkTasks() *BulkTasksRepo { return &BulkTasksRepo{db: db.Pool} }

// Create stores t with its hosts in that order: queued, or as State says for
// one that will not run. It sets t.FinishedAt if none is left to run. secrets
// is what the task needs and must never show; it is dropped at the end. A
// retry while another of the same task runs is ErrBulkTaskRetrying, a second one
// with RetryOnce ErrBulkTaskRetried, a run on new
// hosts of which one is not ErrHostNotNew, an id that is taken ErrBulkTaskExists.
func (r *BulkTasksRepo) Create(ctx context.Context, t *BulkTask, secrets string, hosts []*BulkTaskHost) error {
	sealed := [3]string{t.Title, t.Request, secrets}
	for i, text := range sealed {
		var err error
		if sealed[i], err = sealText(text); err != nil {
			return err
		}
	}
	finished := false
	err := r.inTx(ctx, "create", func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		if err := errors.Join(checkOneRetry(ctx, tx, t), checkOneWaiting(ctx, tx, t, hosts)); err != nil {
			return err
		}
		if err := skipBusyHosts(ctx, tx, t, hosts); err != nil {
			return err
		}
		if err := insertBulkTask(ctx, tx, t, sealed); err != nil {
			return err
		}
		if err := insertBulkHosts(ctx, tx, t, hosts); err != nil {
			return err
		}
		var err error
		finished, err = finishBulkTask(ctx, tx, t.ID, time.UnixMilli(t.CreatedAt))
		return err
	})
	if finished && err == nil {
		t.FinishedAt = t.CreatedAt
	}
	return err
}

// checkOneRetry refuses a second retry of a task while one runs, or at all.
func checkOneRetry(ctx context.Context, tx *sql.Tx, t *BulkTask) error {
	if t.RetryOf == "" {
		return nil
	}
	var retries, busy int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) - COUNT(finished_at) FROM bulk_tasks
		WHERE retry_of = ?`, t.RetryOf).Scan(&retries, &busy); err != nil {
		return err
	}
	if t.RetryOnce && retries > 0 {
		return ErrBulkTaskRetried
	}
	if busy > 0 {
		return ErrBulkTaskRetrying
	}
	return nil
}

// insertBulkTask stores t with its title, request and secrets as sealed.
func insertBulkTask(ctx context.Context, tx *sql.Tx, t *BulkTask, sealed [3]string) error {
	n, err := execCount(ctx, tx, `INSERT INTO bulk_tasks
		(id, project_id, kind, title, request, secrets, build_key, selector, max_concurrency, retry_of, created_by, token_id, created_at,
			script_id, scheduled, stop_after, new_hosts, host_user)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		t.ID, t.ProjectID, t.Kind, sealed[0], sealed[1], sealed[2], t.BuildKey, t.Selector, t.MaxConcurrency,
		t.RetryOf, t.CreatedBy, t.TokenID, t.CreatedAt, t.ScriptID, boolInt(t.Scheduled), t.StopAfter, boolInt(t.NewHosts), t.HostUser)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrBulkTaskExists
	}
	return nil
}

func insertBulkHosts(ctx context.Context, tx *sql.Tx, t *BulkTask, hosts []*BulkTaskHost) error {
	rows := make([][]any, len(hosts))
	for i, h := range hosts {
		var ended *int64
		if h.State == "" {
			h.State = BulkQueued
		} else {
			h.FinishedAt, ended = t.CreatedAt, &t.CreatedAt
		}
		rows[i] = []any{t.ID, i, h.HostID, h.AgentID, h.Hostname, h.State, h.Code, h.Error, ended}
	}
	_, err := insertRows(ctx, tx, "bulk_task_hosts", "task_id, seq, host_id, agent_id, hostname, state, code, error, finished_at", "", rows)
	if err != nil {
		return err
	}
	return takeNewHosts(ctx, tx, t, hosts)
}

// RetriedAs is the newest retry of t, "" if there is none.
func (r *BulkTasksRepo) RetriedAs(ctx context.Context, t *BulkTask) (string, error) {
	var id string
	// The time is for the index; the clocks of two servers may differ a little.
	err := r.db.QueryRowContext(ctx, `SELECT id FROM bulk_tasks WHERE project_id = ? AND created_at >= ? AND retry_of = ?
		ORDER BY created_at DESC LIMIT 1`, t.ProjectID, t.CreatedAt-time.Hour.Milliseconds(), t.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// skipBusyHosts fails the hosts whose agent has unfinished work in
// another task of t's kind, if t is exclusive. Write transactions are serialised, so of two tasks created at
// once the second sees the first.
func skipBusyHosts(ctx context.Context, tx *sql.Tx, t *BulkTask, hosts []*BulkTaskHost) error {
	if t.Exclusive == "" {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT h.agent_id, h.task_id FROM bulk_task_hosts h
		JOIN bulk_tasks t ON t.id = h.task_id
		WHERE h.state IN (`+activeBulkStates+`) AND t.kind = ?`, t.Kind)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	busy := map[string]string{}
	for rows.Next() {
		var agent, task string
		if err := rows.Scan(&agent, &task); err != nil {
			return err
		}
		busy[agent] = task
	}
	for _, h := range hosts {
		if task := busy[h.AgentID]; task != "" && h.State == "" {
			h.State, h.Code, h.Error = BulkFailed, BulkCodeBusy, t.Exclusive+" "+task
		}
	}
	return rows.Err()
}

const bulkTaskCols = `id, project_id, kind, title, build_key, selector, max_concurrency, retry_of, created_by, token_id,
	created_at, COALESCE(cancelled_at, 0), cancelled_by, COALESCE(finished_at, 0), script_id, scheduled, stop_after, new_hosts, host_user`

// scanBulkTask reads bulkTaskCols, then extra.
func scanBulkTask(s rowScanner, extra ...any) (*BulkTask, error) {
	t := &BulkTask{Counts: map[string]int{}, Codes: map[string]int{}}
	var title string
	if err := s.Scan(append([]any{
		&t.ID, &t.ProjectID, &t.Kind, &title, &t.BuildKey, &t.Selector, &t.MaxConcurrency, &t.RetryOf,
		&t.CreatedBy, &t.TokenID, &t.CreatedAt, &t.CancelledAt, &t.CancelledBy, &t.FinishedAt,
		&t.ScriptID, &t.Scheduled, &t.StopAfter, &t.NewHosts, &t.HostUser,
	}, extra...)...); err != nil {
		return nil, err
	}
	// A title that cannot be opened must not hide the task.
	t.Title, _ = openText(title)
	return t, nil
}

// bulkHostsIn is the condition that keeps the rows of table, a name of
// bulk_task_hosts, about a host in reach.
func bulkHostsIn(reach HostReach, table string) (string, []any) {
	return reach.where("(SELECT b.project_id FROM bulk_tasks b WHERE b.id = "+table+".task_id)", table+".host_id")
}

// bulkTasksIn is the condition that keeps the rows of table, a name of
// bulk_tasks, with a host in reach, of which one is not done if active.
func bulkTasksIn(reach HostReach, table string, active bool) (string, []any) {
	if !reach.Limited() {
		if active {
			return " AND " + table + ".finished_at IS NULL", nil
		}
		return "", nil
	}
	seen, args := bulkHostsIn(reach, "seen")
	if active {
		seen += " AND seen.state IN (" + activeBulkStates + ")"
	}
	return " AND EXISTS (SELECT 1 FROM bulk_task_hosts seen WHERE seen.task_id = " + table + ".id" + seen + ")", args
}

// Shows says that task id has a host in reach.
func (r *BulkTasksRepo) Shows(ctx context.Context, reach HostReach, id string) (bool, error) {
	seen, args := bulkTasksIn(reach, "bulk_tasks", false)
	var n int
	//nolint:gosec // G202: constant fragments, values bound
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bulk_tasks WHERE id = ?`+seen, append([]any{id}, args...)...).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("bulk_tasks: shows: %w", err)
	}
	return n > 0, nil
}

// Get returns the task with its request and counts, or ErrNotFound, also if it
// has no host in reach. When
// the request cannot be opened it returns the task without it and
// ErrBulkTaskSealed.
func (r *BulkTasksRepo) Get(ctx context.Context, reach HostReach, id string) (*BulkTask, error) {
	var request string
	seen, args := bulkTasksIn(reach, "bulk_tasks", false)
	//nolint:gosec // G202: constant fragments, values bound
	t, err := scanBulkTask(r.db.QueryRowContext(ctx,
		`SELECT `+bulkTaskCols+`, request FROM bulk_tasks WHERE id = ?`+seen, append([]any{id}, args...)...), &request)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("bulk_tasks: get: %w", err)
	}
	if err := r.count(ctx, reach, []*BulkTask{t}); err != nil {
		return nil, err
	}
	t.Request, err = openText(request)
	return t, err
}

// Secrets returns what Create stored as secrets, "" once the task ended.
func (r *BulkTasksRepo) Secrets(ctx context.Context, id string) (string, error) {
	var sealed string
	err := r.db.QueryRowContext(ctx, `SELECT secrets FROM bulk_tasks WHERE id = ?`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("bulk_tasks: secrets: %w", err)
	}
	return openText(sealed)
}

// BulkTaskFilter selects a project's bulk tasks.
type BulkTaskFilter struct {
	ProjectID string
	// Kinds are the kinds to list; none lists nothing.
	Kinds []string
	// Active lists unfinished tasks only.
	Active bool
	// ScriptID, when set, lists the runs of that script only.
	ScriptID string
	// HostID, when set, lists the tasks with that host in reach only.
	HostID string
	PageOpts
}

// List returns one page of f's tasks with a host in reach, newest first, without their
// requests, and the next cursor.
func (r *BulkTasksRepo) List(ctx context.Context, reach HostReach, f BulkTaskFilter) ([]*BulkTask, string, error) {
	if len(f.Kinds) == 0 {
		return []*BulkTask{}, "", nil
	}
	in, kinds := inList(f.Kinds)
	q := `SELECT ` + bulkTaskCols + ` FROM bulk_tasks WHERE project_id = ? AND kind IN (` + in + `)`
	args := append([]any{f.ProjectID}, kinds...)
	seen, seenArgs := bulkTasksIn(reach, "bulk_tasks", f.Active)
	q += seen
	args = append(args, seenArgs...)
	if f.ScriptID != "" {
		q += ` AND script_id = ? AND script_id <> ''`
		args = append(args, f.ScriptID)
	}
	if f.HostID != "" {
		in, inArgs := bulkHostsIn(reach, "one")
		q += ` AND EXISTS (SELECT 1 FROM bulk_task_hosts one WHERE one.task_id = bulk_tasks.id AND one.host_id = ?` + in + `)`
		args = append(append(args, f.HostID), inArgs...)
	}
	after, afterArgs, err := afterKeyID(f.Cursor, "created_at", "id", keyInt)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	tasks, next, err := queryPage(ctx, r.db, q+` ORDER BY created_at DESC, id DESC`, args, f.Size(),
		func(s rowScanner) (*BulkTask, error) { return scanBulkTask(s) },
		func(t *BulkTask) []string { return []string{intKey(t.CreatedAt), t.ID} })
	if err != nil {
		return nil, "", fmt.Errorf("bulk_tasks: list: %w", err)
	}
	return tasks, next, r.count(ctx, reach, tasks)
}

// count fills the counts of tasks. With a reach that leaves out hosts, a task is
// what it would be with the others alone.
func (r *BulkTasksRepo) count(ctx context.Context, reach HostReach, tasks []*BulkTask) error {
	if len(tasks) == 0 {
		return nil
	}
	byID := make(map[string]*BulkTask, len(tasks))
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		byID[t.ID], ids[i] = t, t.ID
	}
	in, args := inList(ids)
	seen, seenArgs := bulkHostsIn(reach, "bulk_task_hosts")
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT task_id, state, code, COUNT(*), MAX(COALESCE(finished_at, 0)), MIN(hostname), MIN(CASE WHEN state IN ('running', 'cancelled') THEN result ELSE '' END) FROM bulk_task_hosts
		WHERE task_id IN (`+in+`)`+seen+` GROUP BY task_id, state, code`, append(args, seenArgs...)...)
	if err != nil {
		return fmt.Errorf("bulk_tasks: count: %w", err)
	}
	defer func() { _ = rows.Close() }()
	last := map[string]int64{}
	for rows.Next() {
		var (
			id, state, code string
			hostname, did   string
			n               int
			ended           int64
		)
		if err := rows.Scan(&id, &state, &code, &n, &ended, &hostname, &did); err != nil {
			return err
		}
		last[id] = max(last[id], ended)
		byID[id].Counts[state] += n
		if byID[id].Hostname, byID[id].Progress = hostname, did; byID[id].Hosts() > 1 {
			byID[id].Hostname, byID[id].Progress = "", ""
		}
		if code != "" {
			byID[id].Codes[code] += n
		}
	}
	if reach.Limited() {
		for _, t := range tasks {
			t.endAt(last[t.ID])
		}
	}
	return rows.Err()
}

// endAt has t end when the last of its counted hosts did, at ms.
func (t *BulkTask) endAt(ms int64) {
	t.FinishedAt = 0
	if t.Counts[BulkQueued]+t.Counts[BulkRunning] == 0 {
		t.FinishedAt = ms
	}
	if t.Counts[BulkCancelled] == 0 {
		t.CancelledAt, t.CancelledBy = 0, ""
	}
}

const bulkHostCols = `task_id, seq, host_id, agent_id, hostname, state, code, error, runner,
	COALESCE(deadline_at, 0), COALESCE(started_at, 0), COALESCE(finished_at, 0)`

// scanBulkHost reads bulkHostCols, then extra.
func scanBulkHost(s rowScanner, extra ...any) (*BulkTaskHost, error) {
	h := &BulkTaskHost{}
	if err := s.Scan(append([]any{
		&h.TaskID, &h.Seq, &h.HostID, &h.AgentID, &h.Hostname, &h.State, &h.Code, &h.Error, &h.Runner,
		&h.DeadlineAt, &h.StartedAt, &h.FinishedAt,
	}, extra...)...); err != nil {
		return nil, err
	}
	return h, nil
}

func scanBulkHostRow(s rowScanner) (*BulkTaskHost, error) { return scanBulkHost(s) }

func scanBulkHostResult(s rowScanner) (*BulkTaskHost, error) {
	var result string
	h, err := scanBulkHost(s, &result)
	if err == nil {
		h.Result = result
	}
	return h, err
}

// BulkHostFilter selects hosts of a bulk task; what is empty selects all.
type BulkHostFilter struct {
	// States are states, each alone or narrowed by codes: failed:busy|held
	// is failed with one of them, failed:!busy|held failed with another.
	States []string
	Codes  []string
	PageOpts
}

// query selects f's hosts of a task in reach with their results.
func (f BulkHostFilter) query(reach HostReach, taskID string) (string, []any) {
	seen, args := bulkHostsIn(reach, "bulk_task_hosts")
	q, args := `SELECT `+bulkHostCols+`, result FROM bulk_task_hosts WHERE task_id = ?`+seen, append([]any{taskID}, args...)
	if len(f.States) > 0 {
		var conds []string
		for _, term := range f.States {
			state, code, narrowed := strings.Cut(term, ":")
			cond := `state = ?`
			args = append(args, state)
			if narrowed {
				op := ` IN (`
				if other, not := strings.CutPrefix(code, "!"); not {
					code, op = other, ` NOT IN (`
				}
				in, a := inList(strings.Split(code, "|"))
				cond += ` AND code` + op + in + `)`
				args = append(args, a...)
			}
			conds = append(conds, cond)
		}
		q += ` AND (` + strings.Join(conds, ` OR `) + `)`
	}
	if len(f.Codes) > 0 {
		in, a := inList(f.Codes)
		q += ` AND code IN (` + in + `)`
		args = append(args, a...)
	}
	return q, args
}

// HostsPage returns one page of f's hosts of a task, those in reach, in request order and
// the next cursor.
func (r *BulkTasksRepo) HostsPage(ctx context.Context, reach HostReach, taskID string, f BulkHostFilter) ([]*BulkTaskHost, string, error) {
	q, args := f.query(reach, taskID)
	if f.Cursor != "" {
		key, err := decodeCursor(f.Cursor, 1)
		if err != nil {
			return nil, "", err
		}
		seq, err := keyInt(key[0])
		if err != nil {
			return nil, "", err
		}
		q += ` AND seq > ?`
		args = append(args, seq)
	}
	hosts, next, err := queryPage(ctx, r.db, q+` ORDER BY seq`, args, f.Size(), scanBulkHostResult,
		func(h *BulkTaskHost) []string { return []string{intKey(int64(h.Seq))} })
	if err != nil {
		return nil, "", fmt.Errorf("bulk_task_hosts: list: %w", err)
	}
	return hosts, next, nil
}

// Host returns one host of a task with its result, or ErrNotFound, also if it is
// not in reach.
func (r *BulkTasksRepo) Host(ctx context.Context, reach HostReach, taskID string, seq int) (*BulkTaskHost, error) {
	q, args := BulkHostFilter{}.query(reach, taskID)
	h, err := scanBulkHostResult(r.db.QueryRowContext(ctx, q+` AND seq = ?`, append(args, seq)...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("bulk_task_hosts: get: %w", err)
	}
	return h, nil
}

// Hosts returns every one of f's hosts of a task, those in reach, with its
// result, in request order.
func (r *BulkTasksRepo) Hosts(ctx context.Context, reach HostReach, taskID string, f BulkHostFilter) ([]*BulkTaskHost, error) {
	q, args := f.query(reach, taskID)
	rows, err := r.db.QueryContext(ctx, q+` ORDER BY seq`, args...)
	return collectBulkHosts(rows, err, scanBulkHostResult)
}

// collectBulkHosts reads every row of a query with scan and closes it.
func collectBulkHosts(rows *sql.Rows, err error, scan func(rowScanner) (*BulkTaskHost, error)) ([]*BulkTaskHost, error) {
	if err != nil {
		return nil, fmt.Errorf("bulk_task_hosts: query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*BulkTaskHost
	for rows.Next() {
		h, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Claimable lists the unfinished tasks of kinds that have a queued host
// and room to run one, oldest first.
func (r *BulkTasksRepo) Claimable(ctx context.Context, kinds []string) ([]string, error) {
	in, args := inList(kinds)
	return r.strings(ctx, `SELECT t.id FROM bulk_tasks t
		WHERE t.finished_at IS NULL AND t.kind IN (`+in+`)
		  AND EXISTS (SELECT 1 FROM bulk_task_hosts q WHERE q.task_id = t.id AND q.state = 'queued')
		  AND t.max_concurrency > (SELECT COUNT(*) FROM bulk_task_hosts b WHERE b.task_id = t.id AND b.state = 'running')
		ORDER BY t.created_at`, args...)
}

// QueuedAgents lists the agents of a task's queued hosts, in request
// order.
func (r *BulkTasksRepo) QueuedAgents(ctx context.Context, taskID string) ([]string, error) {
	return r.strings(ctx, `SELECT agent_id FROM bulk_task_hosts
		WHERE task_id = ? AND state = 'queued' ORDER BY seq`, taskID)
}

func (r *BulkTasksRepo) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("bulk_tasks: query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Claim moves up to the task's free slots of queued hosts to running,
// owned by runner until deadline, and returns them. agents, when not
// nil, are the only ones it may claim. Only after it returns without
// an error may anything be sent to a claimed host; that is what keeps
// an operation from reaching a host twice.
func (r *BulkTasksRepo) Claim(ctx context.Context, taskID, runner string, agents []string, now, deadline time.Time) ([]*BulkTaskHost, error) {
	if agents != nil && len(agents) == 0 {
		return nil, nil
	}
	var out []*BulkTaskHost
	err := r.inTx(ctx, "claim", func(tx *sql.Tx) error {
		var free int
		err := tx.QueryRowContext(ctx, `SELECT max_concurrency -
			(SELECT COUNT(*) FROM bulk_task_hosts WHERE task_id = ? AND state = 'running')
			FROM bulk_tasks WHERE id = ?`, taskID, taskID).Scan(&free)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && free <= 0) {
			return nil
		}
		if err != nil {
			return err
		}
		only, args := "", []any{runner, now.UnixMilli(), deadline.UnixMilli(), taskID, taskID}
		if agents != nil {
			in, vals := inList(agents)
			only = ` AND agent_id IN (` + in + `)`
			args = append(args, vals...)
		}
		//nolint:gosec // G202: constant fragments, values bound via args
		rows, err := tx.QueryContext(ctx, `UPDATE bulk_task_hosts
			SET state = 'running', runner = ?, started_at = ?, deadline_at = ?
			WHERE task_id = ? AND state = 'queued' AND seq IN (
				SELECT seq FROM bulk_task_hosts WHERE task_id = ? AND state = 'queued'`+only+` ORDER BY seq LIMIT ?)
			RETURNING `+bulkHostCols, append(args, free)...)
		out, err = collectBulkHosts(rows, err, scanBulkHostRow)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SaveProgress stores how far a running host h.Runner claimed got, as its
// Result. A host that is no longer running stays as it is.
func (r *BulkTasksRepo) SaveProgress(ctx context.Context, h *BulkTaskHost, result string) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE bulk_task_hosts SET result = ?
		WHERE task_id = ? AND seq = ? AND runner = ? AND state = 'running'`, result, h.TaskID, h.Seq, h.Runner); err != nil {
		return fmt.Errorf("bulk_task_hosts: progress: %w", err)
	}
	return nil
}

// Pushing returns the unfinished tasks of a kind that bring the build stored as
// key to the host.
func (r *BulkTasksRepo) Pushing(ctx context.Context, kind, key, hostID string) ([]string, error) {
	return r.strings(ctx, `SELECT t.id FROM bulk_tasks t JOIN bulk_task_hosts h ON h.task_id = t.id
		WHERE h.host_id = ? AND h.state IN ('queued', 'running') AND t.kind = ? AND t.build_key = ?`, hostID, kind, key)
}

// UsesBuild reports whether a task needs the plugin build stored as key.
func (r *BulkTasksRepo) UsesBuild(ctx context.Context, key string) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bulk_tasks WHERE build_key = ?`, key).Scan(&n); err != nil {
		return false, fmt.Errorf("bulk_tasks: build in use: %w", err)
	}
	return n > 0, nil
}

// HoldsFile reports whether a task needs the file stored as key: one that is
// not finished, or finished after since.
func (r *BulkTasksRepo) HoldsFile(ctx context.Context, key string, since time.Time) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bulk_tasks WHERE build_key = ? AND (finished_at IS NULL OR finished_at >= ?)`,
		key, since.UnixMilli()).Scan(&n); err != nil {
		return false, fmt.Errorf("bulk_tasks: file in use: %w", err)
	}
	return n > 0, nil
}

// Settle stores what became of a host h.Runner claimed: State, Code,
// Error and Result. It corrects a host already given up as unknown, so
// a late answer is not lost. settled is false when the host is no
// longer that runner's to settle, finished true when this was the
// task's last open host (exactly one call per task sees it).
func (r *BulkTasksRepo) Settle(ctx context.Context, h *BulkTaskHost, now time.Time) (settled, finished bool, err error) {
	err = r.inTx(ctx, "settle", func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `UPDATE bulk_task_hosts
			SET state = ?, code = ?, error = ?, result = ?, finished_at = ?
			WHERE task_id = ? AND seq = ? AND runner = ? AND state IN ('running', 'unknown')`,
			h.State, h.Code, h.Error, h.Result, now.UnixMilli(), h.TaskID, h.Seq, h.Runner)
		if err != nil || n == 0 {
			return err
		}
		settled = true
		if err := stopBulkTask(ctx, tx, h.TaskID, now); err != nil {
			return err
		}
		if err := keepUnsentNew(ctx, tx, h.TaskID, now); err != nil {
			return err
		}
		finished, err = finishBulkTask(ctx, tx, h.TaskID, now)
		return err
	})
	return settled && err == nil, finished && err == nil, err
}

// CloseQueued ends a task's queued hosts in reach without running them, in
// state with code and reason, and returns how many there were and whether
// that ended the task. by, when set, is the user who cancelled it. The task is
// cancelled if none is left in the queue.
func (r *BulkTasksRepo) CloseQueued(ctx context.Context, reach HostReach, taskID, state, code, reason, by string, now time.Time) (closed int, finished bool, err error) {
	err = r.inTx(ctx, "close queued", func(tx *sql.Tx) error {
		seen, args := bulkHostsIn(reach, "bulk_task_hosts")
		n, err := execCount(ctx, tx, `UPDATE bulk_task_hosts SET state = ?, code = ?, error = ?, finished_at = ?
			WHERE task_id = ? AND state = 'queued'`+seen, append([]any{state, code, reason, now.UnixMilli(), taskID}, args...)...)
		if err != nil || n == 0 {
			return err
		}
		closed = int(n)
		if state == BulkCancelled {
			if _, err := tx.ExecContext(ctx, `UPDATE bulk_tasks SET cancelled_at = ?, cancelled_by = ?
				WHERE id = ? AND cancelled_at IS NULL
					AND NOT EXISTS (SELECT 1 FROM bulk_task_hosts WHERE task_id = ? AND state = 'queued')`, now.UnixMilli(), by, taskID, taskID); err != nil {
				return err
			}
		}
		if err := keepUnsentNew(ctx, tx, taskID, now); err != nil {
			return err
		}
		finished, err = finishBulkTask(ctx, tx, taskID, now)
		return err
	})
	if err != nil {
		return 0, false, err
	}
	return closed, finished, nil
}

// AskToStop marks a task that goes on as cancelled by by: its work sees that
// (AskedToStop) and stops at its next step.
func (r *BulkTasksRepo) AskToStop(ctx context.Context, taskID, by string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE bulk_tasks SET cancelled_at = ?, cancelled_by = ?
		WHERE id = ? AND cancelled_at IS NULL AND finished_at IS NULL`, now.UnixMilli(), by, taskID)
	return err
}

// AskedToStop is whether somebody cancelled the task.
func (r *BulkTasksRepo) AskedToStop(ctx context.Context, taskID string) (bool, error) {
	var asked bool
	err := r.db.QueryRowContext(ctx, `SELECT cancelled_at IS NOT NULL FROM bulk_tasks WHERE id = ?`, taskID).Scan(&asked)
	return asked, err
}

// SettleLost gives up on running hosts whose deadline passed or whose process
// is gone. One of a job (RunnerJob) is never lost. The request may have reached the agent, so they become unknown,
// never queued. A process lives while server_replicas has its heartbeat newer
// than liveSince; with a zero liveSince only self does. It returns the changed
// tasks, true for those that ended.
func (r *BulkTasksRepo) SettleLost(ctx context.Context, self string, liveSince, now time.Time) (map[string]bool, error) {
	lost := `state = 'running' AND state IN (` + activeBulkStates + `) AND runner <> '` + RunnerJob + `' AND (deadline_at < ? OR (runner <> ?`
	args := []any{now.UnixMilli(), self}
	if !liveSince.IsZero() {
		lost += ` AND runner NOT IN (SELECT id || '/' || boot_id FROM server_replicas WHERE heartbeat_at > ?)`
		args = append(args, liveSince.UTC())
	}
	lost += `))`
	// Look first: this runs every few seconds, and a write transaction
	// waits for every other writer.
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bulk_task_hosts WHERE `+lost, args...).Scan(&n); err != nil {
		return nil, fmt.Errorf("bulk_task_hosts: find lost: %w", err)
	}
	if n == 0 {
		return nil, nil
	}
	out := map[string]bool{}
	err := r.inTx(ctx, "settle lost", func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `UPDATE bulk_task_hosts
			SET state = 'unknown', code = 'server_stopped', error = ?, finished_at = ?
			WHERE `+lost+` RETURNING `+bulkHostCols,
			append([]any{"the server stopped before the host's answer was stored; it may have run", now.UnixMilli()}, args...)...)
		hosts, err := collectBulkHosts(rows, err, scanBulkHostRow)
		if err != nil {
			return err
		}
		for _, h := range hosts {
			out[h.TaskID] = false
		}
		for id := range out {
			if out[id], err = stopOrFinishBulkTask(ctx, tx, id, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func stopOrFinishBulkTask(ctx context.Context, tx *sql.Tx, id string, now time.Time) (bool, error) {
	if err := stopBulkTask(ctx, tx, id, now); err != nil {
		return false, err
	}
	return finishBulkTask(ctx, tx, id, now)
}

// finishBulkTask ends the task when none of its hosts is left to run,
// and drops its secrets. Write transactions are serialised on both
// databases, so of the writers settling a task's last hosts exactly one
// ends it.
func finishBulkTask(ctx context.Context, tx *sql.Tx, id string, now time.Time) (bool, error) {
	n, err := execCount(ctx, tx, `UPDATE bulk_tasks SET finished_at = ?, secrets = ''
		WHERE id = ? AND finished_at IS NULL AND NOT EXISTS (
			SELECT 1 FROM bulk_task_hosts WHERE task_id = ? AND state IN (`+activeBulkStates+`))`,
		now.UnixMilli(), id, id)
	return n > 0, err
}

// DeleteFinishedOlderThan removes the tasks that ended before cutoff,
// with their hosts, and returns how many there were.
func (r *BulkTasksRepo) DeleteFinishedOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM bulk_tasks WHERE finished_at IS NOT NULL AND finished_at < ?`, cutoff.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("bulk_tasks: delete finished: %w", err)
	}
	return res.RowsAffected()
}

// inTx runs fn in one write transaction.
func (r *BulkTasksRepo) inTx(ctx context.Context, what string, fn func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("bulk_tasks: %s: %w", what, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return fmt.Errorf("bulk_tasks: %s: %w", what, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("bulk_tasks: %s: commit: %w", what, err)
	}
	return nil
}

func execCount(ctx context.Context, tx *sql.Tx, q string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// sealText seals s with the key-encryption key into one TEXT value; ""
// stays "".
func sealText(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	nonce, ct, err := cryptobox.Seal([]byte(s))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(append(nonce, ct...)), nil
}

// openText is the inverse of sealText.
func openText(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) < cryptobox.NonceLen {
		return "", ErrBulkTaskSealed
	}
	plain, err := cryptobox.Open(raw[:cryptobox.NonceLen], raw[cryptobox.NonceLen:])
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBulkTaskSealed, err)
	}
	return string(plain), nil
}
