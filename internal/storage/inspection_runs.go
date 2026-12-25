package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/sentence"
)

const inspectionRunCols = `id, inspection_id, project_id, name, checks, scope, previous_id, started_by, started_at,
	COALESCE(finished_at, 0), error, hosts, hosts_failed, counts`

func scanInspectionRun(s rowScanner) (*InspectionRun, error) {
	r := &InspectionRun{}
	var checks, scope, counts string
	if err := s.Scan(&r.ID, &r.InspectionID, &r.ProjectID, &r.Name, &checks, &scope, &r.PreviousID, &r.StartedBy, &r.StartedAt,
		&r.FinishedAt, &r.Error, &r.Hosts, &r.HostsFailed, &counts); err != nil {
		return nil, err
	}
	return r, errors.Join(json.Unmarshal([]byte(checks), &r.Checks), json.Unmarshal([]byte(scope), &r.Scope), json.Unmarshal([]byte(counts), &r.Counts))
}

// StartRun begins a run of i, for the leader to do. It is
// ErrInspectionRunning while another one is not finished.
func (r *InspectionsRepo) StartRun(ctx context.Context, i *Inspection, by string, now time.Time) (*InspectionRun, error) {
	id, err := startRun(ctx, r.db, i, by, now)
	if err != nil {
		return nil, err
	}
	return r.Run(ctx, id)
}

func startRun(ctx context.Context, db execer, i *Inspection, by string, now time.Time) (string, error) {
	checks, scope, err := definition(i.Checks, i.Scope)
	if err != nil {
		return "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO inspection_runs (id, inspection_id, project_id, name, checks, scope, previous_id, started_by, started_at)
		VALUES (?, ?, ?, ?, ?, ?, COALESCE((SELECT id FROM inspection_runs WHERE inspection_id = ? AND finished_at IS NOT NULL AND error = ''
			ORDER BY started_at DESC, id DESC LIMIT 1), ''), ?, ?)
		ON CONFLICT DO NOTHING`,
		id.String(), i.ID, i.ProjectID, i.Name, checks, scope, i.ID, by, now.UnixMilli())
	if err != nil {
		return "", fmt.Errorf("inspection_runs: start: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return "", errors.Join(err, ErrInspectionRunning)
	}
	return id.String(), nil
}

// Due are the inspections of every project whose time has come, the longest
// waiting first.
func (r *InspectionsRepo) Due(ctx context.Context, now time.Time) ([]*Inspection, error) {
	due, _, err := queryPage(ctx, r.db, `SELECT `+inspectionCols+` FROM inspections WHERE next_run_at > 0 AND next_run_at <= ? ORDER BY next_run_at, id`,
		[]any{now.UnixMilli()}, MaxPageLimit, scanInspection, func(*Inspection) []string { return nil })
	if err != nil {
		return nil, fmt.Errorf("inspections: due: %w", err)
	}
	return due, nil
}

// StartDue begins the run that due waits for and sets the time of the next
// one. It says false when another server did, a user changed the schedule
// meanwhile, or a run is not finished, which then stands for this one.
func (r *InspectionsRepo) StartDue(ctx context.Context, due *Inspection, next, now time.Time) (started bool, err error) {
	err = inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE inspections SET next_run_at = ? WHERE id = ? AND next_run_at = ?`, next.UnixMilli(), due.ID, due.NextRunAt)
		if err != nil {
			return fmt.Errorf("inspections: next run: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		i, err := scanInspection(tx.QueryRowContext(ctx, `SELECT `+inspectionCols+` FROM inspections WHERE id = ?`, due.ID))
		if err != nil {
			return fmt.Errorf("inspections: get: %w", err)
		}
		_, err = startRun(ctx, tx, i, "", now)
		if errors.Is(err, ErrInspectionRunning) {
			return nil
		}
		started = err == nil
		return err
	})
	return started && err == nil, err
}

