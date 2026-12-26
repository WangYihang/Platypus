package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// AuditItem is an item of a kind that has its items in host_audit_items.
// Type, User, Name and Flags are what a list filters by.
type AuditItem struct {
	Seq  int64
	Type string
	User string
	// Name is what a search looks into, a path first.
	Name  string
	Flags []AuditFlag
	// Item is the whole of it: for Save what JSON is made of, from List
	// that JSON, a json.RawMessage.
	Item any
}

// HostAuditsRepo stores the audits of one kind: the head of the last
// collection of each host, its items and its findings.
type HostAuditsRepo struct {
	db   *Pool
	kind string
}

// AuditItemKinds are the kinds HostAudits is for.
var AuditItemKinds = []string{InventoryKindCredentialFiles, InventoryKindNetworkSecurity, InventoryKindPackageAudit, InventoryKindHardware, InventoryKindDeveloperTools, InventoryKindGitRepositories, InventoryKindNeighbours, InventoryKindServices, InventoryKindBackups}

func (db *DB) HostAudits(kind string) *HostAuditsRepo {
	return &HostAuditsRepo{db: db.Pool, kind: kind}
}

// auditStore is where the heads of kind are.
func auditStore(kind string) snapshotStore { return snapshotStore{table: "host_audits", kind: kind} }

func (r *HostAuditsRepo) store() snapshotStore {
	store := auditStore(r.kind)
	store.db = r.db
	return store
}

// Get returns the host's snapshot, or ErrNotFound before the first
// collection.
func (r *HostAuditsRepo) Get(ctx context.Context, hostID string) (*HostSnapshot, error) {
	return r.store().get(ctx, hostID)
}

// ItemOfHost is an item and when the host was looked at.
type ItemOfHost struct {
	Item        json.RawMessage
	CollectedAt time.Time
}

// OneOfEach returns the item of typ, of which a host has one, of each host of
// a project whose collection is from since or later, by host id.
func (r *HostAuditsRepo) OneOfEach(ctx context.Context, projectID, typ string, since time.Time) (map[string]ItemOfHost, error) {
	return r.items(ctx, "project_id", projectID, typ, since)
}

// One is OneOfEach for one host, nil when it has none.
func (r *HostAuditsRepo) One(ctx context.Context, hostID, typ string, since time.Time) (*ItemOfHost, error) {
	items, err := r.items(ctx, "host_id", hostID, typ, since)
	if item, ok := items[hostID]; ok {
		return &item, err
	}
	return nil, err
}

func (r *HostAuditsRepo) items(ctx context.Context, col, id, typ string, since time.Time) (map[string]ItemOfHost, error) {
	//nolint:gosec // G202: col is a constant
	rows, err := r.db.QueryContext(ctx, `SELECT i.host_id, i.details, a.collected_at_unix FROM host_audits a JOIN host_audit_items i ON i.host_id = a.host_id AND i.kind = a.kind
		WHERE a.`+col+` = ? AND a.kind = ? AND i.type = ? AND a.collected_at_unix >= ?`, id, r.kind, typ, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("host_audit_items: one of a type: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ItemOfHost{}
	for rows.Next() {
		var host, raw string
		var at int64
		if err := rows.Scan(&host, &raw, &at); err != nil {
			return nil, err
		}
		out[host] = ItemOfHost{Item: json.RawMessage(raw), CollectedAt: time.Unix(at, 0)}
	}
	return out, rows.Err()
}

// Save replaces the host's snapshot, items and findings. The snapshot's
// content hash must cover the items.
func (r *HostAuditsRepo) Save(ctx context.Context, snap *HostSnapshot, items []*AuditItem, findings []*AuditFinding) error {
	return r.Rebuild(ctx, snap.HostID, nil, func(*HostSnapshot, []*AuditItem) (*AuditSave, error) {
		return &AuditSave{Snapshot: snap, Items: items, Findings: findings}, nil
	})
}

// AuditSave is what Save saves.
type AuditSave struct {
	Snapshot *HostSnapshot
	Items    []*AuditItem
	Findings []*AuditFinding
	// Problems are for a kind that IsHealthKind.
	Problems []*Problem
}

// Rebuild saves what build makes of what is stored: the host's snapshot, nil
// before the first, and its items of types. No other save comes in between:
// BEGIN takes the write lock on both databases (pgdriver.go).
func (r *HostAuditsRepo) Rebuild(
	ctx context.Context, hostID string, types []string, build func(*HostSnapshot, []*AuditItem) (*AuditSave, error),
) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		var old *HostSnapshot
		var kept []*AuditItem
		var rows storedRows
		if len(types) > 0 {
			var err error
			if old, kept, rows, err = r.stored(ctx, tx, hostID, types); err != nil {
				return err
			}
		}
		save, err := build(old, kept)
		if err != nil {
			return err
		}
		return r.save(ctx, tx, save, rows)
	})
}

