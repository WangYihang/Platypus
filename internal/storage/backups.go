package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// MaxBackupChecks is how many checks a project may have.
const MaxBackupChecks = 50

// ErrTooManyBackupChecks: the project has MaxBackupChecks.
var ErrTooManyBackupChecks = errors.New("backup_checks: the project has too many")

// BackupCheck says what backup is expected on hosts of a project.
type BackupCheck struct {
	ID        string `json:"id"`
	ProjectID string `json:"-"`
	Name      string `json:"name"`
	// Path or Unit is set, the other is empty.
	Path string `json:"path,omitempty" jsonschema:"Where the backups are; may have * and ?, which stay within a name."`
	Unit string `json:"unit,omitempty" jsonschema:"In place of a path: the systemd service or timer that makes the backup."`
	// Tag has the hosts it applies to: a key, or key=value. Empty: all hosts.
	Tag       string `json:"tag,omitempty" jsonschema:"Applies to the hosts with this tag, a key or key=value; missing: to all hosts of the project."`
	MaxAgeSec int64  `json:"max_age_sec" jsonschema:"The newest file, or the last good run, may be this old."`
	MinSize   int64  `json:"min_size,omitempty" jsonschema:"The newest file must have at least this many bytes."`
	// AgeOnly: the size says nothing, as with a file that only marks a run.
	AgeOnly       bool   `json:"age_only,omitempty" jsonschema:"The size is not judged."`
	UpdatedAtUnix int64  `json:"updated_at_unix"`
	UpdatedBy     string `json:"updated_by,omitempty"`
}

// Target is the path or unit.
func (c *BackupCheck) Target() string { return c.Path + c.Unit }

const backupCheckCols = `c.id, c.project_id, c.name, c.path, c.unit, c.tag_key, c.tag_value, c.max_age_sec, c.min_size, c.age_only, c.updated_at_unix, c.updated_by`

func scanBackupCheck(row rowScanner, extra ...any) (*BackupCheck, error) {
	c := &BackupCheck{}
	var value string
	var ageOnly int
	err := row.Scan(append([]any{
		&c.ID, &c.ProjectID, &c.Name, &c.Path, &c.Unit, &c.Tag, &value, &c.MaxAgeSec, &c.MinSize, &ageOnly, &c.UpdatedAtUnix, &c.UpdatedBy,
	}, extra...)...)
	if value != "" {
		c.Tag += "=" + value
	}
	c.AgeOnly = ageOnly == 1
	return c, err
}

// backupAppliesTo is the condition that check c applies to the host whose id is
// the expression host, of the check's project.
func backupAppliesTo(host string) string {
	return `(c.tag_key = '' OR EXISTS (SELECT 1 FROM host_tags bt WHERE bt.host_id = ` + host + `
		AND bt.key = c.tag_key AND (c.tag_value = '' OR bt.value = c.tag_value)))`
}

// backupHosts joins each check c with the hosts it applies to.
var backupHosts = ` FROM backup_checks c JOIN hosts ON hosts.project_id = c.project_id AND hosts.archived_at IS NULL
	AND hosts.approval_status = 'approved' AND ` + backupAppliesTo("hosts.id")

// backupResults adds the host's last result i and when it was, in a.
const backupResults = ` LEFT JOIN host_audits a ON a.host_id = hosts.id AND a.kind = '` + InventoryKindBackups + `'
	LEFT JOIN host_audit_items i ON i.host_id = hosts.id AND i.kind = '` + InventoryKindBackups + `' AND i.name = c.id`

// BackupStale is the state of a check that was good, but was not looked at for
// backupFresh: that it is good now nobody knows. A host may be offline for long.
const (
	BackupStale = "stale"
	backupFresh = 24 * time.Hour
)

// backupState is the state of a result, "" before the host was looked at.
func backupState() string {
	return fmt.Sprintf(`CASE WHEN i.type = 'good' AND a.collected_at_unix < %d THEN '`+BackupStale+`' ELSE COALESCE(i.type, '') END`,
		time.Now().Add(-backupFresh).Unix())
}

// BackupsRepo stores the backup checks of projects and what they found.
type BackupsRepo struct{ db *sql.DB }

func (db *DB) Backups() *BackupsRepo { return &BackupsRepo{db: db.DB} }