// Run returns a run, or ErrNotFound.
func (r *InspectionsRepo) Run(ctx context.Context, id string) (*InspectionRun, error) {
	run, err := scanInspectionRun(r.db.QueryRowContext(ctx, `SELECT `+inspectionRunCols+` FROM inspection_runs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("inspection_runs: get: %w", err)
	}
	return run, nil
}

// PreviousRun is the run that run is compared with, nil when there is none,
// or none any more.
func (r *InspectionsRepo) PreviousRun(ctx context.Context, run *InspectionRun) (*InspectionRun, error) {
	if run.PreviousID == "" {
		return nil, nil
	}
	prev, err := r.Run(ctx, run.PreviousID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return prev, err
}

// Runs returns one page of an inspection's runs, the latest first.
func (r *InspectionsRepo) Runs(ctx context.Context, inspectionID string, page PageOpts) ([]*InspectionRun, string, error) {
	by := listOrder{name: "started", expr: "started_at", parse: anyKey(keyInt), desc: true}
	return childPage(ctx, r.db, `SELECT `+inspectionRunCols+` FROM inspection_runs WHERE inspection_id = ?`, inspectionID, by, page, scanInspectionRun,
		func(run *InspectionRun) []string { return by.cursor(intKey(run.StartedAt), run.ID) })
}

// LatestRuns returns the latest run of each inspection that has one.
func (r *InspectionsRepo) LatestRuns(ctx context.Context, inspectionIDs []string) (map[string]*InspectionRun, error) {
	out := map[string]*InspectionRun{}
	if len(inspectionIDs) == 0 {
		return out, nil
	}
	in, args := inList(inspectionIDs)
	//nolint:gosec // G202: constant fragments, values bound
	runs, _, err := queryPage(ctx, r.db, `SELECT `+inspectionRunCols+` FROM inspection_runs r WHERE inspection_id IN (`+in+`)
		AND id = (SELECT id FROM inspection_runs WHERE inspection_id = r.inspection_id ORDER BY started_at DESC, id DESC LIMIT 1)`, args, len(inspectionIDs),
		scanInspectionRun, func(*InspectionRun) []string { return nil })
	if err != nil {
		return nil, fmt.Errorf("inspection_runs: latest: %w", err)
	}
	for _, run := range runs {
		out[run.InspectionID] = run
	}
	return out, nil
}

// UnfinishedRuns are the runs to do, of every project, the oldest first.
func (r *InspectionsRepo) UnfinishedRuns(ctx context.Context) ([]*InspectionRun, error) {
	runs, _, err := queryPage(ctx, r.db, `SELECT `+inspectionRunCols+` FROM inspection_runs WHERE finished_at IS NULL ORDER BY started_at, id`, nil, MaxPageLimit,
		scanInspectionRun, func(*InspectionRun) []string { return nil })
	if err != nil {
		return nil, fmt.Errorf("inspection_runs: unfinished: %w", err)
	}
	return runs, nil
}

// LastHost is the last host that the run has, in the order of their ids, ""
// before the first.
func (r *InspectionsRepo) LastHost(ctx context.Context, runID string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(host_id), '') FROM inspection_hosts WHERE run_id = ?`, runID).Scan(&id)
	return id, err
}

// inspectionResultRows are the rows of what h did not pass.
func inspectionResultRows(runID string, h *InspectionHost) ([][]any, error) {
	var rows [][]any
	for _, res := range h.Results {
		if res.Result == InspectionPassed {
			continue
		}
		findings := ""
		if len(res.Findings) > 0 {
			raw, err := json.Marshal(res.Findings)
			if err != nil {
				return nil, err
			}
			findings = string(raw)
		}
		text, err := sentence.Store(res.ReasonText)
		if err != nil {
			return nil, err
		}
		rows = append(rows, []any{runID, h.HostID, res.Check, res.Result, res.Reason, text, findings, res.Total})
	}
	return rows, nil
}

// AddHosts stores what the run found on hosts, all or nothing. It is
// ErrInspectionTaken when the run has one of them already or is finished.
func (r *InspectionsRepo) AddHosts(ctx context.Context, runID string, hosts []InspectionHost) error {
	hostRows := make([][]any, len(hosts))
	var results [][]any
	for i := range hosts {
		collected, err := json.Marshal(hosts[i].Collected)
		if err != nil {
			return err
		}
		hostRows[i] = []any{runID, hosts[i].HostID, hosts[i].Hostname, string(collected)}
		rows, err := inspectionResultRows(runID, &hosts[i])
		if err != nil {
			return err
		}
		results = append(results, rows...)
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE inspection_runs SET hosts = hosts + ? WHERE id = ? AND finished_at IS NULL`, len(hosts), runID)
		if err != nil {
			return fmt.Errorf("inspection_runs: count hosts: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, ErrInspectionTaken)
		}
		added, err := insertRows(ctx, tx, "inspection_hosts", "run_id, host_id, hostname, collected", "ON CONFLICT DO NOTHING", hostRows)
		if err != nil {
			return err
		}
		if added != int64(len(hosts)) {
			return ErrInspectionTaken
		}
		_, err = insertRows(ctx, tx, "inspection_results", "run_id, host_id, check_id, result, reason, reason_text, findings, findings_total", "", results)
		return err
	})
}

// FinishRun counts what the run found, compared with the one before, and
// ends it, and tells the channels. problem says why it was given up, "" when
// it was not. A run that is finished stays as it is.
func (r *InspectionsRepo) FinishRun(ctx context.Context, run *InspectionRun, problem string, now time.Time) error {
	counts, err := r.count(ctx, AllHosts(), run)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE inspection_runs SET finished_at = ?, error = ?, counts = ?,
		hosts_failed = (SELECT COUNT(DISTINCT host_id) FROM inspection_results WHERE run_id = inspection_runs.id AND result = '`+InspectionFailed+`')
		WHERE id = ? AND finished_at IS NULL`, now.UnixMilli(), problem, string(raw), run.ID)
		if err != nil {
			return fmt.Errorf("inspection_runs: finish: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return noteInspection(ctx, tx, run.ID, now)
	})
}

// count counts the results of the run on hosts in reach by check.
func (r *InspectionsRepo) count(ctx context.Context, reach HostReach, run *InspectionRun) (map[string]InspectionCounts, error) {
	q, args, err := r.compare(ctx, reach, run, nil)
	if err != nil {
		return nil, err
	}
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT check_id, result, change, COUNT(*) FROM (`+q+`) x WHERE result <> 'passed' OR change <> ''
		GROUP BY check_id, result, change`, args...)
	if err != nil {
		return nil, fmt.Errorf("inspection_results: count: %w", err)
	}
	counts, err := scanInspectionCounts(rows)
	if err != nil {
		return nil, fmt.Errorf("inspection_results: count: %w", err)
	}
	return counts, nil
}

// inspectedIn is the condition that keeps the rows of table, inspection_hosts or
// inspection_results, about a host in reach.
func inspectedIn(reach HostReach, table string) (string, []any) {
	return reach.where("(SELECT i.project_id FROM inspection_runs i WHERE i.id = "+table+".run_id)", table+".host_id")
}

// CountIn sets the numbers of the runs to those of the hosts in reach.
func (r *InspectionsRepo) CountIn(ctx context.Context, reach HostReach, runs ...*InspectionRun) error {
	if !reach.Limited() {
		return nil
	}
	hosts, hostArgs := inspectedIn(reach, "h")
	failed, failedArgs := inspectedIn(reach, "f")
	for _, run := range runs {
		//nolint:gosec // G202: constant fragments, values bound
		if err := r.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM inspection_hosts h WHERE h.run_id = ?`+hosts+`),
			(SELECT COUNT(DISTINCT f.host_id) FROM inspection_results f WHERE f.run_id = ? AND f.result = '`+InspectionFailed+`'`+failed+`)`,
			slices.Concat([]any{run.ID}, hostArgs, []any{run.ID}, failedArgs)...).Scan(&run.Hosts, &run.HostsFailed); err != nil {
			return fmt.Errorf("inspection_hosts: count: %w", err)
		}
		if run.FinishedAt == 0 {
			continue
		}
		var err error
		if run.Counts, err = r.count(ctx, reach, run); err != nil {
			return err
		}
	}
	return nil
}

