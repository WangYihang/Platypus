package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Scripts that run once on each new host (script_new_hosts).

const (
	// newHostWait is how long after a run that did not reach a host the next
	// one may begin there.
	newHostWait = time.Minute
	// newHostErrorWait is that for a script that could not be started.
	newHostErrorWait = 5 * time.Minute
	// commandPlugin runs the commands of an agent. A new host gets it seconds
	// after it is online.
	commandPlugin = "com.platypus.sys-process"
)

// ErrHostNotNew: a host of a run on new hosts has had its run.
var ErrHostNotNew = errors.New("bulk_tasks: a host is not new to the script")

// notNewHosts marks hosts as not new to the scripts that run on new hosts.
// where, about scripts s and hosts h, is constant.
func notNewHosts(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	//nolint:gosec // G202: constant fragments
	_, err := tx.ExecContext(ctx, `INSERT INTO script_new_hosts (script_id, host_id)
		SELECT s.id, h.id FROM scripts s JOIN hosts h ON h.project_id = s.project_id WHERE s.new_hosts = 1 AND `+where+`
		ON CONFLICT (script_id, host_id) DO UPDATE SET retry_at = 0`, args...)
	return err
}

// ForNewHosts are the scripts that run on new hosts, of every project.
func (r *ScriptsRepo) ForNewHosts(ctx context.Context, now time.Time) ([]*Script, error) {
	scripts, err := queryRows(ctx, r.db, `SELECT `+scriptCols+` FROM scripts WHERE new_hosts = 1 AND stopped_at = 0
		AND NOT (skipped = '`+ScriptSkippedError+`' AND skipped_at > ?) ORDER BY id`,
		[]any{now.Add(-newHostErrorWait).UnixMilli()}, 0, scanScript)
	if err != nil {
		return nil, fmt.Errorf("scripts: for new hosts: %w", err)
	}
	return scripts, nil
}

// NewHosts are the approved hosts in the scope of s that are new to it and can
// run commands, or never will, being set to look only.
func (r *ScriptsRepo) NewHosts(ctx context.Context, s *Script, now time.Time) ([]*Host, error) {
	q, args := s.Scope.sql()
	args = append(append([]any{s.ProjectID}, args...), s.ID, now.UnixMilli())
	//nolint:gosec // G202: constant fragments, values bound
	hosts, err := queryRows(ctx, r.db, `SELECT `+hostAllCols+inAlertScope+q+` AND NOT EXISTS (SELECT 1 FROM script_new_hosts n
		WHERE n.script_id = ? AND n.host_id = hosts.id AND (n.retry_at = 0 OR n.retry_at > ?))
		AND (COALESCE(agent_support, '') LIKE ?
			OR EXISTS (SELECT 1 FROM host_plugins p WHERE p.host_id = hosts.id AND p.plugin_id = '`+commandPlugin+`' AND p.state = 'installed' AND p.enabled = 1))
		ORDER BY first_seen_at, id`, append(args, lookOnlySupport), 0, scanHostRow)
	if err != nil {
		return nil, fmt.Errorf("scripts: new hosts: %w", err)
	}
	return hosts, nil
}

// takeNewHosts notes that t, being stored, runs on its hosts as new ones. That
// is once for each host: another server's run of the script makes it
// ErrHostNotNew. A retry takes the place of the run it repeats.
func takeNewHosts(ctx context.Context, tx *sql.Tx, t *BulkTask, hosts []*BulkTaskHost) error {
	if !t.NewHosts {
		return nil
	}
	if t.RetryOf != "" {
		_, err := tx.ExecContext(ctx, `UPDATE script_new_hosts SET task_id = ?, retry_at = 0
			WHERE task_id = ? AND host_id IN (SELECT host_id FROM bulk_task_hosts WHERE task_id = ?)`, t.ID, t.RetryOf, t.ID)
		return err
	}
	rows := make([][]any, len(hosts))
	for i, h := range hosts {
		rows[i] = []any{t.ScriptID, h.HostID, t.ID}
	}
	n, err := insertRows(ctx, tx, "script_new_hosts", "script_id, host_id, task_id",
		`ON CONFLICT (script_id, host_id) DO UPDATE SET task_id = excluded.task_id, retry_at = 0 WHERE script_new_hosts.retry_at > 0`, rows)
	if err == nil && n < int64(len(hosts)) {
		return ErrHostNotNew
	}
	return err
}

