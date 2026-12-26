package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// What happened to an item, in InventoryChange.Change.
const (
	ChangeAdded   = "added"
	ChangeRemoved = "removed"
	ChangeChanged = "changed"
	// ChangeMany stands for changes that are not listed; its details count
	// them.
	ChangeMany = "many"
)

// ChangeTypes are the values of InventoryChange.Change.
var ChangeTypes = []string{ChangeAdded, ChangeRemoved, ChangeChanged, ChangeMany}

// ChangeDetail is a field of an item before and after. Private texts are as
// they were collected: mask them for whoever may not see values.
type ChangeDetail struct {
	Field   string `json:"field"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
	Private bool   `json:"private,omitempty"`
	// Cut: a text is longer than what is kept of it.
	Cut bool `json:"cut,omitempty"`
	// Omitted: the texts differ and are not kept, as those of environment
	// variables.
	Omitted bool `json:"omitted,omitempty"`
}

// InventoryChange is a difference between two collections of a host's inventory.
// Times are Unix seconds, 0 when not known.
type InventoryChange struct {
	ID        string
	HostID    string
	Hostname  string
	ProjectID string
	// SeenAt is when it was collected, AfterAt the collection before: it
	// happened between them.
	SeenAt, AfterAt int64
	// HostTime is what the host says. Do not sort by it: a host can lie.
	HostTime int64
	// Kind is the inventory kind, Item the type of the thing in it.
	Kind, Item, Change string
	ItemKey            string
	Title, User        string
	// Place is the path or name of the item.
	Place    string
	Severity string
	Details  []ChangeDetail
}

func (c *InventoryChange) key() []string { return []string{intKey(c.SeenAt), c.ID} }

const inventoryChangeCols = "id, host_id, project_id, seen_at_unix, after_at_unix, host_time_unix, kind, item, change, item_key, title, username, place, severity, details"

// hashedKey is an item key as it is stored: a long one, which comes from a
// host, is hashed.
func hashedKey(key string) string {
	if len(key) <= 256 {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// insertInventoryChanges stores the changes that a collection of s brought, which
// was made at.
func insertInventoryChanges(ctx context.Context, tx *sql.Tx, s AlertSource, at int64, changes []InventoryChange) error {
	rows := make([][]any, len(changes))
	for i, c := range changes {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		details, err := json.Marshal(c.Details)
		if err != nil {
			return err
		}
		rows[i] = []any{
			id.String(), s.HostID, s.ProjectID, at, c.AfterAt, c.HostTime, s.Source, c.Item, c.Change, hashedKey(c.ItemKey), c.Title, c.User,
			c.Place, c.Severity, string(details),
		}
	}
	_, err := insertRows(ctx, tx, "host_inventory_changes", inventoryChangeCols, "", rows)
	return err
}

// InventoryChangeFilter selects changes of a project. Empty fields match
// everything.
type InventoryChangeFilter struct {
	ProjectID, HostID                 string
	Kinds, Items, Changes, Severities []string
	User                              string
	// Query is a case-insensitive substring of the title, the place or the
	// user. It does not look into details, which may be masked.
	Query string
	// Since and Until bound SeenAt, in Unix seconds, Until excluded.
	Since, Until int64
	PageOpts
}

func (f InventoryChangeFilter) where() (string, []any) {
	where, args := "c.project_id = ?", []any{f.ProjectID}
	if f.HostID == "" {
		where += " AND h.archived_at IS NULL"
	}
	where, args = equal(where, args, "c.host_id", f.HostID)
	where, args = equal(where, args, "c.username", f.User)
	for _, in := range []struct {
		col  string
		vals []string
	}{{"c.kind", f.Kinds}, {"c.item", f.Items}, {"c.change", f.Changes}, {"c.severity", f.Severities}} {
		if len(in.vals) > 0 {
			list, vals := inList(in.vals)
			where += " AND " + in.col + " IN (" + list + ")"
			args = append(args, vals...)
		}
	}
	if f.Since > 0 {
		where, args = where+" AND c.seen_at_unix >= ?", append(args, f.Since)
	}
	if f.Until > 0 {
		where, args = where+" AND c.seen_at_unix < ?", append(args, f.Until)
	}
	return anyLike(where, args, f.Query, []string{"c.title", "c.place", "c.username"})
}

// InventoryChangesRepo reads and prunes changes. AlertsRepo.CommitSource writes
// them.
type InventoryChangesRepo struct{ db *Pool }

// InventoryChanges returns the repo handle.
func (db *DB) InventoryChanges() *InventoryChangesRepo { return &InventoryChangesRepo{db: db.Pool} }

// List returns one page of changes, the last seen first. The changes of
// archived hosts are left out unless HostID names one.
func (r *InventoryChangesRepo) List(ctx context.Context, reach HostReach, f InventoryChangeFilter) ([]*InventoryChange, string, error) {
	where, args := f.where()
	reached, reachArgs := reach.ofRows("c")
	where, args = where+reached, append(args, reachArgs...)
	after, afterArgs, err := afterKeyID(f.Cursor, "c.seen_at_unix", "c.id", keyInt)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		where += " AND " + after
		args = append(args, afterArgs...)
	}
	//nolint:gosec // G202: constant fragments, values bound
	q := `SELECT c.id, c.host_id, h.hostname, c.project_id, c.seen_at_unix, c.after_at_unix, c.host_time_unix, c.kind, c.item, c.change,
		c.item_key, c.title, c.username, c.place, c.severity, c.details
		FROM host_inventory_changes c JOIN hosts h ON h.id = c.host_id WHERE ` + where + ` ORDER BY c.seen_at_unix DESC, c.id DESC`
	out, next, err := queryPage(ctx, r.db, q, args, f.Size(), scanInventoryChange, (*InventoryChange).key)
	if err != nil {
		return nil, "", fmt.Errorf("host_inventory_changes: list: %w", err)
	}
	return out, next, nil
}

func scanInventoryChange(row rowScanner) (*InventoryChange, error) {
	var c InventoryChange
	var details string
	if err := row.Scan(&c.ID, &c.HostID, &c.Hostname, &c.ProjectID, &c.SeenAt, &c.AfterAt, &c.HostTime, &c.Kind, &c.Item, &c.Change,
		&c.ItemKey, &c.Title, &c.User, &c.Place, &c.Severity, &details); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(details), &c.Details); err != nil {
		return nil, fmt.Errorf("details of %s: %w", c.ID, err)
	}
	return &c, nil
}

// Since returns when the first collection was made that the host's changes
// of each kind are compared with, by kind. Before there were no records.
func (r *InventoryChangesRepo) Since(ctx context.Context, hostID string) (map[string]int64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT source, items_since_unix FROM alert_sources WHERE host_id = ? AND items_since_unix > 0`, hostID)
	if err != nil {
		return nil, fmt.Errorf("alert_sources: since: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var kind string
		var at int64
		if err := rows.Scan(&kind, &at); err != nil {
			return nil, err
		}
		out[kind] = at
	}
	return out, rows.Err()
}