// Checks returns the checks of a project by name.
func (r *BackupsRepo) Checks(ctx context.Context, projectID string) ([]*BackupCheck, error) {
	out, err := queryRows(ctx, r.db, `SELECT `+backupCheckCols+` FROM backup_checks c WHERE c.project_id = ? ORDER BY c.name, c.id`,
		[]any{projectID}, 0, func(row rowScanner) (*BackupCheck, error) { return scanBackupCheck(row) })
	if err != nil {
		return nil, fmt.Errorf("backup_checks: %w", err)
	}
	return out, nil
}

// Check returns a check of the project, or ErrNotFound.
func (r *BackupsRepo) Check(ctx context.Context, projectID, id string) (*BackupCheck, error) {
	c, err := scanBackupCheck(r.db.QueryRowContext(ctx, `SELECT `+backupCheckCols+` FROM backup_checks c WHERE c.project_id = ? AND c.id = ?`, projectID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("backup_checks: %w", err)
	}
	return c, nil
}

// Save stores a check, a new one if it has no ID, which it then gets.
func (r *BackupsRepo) Save(ctx context.Context, c *BackupCheck) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		tag := ParseTagFilter(c.Tag)
		values := []any{c.Name, c.Path, c.Unit, tag.Key, tag.Value, c.MaxAgeSec, c.MinSize, boolInt(c.AgeOnly), c.UpdatedAtUnix, c.UpdatedBy}
		if c.ID == "" {
			return addBackupCheck(ctx, tx, c, values)
		}
		var target string
		err := tx.QueryRowContext(ctx, `SELECT path || unit FROM backup_checks WHERE project_id = ? AND id = ?`, c.ProjectID, c.ID).Scan(&target)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("backup_checks: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE backup_checks SET name = ?, path = ?, unit = ?, tag_key = ?, tag_value = ?, max_age_sec = ?,
			min_size = ?, age_only = ?, updated_at_unix = ?, updated_by = ? WHERE id = ?`, append(values, c.ID)...); err != nil {
			return fmt.Errorf("backup_checks: update: %w", err)
		}
		if target != c.Target() {
			return forgetBackupCheck(ctx, tx, c.ID)
		}
		return dropBackupProblems(ctx, tx, c.ID, ` AND NOT EXISTS (SELECT 1 FROM backup_checks c WHERE c.id = host_problems.item AND `+backupAppliesTo("host_problems.host_id")+`)`)
	})
}

func addBackupCheck(ctx context.Context, tx *sql.Tx, c *BackupCheck, values []any) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM backup_checks WHERE project_id = ?`, c.ProjectID).Scan(&n); err != nil {
		return fmt.Errorf("backup_checks: count: %w", err)
	}
	if n >= MaxBackupChecks {
		return ErrTooManyBackupChecks
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	c.ID = id.String()
	if _, err := tx.ExecContext(ctx, `INSERT INTO backup_checks (name, path, unit, tag_key, tag_value, max_age_sec, min_size, age_only,
		updated_at_unix, updated_by, id, project_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(values, c.ID, c.ProjectID)...); err != nil {
		return fmt.Errorf("backup_checks: insert: %w", err)
	}
	return nil
}

// Delete deletes a check with its history and its problems. ErrNotFound: the
// project has no such check.
func (r *BackupsRepo) Delete(ctx context.Context, projectID, id string) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `DELETE FROM backup_checks WHERE project_id = ? AND id = ?`, projectID, id)
		if err != nil {
			return fmt.Errorf("backup_checks: delete: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM expected_problems WHERE project_id = ? AND kind = ? AND item = ?`,
			projectID, InventoryKindBackups, id); err != nil {
			return fmt.Errorf("expected_problems: %w", err)
		}
		return forgetBackupCheck(ctx, tx, id)
	})
}

