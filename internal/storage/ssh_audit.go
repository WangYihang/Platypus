package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Kinds of host_ssh_keys rows.
const (
	SSHKeyAuthorized = "authorized"
	SSHKeyHost       = "host"
)

// SSHKeyOption is one option before a key in an authorized_keys file.
// Known is false for one OpenSSH does not know.
type SSHKeyOption struct {
	Name  string  `json:"name"`
	Value *string `json:"value,omitempty"`
	Known bool    `json:"known"`
}

// SSHKey is one public key of a host's SSH audit: an authorized key of
// an account, or one of the host's own keys (User empty, Line 0).
type SSHKey struct {
	HostID    string
	ProjectID string
	// Hostname is joined from hosts when keys are read.
	Hostname string
	// Seq orders a host's keys as collected.
	Seq         int64
	Kind        string
	User        string
	Path        string
	Line        int64
	KeyType     string
	Bits        int64
	Fingerprint string
	Comment     string
	Options     []SSHKeyOption
	// Truncated: the options or the comment were cut by the collector.
	Truncated bool
}

// SSHFinding is a finding of a host's SSH audit.
type SSHFinding struct {
	SecurityFinding
	Confidence string
}

// SharedKey is how many other hosts of the project have a key.
type SharedKey struct {
	Hosts int
	// Example is the hostname of one of them.
	Example string
}

// SharedKeys are the keys other hosts have too, by SSHKey kind and
// fingerprint.
type SharedKeys map[string]map[string]SharedKey

// SSHAuditRepo stores each host's SSH audit: its snapshot, its keys and
// its findings (#444).
type SSHAuditRepo struct {
	db *sql.DB
}

func (db *DB) SSHAudits() *SSHAuditRepo { return &SSHAuditRepo{db: db.DB} }

const sshAuditTable = "host_ssh_audits"

// Get returns the host's snapshot, or ErrNotFound before the first
// collection.
func (r *SSHAuditRepo) Get(ctx context.Context, hostID string) (*HostSnapshot, error) {
	return snapshotStore{db: r.db, table: sshAuditTable}.get(ctx, hostID)
}

// Save replaces the host's snapshot, keys and findings in one
// transaction. The snapshot's content hash must cover the keys: they
// are not rewritten when it is unchanged. evaluate computes the
// findings from the keys the project's other hosts share with this one.
func (r *SSHAuditRepo) Save(
	ctx context.Context, snap *HostSnapshot, keys []*SSHKey, evaluate func(SharedKeys) []*SSHFinding,
) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: begin tx: %w", sshAuditTable, err)
	}
	defer func() { _ = tx.Rollback() }()
	// First, so its row lock makes two collections of a host take turns.
	if err := (snapshotStore{db: tx, table: sshAuditTable}).save(ctx, snap); err != nil {
		return err
	}
	if !snap.Unchanged {
		if err := replaceRows(ctx, tx, "host_ssh_keys", sshKeyCols, snap.HostID, sshKeyRows(snap, keys)); err != nil {
			return err
		}
	}
	shared, err := sharedKeys(ctx, tx, snap, keys)
	if err != nil {
		return err
	}
	if err := replaceRows(ctx, tx, "host_ssh_findings", sshFindingCols, snap.HostID,
		sshFindingRows(snap, evaluate(shared))); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: commit: %w", sshAuditTable, err)
	}
	return nil
}

const (
	sshKeyCols     = "host_id, seq, project_id, kind, username, path, line, key_type, bits, fingerprint, comment, options, truncated"
	sshFindingCols = "id, host_id, project_id, check_id, category, severity, severity_rank, confidence, title, description, evidence, remediation, scanned_at_unix"
)

func sshKeyRows(snap *HostSnapshot, keys []*SSHKey) [][]any {
	rows := make([][]any, len(keys))
	for i, k := range keys {
		options := ""
		if len(k.Options) > 0 {
			raw, _ := json.Marshal(k.Options)
			options = string(raw)
		}
		truncated := 0
		if k.Truncated {
			truncated = 1
		}
		rows[i] = []any{
			snap.HostID, i, snap.ProjectID, k.Kind, k.User, k.Path, k.Line, k.KeyType, k.Bits,
			k.Fingerprint, k.Comment, options, truncated,
		}
	}
	return rows
}

