package storage

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

// AuditFinding is a finding that comes from a host's inventory, not from a
// security scan.
type AuditFinding struct {
	SecurityFinding
	Confidence string
	// Kind is the inventory kind it comes from. Only InventoryForHost sets it.
	Kind string
}

const auditFindingCols = "id, host_id, project_id, check_id, category, severity, severity_rank, confidence, title, description, evidence, remediation, scanned_at_unix"

func auditFindingRows(snap *HostSnapshot, findings []*AuditFinding) [][]any {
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

// queryAuditFindings returns the findings of from, a FROM and WHERE that
// names them f, most severe first.
func queryAuditFindings(ctx context.Context, db *Pool, from string, args ...any) ([]*AuditFinding, error) {
	rows, err := db.QueryContext(ctx, auditFindingColumns+`, f.confidence `+from+` ORDER BY f.severity_rank, f.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("audit findings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*AuditFinding
	for rows.Next() {
		var f AuditFinding
		if err := rows.Scan(append(f.fields(), &f.Confidence)...); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

// namesOtherHosts are the checks, quoted for SQL, whose evidence names another
// host that has the same key.
const namesOtherHosts = "'ssh_audit.shared_host_key', 'ssh_audit.shared_authorized_key_hosts'"

var otherHosts = regexp.MustCompile(` is also on [0-9]+[^\n]*`)

// EvidenceWithoutOtherHosts is evidence that does not say on how many hosts, and on
// which, for somebody who does not see all of them.
func EvidenceWithoutOtherHosts(checkID, evidence string) string {
	if !strings.Contains(namesOtherHosts, "'"+checkID+"'") {
		return evidence
	}
	return otherHosts.ReplaceAllString(evidence, " is also on another host")
}

// hideOtherHosts is EvidenceWithoutOtherHosts for findings.
func hideOtherHosts(reach HostReach, findings []*AuditFinding) {
	for _, f := range findings {
		if reach.LimitIn(f.ProjectID) != nil {
			f.Evidence = EvidenceWithoutOtherHosts(f.CheckID, f.Evidence)
		}
	}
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

// saveAudit replaces the host's snapshot in store's table and the findings of
// kind in one transaction. rewrite replaces what else belongs to the
// snapshot, and is not called when the content hash is unchanged, so the
// hash must cover that too.
func saveAudit(
	ctx context.Context, db *Pool, store snapshotStore, kind string, snap *HostSnapshot, findings []*AuditFinding, rewrite func(*sql.Tx) error,
) error {
	return inTx(ctx, db, func(tx *sql.Tx) error {
		return saveAuditTx(ctx, tx, store, kind, snap, findings, rewrite)
	})
}

func saveAuditTx(
	ctx context.Context, tx *sql.Tx, store snapshotStore, kind string, snap *HostSnapshot, findings []*AuditFinding, rewrite func(*sql.Tx) error,
) error {
	// First, so its row lock makes two collections of a host take turns.
	store.db = tx
	if err := store.save(ctx, snap); err != nil {
		return err
	}
	if !snap.Unchanged {
		if err := rewrite(tx); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM host_inventory_findings WHERE host_id = ? AND kind = ?`, snap.HostID, kind); err != nil {
		return fmt.Errorf("host_inventory_findings: delete: %w", err)
	}
	rows := auditFindingRows(snap, findings)
	for i := range rows {
		rows[i] = append(rows[i], kind)
	}
	if _, err := insertRows(ctx, tx, "host_inventory_findings", auditFindingCols+", kind", "", rows); err != nil {
		return fmt.Errorf("host_inventory_findings: insert: %w", err)
	}
	return nil
}

// kindFindings returns the host's findings of an inventory kind, most
// severe first, whatever the policy says.
func kindFindings(ctx context.Context, db *Pool, hostID, kind string) ([]*AuditFinding, error) {
	return queryAuditFindings(ctx, db, "FROM host_inventory_findings f WHERE f.host_id = ? AND f.kind = ?", hostID, kind)
}

// findingStores says where the snapshots are of every kind in
// host_inventory_findings. The triggers of alert_sources name the kinds
// too: a new one needs a migration for them.
var findingStores = map[string]snapshotStore{
	InventoryKindAutostart:       {table: autostartTable},
	InventoryKindContainers:      {table: containersTable},
	InventoryKindCredentialFiles: auditStore(InventoryKindCredentialFiles),
	InventoryKindNetworkSecurity: auditStore(InventoryKindNetworkSecurity),
	InventoryKindPackageAudit:    auditStore(InventoryKindPackageAudit),
	InventoryKindHardware:        auditStore(InventoryKindHardware),
	InventoryKindGitRepositories: auditStore(InventoryKindGitRepositories),
	InventoryKindServices:        auditStore(InventoryKindServices),
	InventoryKindBackups:         auditStore(InventoryKindBackups),
}

// HasFindings says whether an inventory kind keeps its findings in
// host_inventory_findings.
func HasFindings(kind string) bool { return findingStores[kind].table != "" }

// KindFindingsRepo reads the last collection of any kind that HasFindings.
type KindFindingsRepo struct {
	db   *Pool
	kind string
}

func (db *DB) KindFindings(kind string) *KindFindingsRepo {
	return &KindFindingsRepo{db: db.Pool, kind: kind}
}

func (r *KindFindingsRepo) snapshots() snapshotStore {
	store := findingStores[r.kind]
	store.db = r.db
	return store
}

// Get returns the host's snapshot, or ErrNotFound before the first
// collection.
func (r *KindFindingsRepo) Get(ctx context.Context, hostID string) (*HostSnapshot, error) {
	return r.snapshots().get(ctx, hostID)
}

// ContentHash identifies the content of the host's snapshot, which its
// findings follow from.
func (r *KindFindingsRepo) ContentHash(ctx context.Context, hostID string) (string, error) {
	return r.snapshots().contentHash(ctx, hostID)
}

// Findings returns the host's findings, most severe first.
func (r *KindFindingsRepo) Findings(ctx context.Context, hostID string) ([]*AuditFinding, error) {
	return kindFindings(ctx, r.db, hostID, r.kind)
}