// ItemsFull ends the Tag of SourceItems that do not hold everything.
const ItemsFull = "+full"

// Limited returns the kinds of which the host has more than is compared.
func (r *InventoryChangesRepo) Limited(ctx context.Context, hostID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT source FROM alert_sources WHERE host_id = ? AND items_tag LIKE ? ORDER BY source`, hostID, "%"+ItemsFull)
	if err != nil {
		return nil, fmt.Errorf("alert_sources: limited: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var kind string
		if err := rows.Scan(&kind); err != nil {
			return nil, err
		}
		out = append(out, kind)
	}
	return out, rows.Err()
}

// DeleteBefore deletes what was seen before cutoffUnix, batch rows at a time.
func (r *InventoryChangesRepo) DeleteBefore(ctx context.Context, cutoffUnix int64, batch int) (int64, error) {
	return deleteWhere(ctx, r.db, "host_inventory_changes", "seen_at_unix < ?", []any{cutoffUnix}, batch)
}

// TrimPerHost keeps the newest maxPerHost changes of each host.
func (r *InventoryChangesRepo) TrimPerHost(ctx context.Context, maxPerHost int) (int64, error) {
	n, _, err := trimPerHost(ctx, r.db, "host_inventory_changes", "seen_at_unix DESC, id DESC", maxPerHost)
	return n, err
}

// SourceItems is what is known of the items of a source: State is
// internal/changes' and Tag names its content. At is when it was collected.
type SourceItems struct {
	Tag   string
	At    int64
	State []byte
}

// ItemsTag returns s's SourceItems without State, zero before the first.
func (r *AlertsRepo) ItemsTag(ctx context.Context, s AlertSource) (SourceItems, error) {
	var out SourceItems
	err := r.db.QueryRowContext(ctx, `SELECT items_tag, items_at_unix FROM alert_sources WHERE host_id = ? AND source = ? AND evaluated_rev = ?`,
		s.HostID, s.Source, s.EvaluatedRev).Scan(&out.Tag, &out.At)
	return out, sourceRead("items tag", err)
}

// ItemsState returns the State of s's SourceItems.
func (r *AlertsRepo) ItemsState(ctx context.Context, s AlertSource) ([]byte, error) {
	var items, encoding string
	err := r.db.QueryRowContext(ctx, `SELECT items, items_encoding FROM alert_sources WHERE host_id = ? AND source = ? AND evaluated_rev = ?`,
		s.HostID, s.Source, s.EvaluatedRev).Scan(&items, &encoding)
	if err := sourceRead("items", err); err != nil {
		return nil, err
	}
	return decodeSnapshotPayload(items, encoding), nil
}

func sourceRead(what string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAlertSourceMoved
	}
	if err != nil {
		return fmt.Errorf("alert_sources: %s: %w", what, err)
	}
	return nil
}

// set is the part of an UPDATE of alert_sources that stores i.
func (i *SourceItems) set() (string, []any, error) {
	if i == nil {
		return "", nil, nil
	}
	if i.State == nil {
		return ", items_at_unix = ?", []any{i.At}, nil
	}
	text, encoding, err := encodeSnapshotPayload(i.State, true)
	return `, items_at_unix = ?, items_tag = ?, items = ?, items_encoding = ?,
		items_since_unix = CASE WHEN items_since_unix = 0 THEN ? ELSE items_since_unix END`, []any{i.At, i.Tag, text, encoding, i.At}, err
}