// forgetBackupCheck forgets what a check found on all hosts, but for its files.
func forgetBackupCheck(ctx context.Context, tx *sql.Tx, checkID string) error {
	const items = ` FROM host_audit_items WHERE kind = '` + InventoryKindBackups + `' AND name = ?`
	// Without the hash the next collection writes all items again.
	if _, err := tx.ExecContext(ctx, `UPDATE host_audits SET content_hash = '' WHERE kind = ? AND host_id IN (SELECT host_id`+items+`)`,
		InventoryKindBackups, checkID); err != nil {
		return fmt.Errorf("host_audits: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE`+items, checkID); err != nil {
		return fmt.Errorf("host_audit_items: %w", err)
	}
	return dropBackupProblems(ctx, tx, checkID, "")
}

// dropBackupProblems forgets the problems of a check that where, a constant,
// selects, and has the alert rules look at their hosts again. The hosts may be
// offline, so it does not wait for the next collection.
func dropBackupProblems(ctx context.Context, tx *sql.Tx, checkID, where string) error {
	from := ` FROM host_problems WHERE kind = ? AND item = ?` + where
	args := []any{InventoryKindBackups, checkID}
	//nolint:gosec // G202: constant fragments, values bound
	if _, err := tx.ExecContext(ctx, `UPDATE alert_sources SET rev = rev + 1 WHERE source = ? AND host_id IN (SELECT host_id`+from+`)`,
		slices.Insert(slices.Clone(args), 0, any(InventoryKindBackups))...); err != nil {
		return fmt.Errorf("alert_sources: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE`+from, args...); err != nil {
		return fmt.Errorf("host_problems: %w", err)
	}
	return nil
}

// Hosts returns when, in Unix seconds, the checks of each host were last changed,
// for the hosts that any applies to, or of the one with hostID. A host that has
// results but no check any more is there with 0: the next collection forgets them.
func (r *BackupsRepo) Hosts(ctx context.Context, hostID string) (map[string]int64, error) {
	where, args := equal("", nil, "hosts.id", hostID)
	left, leftArgs := equal("", nil, "host_id", hostID)
	out := map[string]int64{}
	_, err := queryRows(ctx, r.db, `SELECT hosts.id, MAX(c.updated_at_unix)`+backupHosts+where+` GROUP BY hosts.id
		UNION ALL SELECT DISTINCT host_id, 0 FROM host_audit_items WHERE kind = '`+InventoryKindBackups+`'`+left, append(args, leftArgs...), 0,
		func(row rowScanner) (struct{}, error) {
			var id string
			var at int64
			err := row.Scan(&id, &at)
			out[id] = max(out[id], at)
			return struct{}{}, err
		})
	if err != nil {
		return nil, fmt.Errorf("backup_checks: hosts: %w", err)
	}
	return out, nil
}

// BackupResult is how a check went on a host.
type BackupResult struct {
	Check    *BackupCheck
	HostID   string
	Hostname string
	// State is the AuditItem.Type or BackupStale, and Details its JSON. All are
	// empty before the host was looked at.
	State         string
	Details       json.RawMessage
	CheckedAtUnix int64
}

func scanBackupResult(row rowScanner, extra ...any) (*BackupResult, error) {
	out := &BackupResult{}
	var details string
	c, err := scanBackupCheck(row, append([]any{&out.HostID, &out.Hostname, &out.State, &details, &out.CheckedAtUnix}, extra...)...)
	out.Check = c
	if details != "" {
		out.Details = json.RawMessage(details)
	}
	return out, err
}

func backupResultCols() string {
	return backupCheckCols + `, hosts.id AS host_id, ` + hostNameExpr + ` AS hostname, ` + backupState() + ` AS state, COALESCE(i.details, '') AS details,
		CASE WHEN i.type IS NULL THEN 0 ELSE a.collected_at_unix END AS checked_at`
}

// OfHost returns the checks that apply to a host, by name.
func (r *BackupsRepo) OfHost(ctx context.Context, hostID string) ([]*BackupResult, error) {
	out, err := queryRows(ctx, r.db, `SELECT `+backupResultCols()+backupHosts+backupResults+` WHERE hosts.id = ? ORDER BY c.name, c.id`,
		[]any{hostID}, 0, func(row rowScanner) (*BackupResult, error) { return scanBackupResult(row) })
	if err != nil {
		return nil, fmt.Errorf("backup_checks: of host: %w", err)
	}
	return out, nil
}

// OfCheck returns one page of the hosts that a check applies to, in the order of
// states, or only those of the state only, unless it is nil.
func (r *BackupsRepo) OfCheck(ctx context.Context, reach HostReach, checkID string, states []string, only *string, page PageOpts) ([]*BackupResult, string, error) {
	var place strings.Builder
	place.WriteString(`CASE state`)
	for i, s := range states {
		fmt.Fprintf(&place, ` WHEN '%s' THEN %d`, s, i)
	}
	by := listOrder{name: "state", expr: "place", parse: anyKey(keyInt)}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	reached, reachArgs := reach.ofHosts()
	q := `SELECT * FROM (SELECT found.*, ` + place.String() + ` ELSE ` + strconv.Itoa(len(states)) + ` END AS place, host_id AS id FROM (SELECT ` +
		strings.Replace(backupResultCols(), "c.id,", "c.id AS check_id,", 1) + backupHosts + backupResults + ` WHERE c.id = ?` + reached + `) found) placed WHERE 1 = 1`
	args := append([]any{checkID}, reachArgs...)
	if only != nil {
		q, args = q+` AND state = ?`, append(args, *only)
	}
	if after != "" {
		q, args = q+` AND `+after, append(args, afterArgs...)
	}
	type row struct {
		*BackupResult
		place int64
	}
	rows, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(), func(s rowScanner) (row, error) {
		var out row
		var id string
		found, err := scanBackupResult(s, &out.place, &id)
		out.BackupResult = found
		return out, err
	}, func(v row) []string { return by.cursor(intKey(v.place), v.HostID) })
	if err != nil {
		return nil, "", fmt.Errorf("backup_checks: hosts of a check: %w", err)
	}
	out := make([]*BackupResult, len(rows))
	for i, v := range rows {
		out[i] = v.BackupResult
	}
	return out, next, nil
}

// Counts returns on how many hosts each check of a project has which state.
func (r *BackupsRepo) Counts(ctx context.Context, reach HostReach, projectID string) (map[string]map[string]int, error) {
	reached, reachArgs := reach.ofHosts()
	out := map[string]map[string]int{}
	_, err := queryRows(ctx, r.db, `SELECT id, state, COUNT(*) FROM (SELECT c.id AS id, `+backupState()+` AS state`+backupHosts+backupResults+`
		WHERE c.project_id = ?`+reached+`) found GROUP BY id, state`, append([]any{projectID}, reachArgs...), 0, func(row rowScanner) (n int, err error) {
		var id, state string
		if err := row.Scan(&id, &state, &n); err != nil {
			return 0, err
		}
		if out[id] == nil {
			out[id] = map[string]int{}
		}
		out[id][state] = n
		return n, nil
	})
	if err != nil {
		return nil, fmt.Errorf("backup_checks: count: %w", err)
	}
	return out, nil
}

// BackupFile is a newest file of a check, or a good run of a unit.
type BackupFile struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	MadeAtUnix int64  `json:"made_at_unix"`
	id         string
}