func scanInspectionCounts(rows *sql.Rows) (map[string]InspectionCounts, error) {
	defer func() { _ = rows.Close() }()
	counts := map[string]InspectionCounts{}
	for rows.Next() {
		var check, result, change string
		var n int
		if err := rows.Scan(&check, &result, &change, &n); err != nil {
			return nil, err
		}
		c := counts[check]
		for value, to := range map[string]*int{
			InspectionFailed: &c.Failed, InspectionWarning: &c.Warning, InspectionUnknown: &c.Unknown, InspectionNotApplicable: &c.NotApplicable,
			InspectionNewlyFailed: &c.NewlyFailed, InspectionStillFailing: &c.StillFailing, InspectionFixed: &c.Fixed,
		} {
			if value == result || value == change {
				*to += n
			}
		}
		counts[check] = c
	}
	return counts, rows.Err()
}

// InspectionResultRow is a result with its host and that of the run before.
type InspectionResultRow struct {
	InspectionResult
	HostID    string
	Hostname  string
	Collected map[string]int64
	// Previous is "" when the run before had not this check or host.
	Previous string
	Change   string
	// check is the place of the check in the run.
	check int64
}

// InspectionFilter selects results of a run. Checks are those the caller may
// see; empty fields match everything.
type InspectionFilter struct {
	Checks  []string
	Results []string
	Changes []string
	HostID  string
	// Query is a case-insensitive substring of the host's name.
	Query string
	PageOpts
}

