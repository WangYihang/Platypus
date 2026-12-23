package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/sentence"
)

// Results of a check on a host.
const (
	InspectionPassed  = "passed"
	InspectionWarning = "warning"
	InspectionFailed  = "failed"
	// InspectionUnknown: the data does not say, so nobody may take it for
	// passed.
	InspectionUnknown       = "unknown"
	InspectionNotApplicable = "not_applicable"
)

// InspectionResults lists them.
var InspectionResults = []string{InspectionFailed, InspectionWarning, InspectionUnknown, InspectionPassed, InspectionNotApplicable}

// How a result differs from that of the run before.
const (
	InspectionNewlyFailed  = "newly_failed"
	InspectionStillFailing = "still_failing"
	InspectionFixed        = "fixed"
	InspectionLost         = "no_longer_known"
	// InspectionFirst: the run before had not this check, or not this host.
	InspectionFirst = "first"
)

// InspectionChanges lists them.
var InspectionChanges = []string{InspectionNewlyFailed, InspectionStillFailing, InspectionFixed, InspectionLost, InspectionFirst}

var (
	ErrTooManyInspections = errors.New("inspections: the project has too many")
	// ErrInspectionRunning: an inspection has one run at a time.
	ErrInspectionRunning = errors.New("inspections: it runs already")
	// ErrInspectionTaken: another server did the same hosts meanwhile.
	ErrInspectionTaken = errors.New("inspections: another server runs it")
)

// InspectionCheck is a check of an inspection with its parameters. Which
// ones a check has is for internal/inspections to say.
type InspectionCheck struct {
	Check string `json:"check" enums:"ssh_logins,ssh_keys,ssh_server,sudo,persistence,containers,credential_files,exposed_services,certificates,allowed_ports,disk,hardware,updates,package_sources,changed_files"`
	// MaxAgeHours: older data says nothing.
	MaxAgeHours int `json:"max_age_hours,omitempty"`
	// Severity from which on a finding fails; those below are a warning.
	Severity string `json:"severity,omitempty" enums:"critical,high,medium,low,info"`
	// Ports that may be reachable: 22, 8000-8100 or 53/udp.
	Ports []string `json:"ports,omitempty"`
	// Percent at which a disk is too full.
	Percent int `json:"percent,omitempty"`
}

// How often an inspection runs by itself.
const (
	EveryDay  = "day"
	EveryWeek = "week"
)

// InspectionSchedule says when an inspection runs by itself; empty: never.
type InspectionSchedule struct {
	Every string `json:"every,omitempty" enums:"day,week"`
	// Weekday is for every week.
	Weekday string `json:"weekday,omitempty" enums:"monday,tuesday,wednesday,thursday,friday,saturday,sunday"`
	// At is a time of the day, such as 03:00, in TimeZone.
	At string `json:"at,omitempty"`
	// TimeZone is a name of the IANA database, such as Europe/Berlin.
	TimeZone string `json:"time_zone,omitempty"`
}

// Inspection is a row of inspections. Times are Unix milliseconds.
type Inspection struct {
	ID        string
	ProjectID string
	Name      string
	Checks    []InspectionCheck
	Scope     AlertScope
	Schedule  InspectionSchedule
	// NextRunAt is 0 without a schedule.
	NextRunAt int64
	// OnlyNewFailures: channels hear only of runs in which something fails
	// that did not fail before.
	OnlyNewFailures bool
	CreatedBy       string
	CreatedAt       int64
	UpdatedBy       string
	UpdatedAt       int64
}

// InspectionCounts are the hosts by the result of one check. The rest
// passed.
type InspectionCounts struct {
	Failed        int `json:"failed,omitempty"`
	Warning       int `json:"warning,omitempty"`
	Unknown       int `json:"unknown,omitempty"`
	NotApplicable int `json:"not_applicable,omitempty"`
	// NewlyFailed and Fixed are against the run before.
	NewlyFailed  int `json:"newly_failed,omitempty"`
	StillFailing int `json:"still_failing,omitempty"`
	Fixed        int `json:"fixed,omitempty"`
}