func (r *HostAuditsRepo) stored(ctx context.Context, tx *sql.Tx, hostID string, types []string) (*HostSnapshot, []*AuditItem, storedRows, error) {
	store := r.store()
	store.db = tx
	snap, err := store.get(ctx, hostID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	in, args := inList(types)
	query := "SELECT seq, type, username, name, details, flags FROM host_audit_items" + //nolint:gosec // G202: placeholders, values bound
		" WHERE host_id = ? AND kind = ? AND type IN (" + in + ") ORDER BY seq"
	rows, err := tx.QueryContext(ctx, query, append([]any{hostID, r.kind}, args...)...)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("host_audit_items: stored: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var items []*AuditItem
	was := storedRows{}
	for rows.Next() {
		var flags string
		it, err := scanAuditItem(rows, &flags)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("host_audit_items: stored: %w", err)
		}
		was[it.Seq] = itemColumns(it, flags, string(it.Item.(json.RawMessage)))
		items = append(items, it)
	}
	return snap, items, was, rows.Err()
}

// save writes the items that differ from what is known to be stored.
func (r *HostAuditsRepo) save(ctx context.Context, tx *sql.Tx, save *AuditSave, was storedRows) error {
	snap, items := save.Snapshot, save.Items
	if err := saveAuditTx(ctx, tx, r.store(), r.kind, snap, save.Findings, func(tx *sql.Tx) error {
		rows, err := r.rows(snap.HostID, items)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM host_audit_items WHERE host_id = ? AND kind = ? AND seq >= ?`, snap.HostID, r.kind, len(rows)); err != nil {
			return fmt.Errorf("host_audit_items: delete: %w", err)
		}
		_, err = insertRows(ctx, tx, "host_audit_items", "host_id, kind, seq, type, username, name, flags, details",
			`ON CONFLICT (host_id, kind, seq) DO UPDATE SET type = excluded.type, username = excluded.username,
				name = excluded.name, flags = excluded.flags, details = excluded.details`, was.others(rows))
		return err
	}); err != nil || !IsHealthKind(r.kind) {
		return err
	}
	return replaceProblems(ctx, tx, r.kind, snap, save.Problems)
}

func (r *HostAuditsRepo) rows(hostID string, items []*AuditItem) ([][]any, error) {
	rows := make([][]any, len(items))
	for i, it := range items {
		details, err := json.Marshal(it.Item)
		if err != nil {
			return nil, fmt.Errorf("marshal %s: %w", it.Name, err)
		}
		flags := make([]string, len(it.Flags))
		for j, f := range it.Flags {
			flags[j] = f.Flag
		}
		rows[i] = append([]any{hostID, r.kind, i}, itemColumns(it, flagColumn(flags), string(details))...)
	}
	return rows, nil
}

// storedRows are the columns of itemColumns by seq.
type storedRows map[int64][]any

func itemColumns(it *AuditItem, flags, details string) []any {
	return []any{it.Type, it.User, it.Name, flags, details}
}

// others are the rows that are not stored as they are.
func (s storedRows) others(rows [][]any) [][]any {
	out := make([][]any, 0, len(rows))
	for seq, row := range rows {
		if was, ok := s[int64(seq)]; !ok || !slices.Equal(was, row[3:]) {
			out = append(out, row)
		}
	}
	return out
}

// Findings returns the host's findings, most severe first.
func (r *HostAuditsRepo) Findings(ctx context.Context, hostID string) ([]*AuditFinding, error) {
	return kindFindings(ctx, r.db, hostID, r.kind)
}

// AuditItemFilter selects items of a host. Empty fields match everything.
type AuditItemFilter struct {
	HostID string
	Types  []string
	User   string
	// Flag is a rule that applies, Flagged that any does.
	Flag    string
	Flagged bool
	// Query is a case-insensitive substring of the name or the user.
	Query string
}

// List returns one page of the host's items matching f, as collected, and
// how many match in all.
func (r *HostAuditsRepo) List(ctx context.Context, f AuditItemFilter, page PageOpts) ([]*AuditItem, string, int, error) {
	where, args := equal("", nil, "kind", r.kind)
	if len(f.Types) > 0 {
		in, types := inList(f.Types)
		where += " AND type IN (" + in + ")"
		args = append(args, types...)
	}
	where, args = equal(where, args, "username", f.User)
	where, args = flagged(where, args, f.Flagged, f.Flag)
	where, args = anyLike(where, args, f.Query, []string{"name", "username"})
	return hostRows[AuditItem]{
		table: "host_audit_items", cols: "seq, type, username, name, details",
		scan: func(row rowScanner) (*AuditItem, error) { return scanAuditItem(row) }, seq: func(it *AuditItem) int64 { return it.Seq },
	}.page(ctx, r.db, f.HostID, where, args, page)
}

// Named returns the host's item with this name, or ErrNotFound.
func (r *HostAuditsRepo) Named(ctx context.Context, hostID, name string) (*AuditItem, error) {
	it, err := scanAuditItem(r.db.QueryRowContext(ctx, `SELECT seq, type, username, name, details FROM host_audit_items
		WHERE host_id = ? AND kind = ? AND name = ? ORDER BY seq LIMIT 1`, hostID, r.kind, name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("host_audit_items: %w", err)
	}
	return it, nil
}

func scanAuditItem(row rowScanner, extra ...any) (*AuditItem, error) {
	var it AuditItem
	var details string
	if err := row.Scan(append([]any{&it.Seq, &it.Type, &it.User, &it.Name, &details}, extra...)...); err != nil {
		return nil, err
	}
	it.Item = json.RawMessage(details)
	return &it, nil
}

// auditUsage sums the items by kind, with a zero for a kind without any.
func (db *DB) auditUsage(ctx context.Context) (map[string]StoredRows, error) {
	out := map[string]StoredRows{}
	for _, kind := range AuditItemKinds {
		var n StoredRows
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*), COALESCE(SUM(LENGTH(name) + LENGTH(details)), 0) FROM host_audit_items WHERE kind = ?`, kind).
			Scan(&n.Rows, &n.Bytes); err != nil {
			return nil, fmt.Errorf("inventory usage: %s: %w", kind, err)
		}
		out[kind] = n
	}
	for name, q := range map[string]string{
		"file_version": `SELECT COUNT(*), COALESCE(SUM(LENGTH(path) + LENGTH(state)), 0) FROM host_file_versions`,
		"file_content": `SELECT COUNT(*), COALESCE(SUM(LENGTH(body)), 0) FROM file_contents`,
		"backup_file":  `SELECT COUNT(*), COALESCE(SUM(LENGTH(path)), 0) FROM backup_files`,
	} {
		var n StoredRows
		if err := db.QueryRowContext(ctx, q).Scan(&n.Rows, &n.Bytes); err != nil {
			return nil, fmt.Errorf("inventory usage: %s: %w", name, err)
		}
		out[name] = n
	}
	return out, nil
}
