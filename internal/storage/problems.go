package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Problem is something on a host that is broken: a thing (Item) and what is
// wrong with it (Problem). Only kinds that IsHealthKind have some.
type Problem struct {
	HostID    string
	ProjectID string
	Kind      string
	// Item names the thing for ever, Name is what people read.
	Item     string
	Name     string
	Problem  string
	Severity string
	Title    string
	Detail   string
	// FirstSeen and SeenAt are of the collections, in Unix seconds.
	FirstSeen int64
	SeenAt    int64
	// Expected is the mark that covers it, nil without one.
	Expected *ExpectedProblem
	// Hostname is what ListProblems fills in.
	Hostname string
}

// Key tells a problem from the others of its host and kind.
func (p *Problem) Key() string { return p.Item + " " + p.Problem }

// ExpectedProblem says that a problem is known and no reason to act.
type ExpectedProblem struct {
	// HostID is empty when it is so on every host of the project.
	HostID   string
	Note     string
	MarkedBy string
	MarkedAt int64
}

// ProblemsRepo reads host_problems and marks some as expected.
type ProblemsRepo struct{ db *Pool }

func (db *DB) Problems() *ProblemsRepo { return &ProblemsRepo{db: db.Pool} }

// expectedJoin adds the mark e that covers problem p, that of the host before
// that of the project.
const expectedJoin = `
	LEFT JOIN expected_problems e ON e.project_id = p.project_id AND e.kind = p.kind AND e.item = p.item AND e.problem = p.problem
	 AND e.severity_rank <= p.severity_rank AND e.host_id = (
		SELECT MAX(x.host_id) FROM expected_problems x
		 WHERE x.project_id = p.project_id AND x.kind = p.kind AND x.item = p.item AND x.problem = p.problem
		   AND x.host_id IN ('', p.host_id) AND x.severity_rank <= p.severity_rank)`

const problemCols = `p.host_id, p.project_id, p.kind, p.item, p.name, p.problem, p.severity, p.title, p.detail, p.first_seen_unix, p.seen_at_unix,
	e.host_id, COALESCE(e.note, ''), COALESCE(e.marked_by, ''), COALESCE(e.marked_at_unix, 0)`

func scanProblem(row rowScanner, extra ...any) (*Problem, error) {
	p, host, e := &Problem{}, sql.NullString{}, ExpectedProblem{}
	err := row.Scan(append([]any{
		&p.HostID, &p.ProjectID, &p.Kind, &p.Item, &p.Name, &p.Problem, &p.Severity, &p.Title, &p.Detail, &p.FirstSeen, &p.SeenAt,
		&host, &e.Note, &e.MarkedBy, &e.MarkedAt,
	}, extra...)...)
	if host.Valid {
		e.HostID = host.String
		p.Expected = &e
	}
	return p, err
}

func problemID(hostID, kind, item, problem string) string {
	return hostID + ":" + kind + ":" + problem + ":" + item
}