// InspectionRun is a row of inspection_runs.
type InspectionRun struct {
	ID           string
	InspectionID string
	ProjectID    string
	Name         string
	Checks       []InspectionCheck
	Scope        AlertScope
	PreviousID   string
	// StartedBy is "" when the schedule did.
	StartedBy string
	StartedAt int64
	// FinishedAt is 0 while it runs. Error says why it was given up.
	FinishedAt int64
	Error      string
	Hosts      int
	// HostsFailed have at least one check that failed.
	HostsFailed int
	// Counts by check, once it is finished.
	Counts map[string]InspectionCounts
}

// InspectionFinding is what a check found.
type InspectionFinding struct {
	ID       string `json:"id"`
	Severity string `json:"severity,omitempty" enums:"critical,high,medium,low,info"`
	Title    string `json:"title"`
	// TitleText is the title by code, for a finding that the inspection made
	// itself and whose title is a sentence.
	TitleText sentence.Text `json:"title_text,omitempty"`
}

// InspectionResult is the result of a check on a host.
type InspectionResult struct {
	Check  string
	Result string
	// Reason says why it is not known, or what to mind.
	Reason string
	// ReasonText is Reason by code; what an older server stored has none.
	ReasonText sentence.Text
	Findings   []InspectionFinding
	Total      int
}

// InspectionHost is a host with what a run found on it.
type InspectionHost struct {
	HostID   string
	Hostname string
	// Collected is when the data was collected by kind, Unix seconds.
	Collected map[string]int64
	Results   []InspectionResult
}

// InspectionsRepo stores inspections and their runs (#470).
type InspectionsRepo struct{ db *sql.DB }

func (db *DB) Inspections() *InspectionsRepo { return &InspectionsRepo{db: db.DB} }

const inspectionCols = `id, project_id, name, checks, scope, schedule, next_run_at, only_new_failures, created_by, created_at, updated_by, updated_at`

func scanInspection(s rowScanner) (*Inspection, error) {
	i := &Inspection{}
	var checks, scope, schedule string
	if err := s.Scan(&i.ID, &i.ProjectID, &i.Name, &checks, &scope, &schedule, &i.NextRunAt, &i.OnlyNewFailures, &i.CreatedBy, &i.CreatedAt, &i.UpdatedBy, &i.UpdatedAt); err != nil {
		return nil, err
	}
	err := errors.Join(json.Unmarshal([]byte(checks), &i.Checks), json.Unmarshal([]byte(scope), &i.Scope))
	if schedule != "" {
		err = errors.Join(err, json.Unmarshal([]byte(schedule), &i.Schedule))
	}
	return i, err
}

// definition is the checks and the scope as they are stored.
func definition(checks []InspectionCheck, scope AlertScope) (string, string, error) {
	c, err := json.Marshal(checks)
	if err != nil {
		return "", "", err
	}
	s, err := json.Marshal(scope)
	return string(c), string(s), err
}

// column is the schedule as it is stored.
func (s InspectionSchedule) column() (string, error) {
	if s == (InspectionSchedule{}) {
		return "", nil
	}
	raw, err := json.Marshal(s)
	return string(raw), err
}