// keepUnsentNew lets hosts of the task to which nothing was sent be new again,
// unless a person cancelled it or the host is look only.
func keepUnsentNew(ctx context.Context, tx *sql.Tx, taskID string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE script_new_hosts SET retry_at = ? WHERE task_id = ? AND task_id <> '' AND retry_at = 0
		AND host_id IN (SELECT host_id FROM bulk_task_hosts WHERE task_id = ? AND (state = '`+BulkOffline+`'
			OR (state = '`+BulkCancelled+`' AND code NOT IN ('`+BulkCodeCancelled+`', '`+BulkCodeLookOnly+`')) OR (state = '`+BulkFailed+`' AND code = '`+BulkCodeNotSent+`')))`,
		now.Add(newHostWait).UnixMilli(), taskID, taskID)
	return err
}

// NewHostRun is the run of a script on a host because that was new.
type NewHostRun struct {
	ScriptID, ScriptName string
	// TaskID and Seq name the host of the bulk task.
	TaskID      string
	Seq         int
	Hostname    string
	State, Code string
	StartedAt   int64 // when the task was made
	FinishedAt  int64
	// Waiting: nothing was sent, and it is tried again.
	Waiting bool
	// SucceededLater: a later run of the script did succeed there.
	SucceededLater bool
}

const succeededLater = `EXISTS (SELECT 1 FROM bulk_task_hosts later JOIN bulk_tasks lt ON lt.id = later.task_id
	WHERE later.host_id = n.host_id AND later.state = '` + BulkSucceeded + `' AND lt.script_id = n.script_id AND lt.created_at > t.created_at)`

const newHostRuns = `SELECT s.id, s.name, h.task_id, h.seq, h.hostname, h.state, h.code, t.created_at, COALESCE(h.finished_at, 0), n.retry_at > 0, ` + succeededLater + `
	FROM script_new_hosts n JOIN scripts s ON s.id = n.script_id JOIN bulk_tasks t ON t.id = n.task_id
	JOIN bulk_task_hosts h ON h.task_id = n.task_id AND h.host_id = n.host_id WHERE `

func (r *ScriptsRepo) newHostRuns(ctx context.Context, where, id string) ([]NewHostRun, error) {
	runs, err := queryRows(ctx, r.db, newHostRuns+where+` ORDER BY t.created_at, s.id, h.seq`, []any{id}, 0, func(s rowScanner) (v NewHostRun, err error) {
		err = s.Scan(&v.ScriptID, &v.ScriptName, &v.TaskID, &v.Seq, &v.Hostname, &v.State, &v.Code, &v.StartedAt, &v.FinishedAt, &v.Waiting, &v.SucceededLater)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("scripts: runs on new hosts: %w", err)
	}
	return runs, nil
}

// RunsOnNewHost are the runs on the host because it was new.
func (r *ScriptsRepo) RunsOnNewHost(ctx context.Context, hostID string) ([]NewHostRun, error) {
	return r.newHostRuns(ctx, `n.host_id = ?`, hostID)
}

// FailedOnNewHosts are the runs of the script on new hosts that failed, or may
// have, where it has not succeeded since and the host is still in use.
func (r *ScriptsRepo) FailedOnNewHosts(ctx context.Context, scriptID string) ([]NewHostRun, error) {
	return r.newHostRuns(ctx, `n.script_id = ? AND n.retry_at = 0 AND h.state IN ('`+BulkFailed+`', '`+BulkUnknown+`')
		AND EXISTS (SELECT 1 FROM hosts WHERE id = n.host_id AND archived_at IS NULL)
		AND NOT `+succeededLater, scriptID)
}