// replaceProblems makes problems those of the host and kind.
func replaceProblems(ctx context.Context, tx *sql.Tx, kind string, snap *HostSnapshot, problems []*Problem) error {
	since := map[string]int64{}
	rows, err := tx.QueryContext(ctx, `SELECT id, first_seen_unix FROM host_problems WHERE host_id = ? AND kind = ?`, snap.HostID, kind)
	if err != nil {
		return fmt.Errorf("host_problems: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return fmt.Errorf("host_problems: %w", err)
		}
		since[id] = at
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("host_problems: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM host_problems WHERE host_id = ? AND kind = ?`, snap.HostID, kind); err != nil {
		return fmt.Errorf("host_problems: delete: %w", err)
	}
	values := make([][]any, len(problems))
	for i, p := range problems {
		id := problemID(snap.HostID, kind, p.Item, p.Problem)
		first := snap.CollectedAtUnix
		if at, ok := since[id]; ok {
			first = at
		}
		values[i] = []any{
			id, snap.HostID, snap.ProjectID, kind, p.Item, p.Problem, p.Severity, severityRank(p.Severity),
			plainText(p.Name), plainText(p.Title), plainText(p.Detail), first, snap.CollectedAtUnix,
		}
	}
	_, err = insertRows(ctx, tx, "host_problems", `id, host_id, project_id, kind, item, problem, severity, severity_rank,
		name, title, detail, first_seen_unix, seen_at_unix`, "ON CONFLICT DO NOTHING", values)
	return err
}

// OfHost returns the problems of a kind on a host, the worst first.
func (r *ProblemsRepo) OfHost(ctx context.Context, hostID, kind string) ([]*Problem, error) {
	out, err := queryRows(ctx, r.db, `SELECT `+problemCols+` FROM host_problems p`+expectedJoin+`
		WHERE p.host_id = ? AND p.kind = ? ORDER BY p.severity_rank, p.id`, []any{hostID, kind}, 0,
		func(row rowScanner) (*Problem, error) { return scanProblem(row) })
	if err != nil {
		return nil, fmt.Errorf("host_problems: %w", err)
	}
	return out, nil
}

// ProblemFilter selects problems of a project. Empty fields match everything.
type ProblemFilter struct {
	ProjectID  string
	HostID     string
	Kinds      []string
	Severities []string
	Scope      AlertScope
	// Query is a case-insensitive part of the thing, the title, the detail or
	// the host's name.
	Query string
	// OrProblems are those that Query finds as well as its text, such as
	// "hardware.raid_degraded": the UI has the titles in other languages.
	OrProblems []string
	SortOpts
}

// problemsFrom are the problems of hosts that are in use, as long as the policy
// in effect collects their kind.
var problemsFrom = ` FROM (SELECT l.* FROM host_problems l` + policyJoin + `
	 WHERE l.project_id = ? AND COALESCE(hp.mode, pp.mode, '') <> '` + InventoryModeDisabled + `'
	   AND CASE l.kind ` + kindCollected(true) + ` ELSE 0 END = 1) p` + expectedJoin + `
	JOIN hosts ON hosts.id = p.host_id AND hosts.archived_at IS NULL AND hosts.approval_status = 'approved'`

func (f ProblemFilter) from(reach HostReach) (string, []any) {
	where, args := equal("", []any{f.ProjectID}, "p.host_id", f.HostID)
	for _, in := range [...]struct {
		col  string
		vals []string
	}{{"p.kind", f.Kinds}, {"p.severity", f.Severities}} {
		if len(in.vals) > 0 {
			list, vals := inList(in.vals)
			where += ` AND ` + in.col + ` IN (` + list + `)`
			args = append(args, vals...)
		}
	}
	scope, scopeArgs := f.Scope.sql()
	where, args = where+scope, append(args, scopeArgs...)
	like, args := anyLike("", args, f.Query, []string{"p.name", "p.title", "p.detail", hostNameExpr})
	if like != "" && len(f.OrProblems) > 0 {
		list, vals := inList(f.OrProblems)
		like = strings.TrimSuffix(like, ")") + ` OR p.kind || '.' || p.problem IN (` + list + `))`
		args = append(args, vals...)
	}
	reached, reachArgs := reach.ofRows("p")
	return problemsFrom + ` WHERE 1 = 1` + where + like + reached, append(args, reachArgs...)
}

// List returns one page of a project's problems, the worst first and of those
// the newest. expected is for those that are marked, else they are left out.
func (r *ProblemsRepo) List(ctx context.Context, reach HostReach, f ProblemFilter, expected bool, page PageOpts) ([]*Problem, string, error) {
	by, err := pickOrder(f.SortOpts,
		listOrder{name: "severity", expr: "worst", parse: anyKey(keyInt)},
		listOrder{name: "since", expr: "first_seen_unix", parse: anyKey(keyInt)})
	if err != nil {
		return nil, "", err
	}
	from, args := f.from(reach)
	if !expected {
		from += ` AND e.host_id IS NULL`
	}
	// worst is one number for both: a time in seconds has 11 digits at most.
	q := `SELECT * FROM (SELECT ` + strings.ReplaceAll(problemCols, "e.host_id,", "e.host_id AS marked_on,") + `, ` + hostNameExpr + ` AS hostname,
		p.id AS id, p.severity_rank * 100000000000 - p.first_seen_unix AS worst` + from + `) found`
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` WHERE ` + after
		args = append(args, afterArgs...)
	}
	type row struct {
		*Problem
		id    string
		worst int64
	}
	rows, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(),
		func(s rowScanner) (row, error) {
			var out row
			var name string
			p, err := scanProblem(s, &name, &out.id, &out.worst)
			p.Hostname, out.Problem = name, p
			return out, err
		},
		func(p row) []string {
			if by.name == "since" {
				return by.cursor(intKey(p.FirstSeen), p.id)
			}
			return by.cursor(intKey(p.worst), p.id)
		})
	if err != nil {
		return nil, "", fmt.Errorf("host_problems: list: %w", err)
	}
	out := make([]*Problem, len(rows))
	for i, p := range rows {
		out[i] = p.Problem
	}
	return out, next, nil
}