// AddFiles records the newest files on a host, by check. Known ones stay as they are.
func (r *BackupsRepo) AddFiles(ctx context.Context, hostID string, files map[string]BackupFile) error {
	if len(files) == 0 {
		return nil
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		for check, f := range files {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			// The check may be deleted by now.
			if _, err := tx.ExecContext(ctx, `INSERT INTO backup_files (id, host_id, check_id, path, size, made_at_unix)
				SELECT ?, ?, id, ?, ?, ? FROM backup_checks WHERE id = ? ON CONFLICT DO NOTHING`,
				id.String(), hostID, plainText(f.Path), f.Size, f.MadeAtUnix, check); err != nil {
				return fmt.Errorf("backup_files: %w", err)
			}
		}
		return nil
	})
}

// Files returns one page of the files that a check found on a host, the newest
// first.
func (r *BackupsRepo) Files(ctx context.Context, hostID, checkID string, page PageOpts) ([]*BackupFile, string, error) {
	after, args, err := afterKeyID(page.Cursor, "made_at_unix", "id", keyInt)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		after = ` AND ` + after
	}
	files, next, err := queryPage(ctx, r.db, `SELECT id, path, size, made_at_unix FROM backup_files WHERE host_id = ? AND check_id = ?`+after+`
		ORDER BY made_at_unix DESC, id DESC`, append([]any{hostID, checkID}, args...), page.Size(), func(row rowScanner) (*BackupFile, error) {
		f := &BackupFile{}
		return f, row.Scan(&f.id, &f.Path, &f.Size, &f.MadeAtUnix)
	}, func(f *BackupFile) []string { return []string{intKey(f.MadeAtUnix), f.id} })
	if err != nil {
		return nil, "", fmt.Errorf("backup_files: %w", err)
	}
	return files, next, nil
}

// DeleteBefore deletes the files made before cutoff, in Unix seconds, but for the
// last one of each check on a host.
func (r *BackupsRepo) DeleteBefore(ctx context.Context, cutoff int64, batch int) (int64, error) {
	return deleteWhere(ctx, r.db, "backup_files", `made_at_unix < ? AND EXISTS (SELECT 1 FROM backup_files n
		WHERE n.host_id = backup_files.host_id AND n.check_id = backup_files.check_id AND n.made_at_unix > backup_files.made_at_unix)`, []any{cutoff}, batch)
}