// compare selects a row for each host in reach and check of the run, also for those
// that passed: which checks it had is in its definition. The columns are
// those of scanInspectionResult. checks, unless nil, are the ones to select.
func (r *InspectionsRepo) compare(ctx context.Context, reach HostReach, run *InspectionRun, checks []string) (string, []any, error) {
	prev, err := r.PreviousRun(ctx, run)
	if err != nil {
		return "", nil, err
	}
	before, first := map[string]bool{}, ""
	if prev != nil {
		first = InspectionFirst
		for _, c := range prev.Checks {
			before[c.Check] = true
		}
	}
	var list []string
	var args []any
	for i, c := range run.Checks {
		if checks == nil || slices.Contains(checks, c.Check) {
			list = append(list, `SELECT CAST(? AS TEXT) AS check_id, CAST(? AS BIGINT) AS pos, CAST(? AS BIGINT) AS was_there`)
			args = append(args, c.Check, i, boolInt(before[c.Check]))
		}
	}
	if len(list) == 0 {
		list = []string{`SELECT '' AS check_id, 0 AS pos, 0 AS was_there WHERE 1 = 0`}
	}
	reached, reachArgs := inspectedIn(reach, "h")
	args = append(append(args, run.PreviousID, run.ID), reachArgs...)
	//nolint:gosec // G202: constant fragments, values bound
	return `SELECT y.*, CASE
			WHEN previous = '' THEN '` + first + `'
			WHEN result = 'failed' AND previous = 'failed' THEN '` + InspectionStillFailing + `'
			WHEN result = 'failed' THEN '` + InspectionNewlyFailed + `'
			WHEN result = 'unknown' AND previous <> 'unknown' THEN '` + InspectionLost + `'
			WHEN previous = 'failed' AND result <> 'unknown' THEN '` + InspectionFixed + `'
			ELSE '' END AS change
		FROM (SELECT h.host_id, h.hostname, h.collected, c.check_id, c.pos,
			COALESCE(r.result, 'passed') AS result, COALESCE(r.reason, '') AS reason, COALESCE(r.reason_text, '') AS reason_text, COALESCE(r.findings, '') AS findings, COALESCE(r.findings_total, 0) AS total,
			CASE WHEN c.was_there = 0 OR ph.host_id IS NULL THEN '' ELSE COALESCE(p.result, 'passed') END AS previous
		FROM inspection_hosts h CROSS JOIN (` + strings.Join(list, ` UNION ALL `) + `) c
		LEFT JOIN inspection_results r ON r.run_id = h.run_id AND r.host_id = h.host_id AND r.check_id = c.check_id
		LEFT JOIN inspection_hosts ph ON ph.run_id = ? AND ph.host_id = h.host_id
		LEFT JOIN inspection_results p ON p.run_id = ph.run_id AND p.host_id = h.host_id AND p.check_id = c.check_id
		WHERE h.run_id = ?` + reached + `) y`, args, nil
}