// ProblemCounts are over all pages of a list.
type ProblemCounts struct {
	Severities SeverityCounts
	Kinds      map[string]int
	Hosts      int
	// Expected are marked and in none of the others.
	Expected int
}

// Count counts the problems that match f.
func (r *ProblemsRepo) Count(ctx context.Context, reach HostReach, f ProblemFilter) (*ProblemCounts, error) {
	from, args := f.from(reach)
	out := &ProblemCounts{Kinds: map[string]int{}}
	bySeverity := map[string]int{}
	//nolint:gosec // G202: constant fragments, values bound
	if _, err := queryRows(ctx, r.db, `SELECT p.kind, p.severity, CASE WHEN e.host_id IS NULL THEN 0 ELSE 1 END AS marked, COUNT(*)`+from+`
		GROUP BY p.kind, p.severity, CASE WHEN e.host_id IS NULL THEN 0 ELSE 1 END`, args, 0, func(row rowScanner) (n int, err error) {
		var kind, severity string
		var marked int
		if err := row.Scan(&kind, &severity, &marked, &n); err != nil {
			return 0, err
		}
		if marked == 1 {
			out.Expected += n
			return n, nil
		}
		bySeverity[severity] += n
		out.Kinds[kind] += n
		return n, nil
	}); err != nil {
		return nil, fmt.Errorf("host_problems: count: %w", err)
	}
	for severity, n := range bySeverity {
		if at := out.Severities.of(severity); at != nil {
			*at = n
		}
	}
	//nolint:gosec // G202: constant fragments, values bound
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT p.host_id)`+from+` AND e.host_id IS NULL`, args...).Scan(&out.Hosts); err != nil {
		return nil, fmt.Errorf("host_problems: count hosts: %w", err)
	}
	return out, nil
}

// ProblemRef names a problem on a host, or, without HostID, on all of the project.
type ProblemRef struct {
	ProjectID, HostID, Kind, Item, Problem string
}

// Expect marks a problem that is there now as expected, and has the alert rules
// look again. ErrNotFound: it is not there.
func (r *ProblemsRepo) Expect(ctx context.Context, ref ProblemRef, note, by string, at time.Time) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		where, args := ref.where()
		var rank sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MIN(severity_rank) FROM `+ref.table()+` WHERE `+where, args...).Scan(&rank); err != nil {
			return fmt.Errorf("host_problems: %w", err)
		}
		if !rank.Valid {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO expected_problems (project_id, host_id, kind, item, problem, severity_rank, note, marked_by, marked_at_unix)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(project_id, kind, item, problem, host_id) DO UPDATE SET
				severity_rank = excluded.severity_rank, note = excluded.note, marked_by = excluded.marked_by, marked_at_unix = excluded.marked_at_unix`,
			ref.ProjectID, ref.HostID, ref.Kind, ref.Item, ref.Problem, rank.Int64, note, by, at.Unix()); err != nil {
			return fmt.Errorf("expected_problems: %w", err)
		}
		return ref.lookAgain(ctx, tx)
	})
}

// Unexpect takes such a mark back. ErrNotFound: there is none.
func (r *ProblemsRepo) Unexpect(ctx context.Context, ref ProblemRef) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `DELETE FROM expected_problems WHERE project_id = ? AND host_id = ? AND kind = ? AND item = ? AND problem = ?`,
			ref.ProjectID, ref.HostID, ref.Kind, ref.Item, ref.Problem)
		if err != nil {
			return fmt.Errorf("expected_problems: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return ref.lookAgain(ctx, tx)
	})
}

// table is where the problems p of the kind are, both with the same columns.
func (ref ProblemRef) table() string {
	if ref.Kind == InventoryKindVulnerabilities {
		return hostVulnerabilities + ` p`
	}
	return "host_problems"
}

func (ref ProblemRef) where() (string, []any) {
	return equal(`project_id = ? AND kind = ? AND item = ? AND problem = ?`,
		[]any{ref.ProjectID, ref.Kind, ref.Item, ref.Problem}, "host_id", ref.HostID)
}

// lookAgain has the alert rules evaluate the hosts with the problem.
func (ref ProblemRef) lookAgain(ctx context.Context, tx *sql.Tx) error {
	where, args := ref.where()
	//nolint:gosec // G202: constant fragments, values bound
	_, err := tx.ExecContext(ctx, `UPDATE alert_sources SET rev = rev + 1 WHERE source = ? AND host_id IN (SELECT host_id FROM `+ref.table()+` WHERE `+where+`)`,
		slices.Insert(args, 0, any(ref.Kind))...)
	if err != nil {
		return fmt.Errorf("alert_sources: %w", err)
	}
	return nil
}

// ProblemCoverage says for how many hosts it is known what is broken.
type ProblemCoverage struct {
	Kind string
	// Checked by the last attempt, Failed: it did not work, so what is known may
	// be old, Never: nothing was collected so far.
	Checked, Failed, Never int
}

// Coverage counts the hosts of a project by how the last collection of each
// health kind went. Where the policy switches a kind off a host does not count, nor
// one without a check for backups.
func (r *ProblemsRepo) Coverage(ctx context.Context, reach HostReach, projectID string) ([]ProblemCoverage, error) {
	reached, reachArgs := reach.ofHosts()
	args := append([]any{projectID}, reachArgs...)
	var out []ProblemCoverage
	for _, c := range inventoryPolicyColumns {
		if !IsHealthKind(c.kind) {
			continue
		}
		n := ProblemCoverage{Kind: c.kind}
		on := `COALESCE(hp.` + c.column + `, pp.` + c.column + `, 1) = 1`
		if c.kind == InventoryKindBackups {
			on += ` AND EXISTS (SELECT 1 FROM backup_checks c WHERE c.project_id = l.project_id AND ` + backupAppliesTo("l.host_id") + `)`
		}
		//nolint:gosec // G202: constant fragments, values bound
		if err := r.db.QueryRowContext(ctx, `SELECT
				COALESCE(SUM(CASE WHEN s.last_success_unix > 0 AND s.last_error = '' THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN s.last_success_unix > 0 AND s.last_error <> '' THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN COALESCE(s.last_success_unix, 0) = 0 THEN 1 ELSE 0 END), 0)
			  FROM (SELECT id AS host_id, project_id FROM hosts WHERE project_id = ? AND archived_at IS NULL AND approval_status = 'approved'`+reached+`) l`+policyJoin+`
			  LEFT JOIN host_inventory_status s ON s.host_id = l.host_id AND s.kind = ?
			 WHERE COALESCE(hp.mode, pp.mode, '') <> '`+InventoryModeDisabled+`' AND `+on, slices.Concat(args, []any{c.kind})...).
			Scan(&n.Checked, &n.Failed, &n.Never); err != nil {
			return nil, fmt.Errorf("host_problems: coverage: %w", err)
		}
		out = append(out, n)
	}
	return out, nil
}