func sshFindingRows(snap *HostSnapshot, findings []*SSHFinding) [][]any {
	rows := make([][]any, len(findings))
	for i, f := range findings {
		rows[i] = []any{
			snap.HostID + ":" + f.CheckID, snap.HostID, snap.ProjectID, f.CheckID, f.Category, f.Severity,
			severityRank(f.Severity), f.Confidence, f.Title, f.Description, f.Evidence, f.Remediation,
			snap.CollectedAtUnix,
		}
	}
	return rows
}

// replaceRows deletes the host's rows of table and inserts rows, some
// at a time. table and cols are constants.
func replaceRows(ctx context.Context, tx *sql.Tx, table, cols, hostID string, rows [][]any) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE host_id = ?`, hostID); err != nil { //nolint:gosec // G202: constant table name
		return fmt.Errorf("%s: delete: %w", table, err)
	}
	_, err := insertRows(ctx, tx, table, cols, "", rows)
	return err
}

// sharedKeys finds which of keys the project's other hosts have too,
// archived hosts aside.
func sharedKeys(ctx context.Context, tx *sql.Tx, snap *HostSnapshot, keys []*SSHKey) (SharedKeys, error) {
	prints := map[string][]string{}
	seen := map[[2]string]bool{}
	for _, k := range keys {
		if id := [2]string{k.Kind, k.Fingerprint}; !seen[id] {
			seen[id] = true
			prints[k.Kind] = append(prints[k.Kind], k.Fingerprint)
		}
	}
	out := SharedKeys{SSHKeyAuthorized: {}, SSHKeyHost: {}}
	for kind, all := range prints {
		for len(all) > 0 {
			chunk := all[:min(historyChunk, len(all))]
			all = all[len(chunk):]
			if err := sharedChunk(ctx, tx, snap, kind, chunk, out[kind]); err != nil {
				return nil, fmt.Errorf("host_ssh_keys: shared: %w", err)
			}
		}
	}
	return out, nil
}

func sharedChunk(
	ctx context.Context, tx *sql.Tx, snap *HostSnapshot, kind string, prints []string, out map[string]SharedKey,
) error {
	in, args := inList(prints)
	//nolint:gosec // G202: placeholders only
	rows, err := tx.QueryContext(ctx, `
		SELECT k.fingerprint, COUNT(DISTINCT k.host_id), MIN(h.hostname)
		  FROM host_ssh_keys k JOIN hosts h ON h.id = k.host_id AND h.archived_at IS NULL
		 WHERE k.project_id = ? AND k.fingerprint IN (`+in+`) AND k.kind = ? AND k.host_id <> ?
		 GROUP BY k.fingerprint`,
		append(append([]any{snap.ProjectID}, args...), kind, snap.HostID)...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var fp string
		var s SharedKey
		if err := rows.Scan(&fp, &s.Hosts, &s.Example); err != nil {
			return err
		}
		out[fp] = s
	}
	return rows.Err()
}

// Findings returns the host's findings, most severe first, and whether
// the host has an SSH audit at all. What the Security results show of
// them is SecurityScansRepo.SSHForHost.
func (r *SSHAuditRepo) Findings(ctx context.Context, hostID string) ([]*SSHFinding, bool, error) {
	out, err := querySSHFindings(ctx, r.db, "FROM host_ssh_findings f", hostID)
	if err != nil || len(out) > 0 {
		return out, len(out) > 0, err
	}
	var n int
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_ssh_audits WHERE host_id = ?`, hostID).Scan(&n)
	return nil, n > 0, err
}