func scanInspectionResult(s rowScanner) (*InspectionResultRow, error) {
	r := &InspectionResultRow{}
	var collected, reason, findings string
	if err := s.Scan(&r.HostID, &r.Hostname, &collected, &r.Check, &r.check, &r.Result, &r.Reason, &reason, &findings, &r.Total, &r.Previous, &r.Change); err != nil {
		return nil, err
	}
	err := errors.Join(json.Unmarshal([]byte(collected), &r.Collected), sentence.Load(reason, &r.ReasonText))
	if findings != "" {
		err = errors.Join(err, json.Unmarshal([]byte(findings), &r.Findings))
	}
	return r, err
}

// Results returns one page of the run's results on hosts in reach matching f, by the name of
// the host and in the order of the checks.
func (r *InspectionsRepo) Results(ctx context.Context, reach HostReach, run *InspectionRun, f InspectionFilter) ([]*InspectionResultRow, string, error) {
	if len(f.Checks) == 0 {
		return []*InspectionResultRow{}, "", nil
	}
	q, args, err := r.compare(ctx, reach, run, f.Checks)
	if err != nil {
		return nil, "", err
	}
	where, whereArgs := equal(" WHERE 1 = 1", nil, "host_id", f.HostID)
	for _, in := range []struct {
		col  string
		vals []string
	}{{"result", f.Results}, {"change", f.Changes}} {
		if len(in.vals) > 0 {
			list, a := inList(in.vals)
			where += ` AND ` + in.col + ` IN (` + list + `)`
			whereArgs = append(whereArgs, a...)
		}
	}
	where, whereArgs = anyLike(where, whereArgs, f.Query, []string{"hostname"})
	if f.Cursor != "" {
		key, err := decodeCursor(f.Cursor, 3)
		if err != nil {
			return nil, "", err
		}
		pos, err := keyInt(key[2])
		if err != nil {
			return nil, "", err
		}
		where += ` AND (hostname, host_id, pos) > (?, ?, ?)`
		whereArgs = append(whereArgs, key[0], key[1], pos)
	}
	//nolint:gosec // G202: constant fragments, values bound
	rows, next, err := queryPage(ctx, r.db, `SELECT * FROM (`+q+`) z`+where+` ORDER BY hostname, host_id, pos`, append(args, whereArgs...), f.Size(),
		scanInspectionResult, func(row *InspectionResultRow) []string { return []string{row.Hostname, row.HostID, intKey(row.check)} })
	if err != nil {
		return nil, "", fmt.Errorf("inspection_results: list: %w", err)
	}
	return rows, next, nil
}

// GoneHosts returns up to limit names of the hosts in reach that the run before had
// and this one has not, and counts them.
func (r *InspectionsRepo) GoneHosts(ctx context.Context, reach HostReach, run *InspectionRun, limit int) ([]string, int, error) {
	reached, args := inspectedIn(reach, "p")
	from := ` FROM inspection_hosts p WHERE p.run_id = ? AND NOT EXISTS (SELECT 1 FROM inspection_hosts h WHERE h.run_id = ? AND h.host_id = p.host_id)` + reached
	args = append([]any{run.PreviousID, run.ID}, args...)
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*)`+from, args...).Scan(&n); err != nil || n == 0 {
		return nil, 0, err
	}
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT p.hostname`+from+` ORDER BY p.hostname, p.host_id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, err
	}
	names, err := scanStrings(rows)
	return names, n, err
}