// Create stores a new inspection, unless the project has limit of them.
func (r *InspectionsRepo) Create(ctx context.Context, i *Inspection, limit int, by string, now time.Time) error {
	checks, scope, err := definition(i.Checks, i.Scope)
	if err != nil {
		return err
	}
	schedule, err := i.Schedule.column()
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	i.ID, i.CreatedBy, i.UpdatedBy, i.CreatedAt, i.UpdatedAt = id.String(), by, by, now.UnixMilli(), now.UnixMilli()
	res, err := r.db.ExecContext(ctx, `INSERT INTO inspections (`+inspectionCols+`)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM inspections WHERE project_id = ?) < ?`,
		i.ID, i.ProjectID, i.Name, checks, scope, schedule, i.NextRunAt, boolInt(i.OnlyNewFailures), by, i.CreatedAt, by, i.UpdatedAt, i.ProjectID, limit)
	if err != nil {
		return fmt.Errorf("inspections: create: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrTooManyInspections)
	}
	return nil
}

// Update stores what a user may change of i. Runs keep what they had, and
// the next run its time unless the schedule changes: the leader may have
// moved it since i was read.
func (r *InspectionsRepo) Update(ctx context.Context, i *Inspection, by string, now time.Time) error {
	checks, scope, err := definition(i.Checks, i.Scope)
	if err != nil {
		return err
	}
	schedule, err := i.Schedule.column()
	if err != nil {
		return err
	}
	i.UpdatedBy, i.UpdatedAt = by, now.UnixMilli()
	res, err := r.db.ExecContext(ctx, `UPDATE inspections SET name = ?, checks = ?, scope = ?,
		next_run_at = CASE WHEN schedule = ? THEN next_run_at ELSE CAST(? AS BIGINT) END, schedule = ?, only_new_failures = ?,
		updated_by = ?, updated_at = ? WHERE id = ?`,
		i.Name, checks, scope, schedule, i.NextRunAt, schedule, boolInt(i.OnlyNewFailures), by, i.UpdatedAt, i.ID)
	if err != nil {
		return fmt.Errorf("inspections: update: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// Get returns an inspection, or ErrNotFound.
func (r *InspectionsRepo) Get(ctx context.Context, id string) (*Inspection, error) {
	i, err := scanInspection(r.db.QueryRowContext(ctx, `SELECT `+inspectionCols+` FROM inspections WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("inspections: get: %w", err)
	}
	return i, nil
}

// List returns one page of the project's inspections, the oldest first.
func (r *InspectionsRepo) List(ctx context.Context, projectID string, page PageOpts) ([]*Inspection, string, error) {
	by := listOrder{name: "created", expr: "created_at", parse: anyKey(keyInt)}
	return inspectionPage(ctx, r.db, `SELECT `+inspectionCols+` FROM inspections WHERE project_id = ?`, projectID, by, page, scanInspection,
		func(i *Inspection) []string { return by.cursor(intKey(i.CreatedAt), i.ID) })
}

// inspectionPage is one page of what q, with one argument, selects.
func inspectionPage[T any](ctx context.Context, db *sql.DB, q, arg string, by listOrder, page PageOpts,
	scan func(rowScanner) (T, error), key func(T) []string,
) ([]T, string, error) {
	args := []any{arg}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	rows, next, err := queryPage(ctx, db, q+by.sql(), args, page.Size(), scan, key)
	if err != nil {
		return nil, "", fmt.Errorf("inspections: list: %w", err)
	}
	return rows, next, nil
}

// Delete removes an inspection with its runs, one run at a time: each may
// have a row per host and check.
func (r *InspectionsRepo) Delete(ctx context.Context, id string) error {
	if _, err := r.deleteRuns(ctx, `inspection_id = ?`, id); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM inspections WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("inspections: delete: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// DeleteRunsOlderThan removes the runs that finished before cutoff.
func (r *InspectionsRepo) DeleteRunsOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.deleteRuns(ctx, `finished_at < ?`, cutoff.UnixMilli())
}

func (r *InspectionsRepo) deleteRuns(ctx context.Context, where string, arg any) (int64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM inspection_runs WHERE `+where, arg) //nolint:gosec // G202: constant fragments
	if err != nil {
		return 0, fmt.Errorf("inspection_runs: old: %w", err)
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return 0, fmt.Errorf("inspection_runs: old: %w", err)
	}
	for i, id := range ids {
		if _, err := r.db.ExecContext(ctx, `DELETE FROM inspection_runs WHERE id = ?`, id); err != nil {
			return int64(i), fmt.Errorf("inspection_runs: delete: %w", err)
		}
	}
	return int64(len(ids)), nil
}