func querySSHFindings(ctx context.Context, db *sql.DB, from, hostID string) ([]*SSHFinding, error) {
	rows, err := db.QueryContext(ctx, sshFindingColumns+`, f.confidence `+from+`
		 WHERE f.host_id = ? ORDER BY f.severity_rank, f.id`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_ssh_findings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*SSHFinding
	for rows.Next() {
		var f SSHFinding
		if err := rows.Scan(append(f.fields(), &f.Confidence)...); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

// SSHKeyFilter selects keys of a project, or of one of its hosts.
// Archived hosts are left out unless HostID names one. Empty fields
// match everything.
type SSHKeyFilter struct {
	ProjectID string
	HostID    string
	Kind      string
	User      string
	// Fingerprint matches exactly.
	Fingerprint string
	// Comment is a case-insensitive substring of the comment.
	Comment string
}

func (f SSHKeyFilter) where() (string, []any) {
	where := "k.project_id = ?"
	args := []any{f.ProjectID}
	if f.HostID == "" {
		where += " AND h.archived_at IS NULL"
	}
	for _, eq := range [...]struct{ col, v string }{
		{"host_id", f.HostID}, {"kind", f.Kind}, {"username", f.User}, {"fingerprint", f.Fingerprint},
	} {
		if eq.v != "" {
			where += " AND k." + eq.col + " = ?"
			args = append(args, eq.v)
		}
	}
	if c := strings.TrimSpace(f.Comment); c != "" {
		where += ` AND LOWER(k.comment) LIKE ? ESCAPE '!'`
		args = append(args, "%"+escapeLike(strings.ToLower(c))+"%")
	}
	return where, args
}

// Keys returns one page of the keys matching f. One host's keys come as
// collected; a project's by fingerprint, so the places a key is in are
// next to each other.
func (r *SSHAuditRepo) Keys(ctx context.Context, f SSHKeyFilter, page PageOpts) ([]*SSHKey, string, error) {
	if f.ProjectID == "" {
		return nil, "", errors.New("host_ssh_keys: a project is required")
	}
	where, args := f.where()
	order := "k.fingerprint, k.host_id, k.seq"
	if f.HostID != "" {
		order = "k.seq"
	}
	if page.Cursor != "" {
		key, err := decodeCursor(page.Cursor, 3)
		if err != nil {
			return nil, "", err
		}
		seq, err := keyInt(key[2])
		if err != nil {
			return nil, "", err
		}
		if f.HostID != "" {
			where += " AND k.seq > ?"
			args = append(args, seq)
		} else {
			where += " AND (k.fingerprint, k.host_id, k.seq) > (?, ?, ?)"
			args = append(args, key[0], key[1], seq)
		}
	}
	q := `SELECT k.host_id, k.project_id, h.hostname, k.seq, k.kind, k.username, k.path, k.line, k.key_type,
		       k.bits, k.fingerprint, k.comment, k.options, k.truncated
		  FROM host_ssh_keys k JOIN hosts h ON h.id = k.host_id
		 WHERE ` + where + ` ORDER BY ` + order //nolint:gosec // G202: constant fragments, values bound
	keys, next, err := queryPage(ctx, r.db, q, args, page.Size(), scanSSHKey, func(k *SSHKey) []string {
		return []string{k.Fingerprint, k.HostID, intKey(k.Seq)}
	})
	if err != nil {
		return nil, "", fmt.Errorf("host_ssh_keys: %w", err)
	}
	return keys, next, nil
}

func scanSSHKey(row rowScanner) (*SSHKey, error) {
	var k SSHKey
	var options string
	if err := row.Scan(&k.HostID, &k.ProjectID, &k.Hostname, &k.Seq, &k.Kind, &k.User, &k.Path, &k.Line, &k.KeyType,
		&k.Bits, &k.Fingerprint, &k.Comment, &options, &k.Truncated); err != nil {
		return nil, err
	}
	if options != "" {
		if err := json.Unmarshal([]byte(options), &k.Options); err != nil {
			return nil, fmt.Errorf("options of %s:%d: %w", k.HostID, k.Seq, err)
		}
	}
	return &k, nil
}

// AuthorizedKey is a key an account of a host accepts.
type AuthorizedKey struct {
	User        string
	KeyType     string
	Fingerprint string
}

// AuthorizedKeys returns the keys the host's accounts accept.
func (r *SSHAuditRepo) AuthorizedKeys(ctx context.Context, hostID string) ([]AuthorizedKey, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT username, key_type, fingerprint FROM host_ssh_keys
		WHERE host_id = ? AND kind = '`+SSHKeyAuthorized+`' ORDER BY seq`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_ssh_keys: authorized: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AuthorizedKey
	for rows.Next() {
		var k AuthorizedKey
		if err := rows.Scan(&k.User, &k.KeyType, &k.Fingerprint); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// ContentHash identifies the content of the host's audit, its keys
// included; ErrNotFound before the first collection.
func (r *SSHAuditRepo) ContentHash(ctx context.Context, hostID string) (string, error) {
	var hash string
	err := r.db.QueryRowContext(ctx, `SELECT content_hash FROM host_ssh_audits WHERE host_id = ?`, hostID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return hash, err
}
