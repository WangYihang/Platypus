package storage

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

const (
	// MaxDisplays is how many links for displays a project may have.
	MaxDisplays = 20
	// DisplayUnused ends a link that no display has used for so long.
	DisplayUnused = 90 * 24 * time.Hour
	// displayUseEvery is how often the last use is written, at most.
	displayUseEvery = time.Hour
)

// ErrTooManyDisplays refuses one more.
var ErrTooManyDisplays = errors.New("storage: too many displays")

// DisplayLink lets a display on a wall show a project.
type DisplayLink struct {
	ID         string
	ProjectID  string
	SecretHash []byte
	Name       string
	// Names: the display names the hosts.
	Names bool
	// Addresses is where it may be used from, as optoken.ParseAddress reads
	// them; without any, from anywhere.
	Addresses []string
	MadeBy    string
	CreatedAt time.Time
	// LastUsedAt is zero before the first use, and up to an hour old.
	LastUsedAt   time.Time
	LastUsedFrom string
}

// EndsAt is when the link ends if nobody uses it.
func (l *DisplayLink) EndsAt() time.Time {
	if l.LastUsedAt.After(l.CreatedAt) {
		return l.LastUsedAt.Add(DisplayUnused)
	}
	return l.CreatedAt.Add(DisplayUnused)
}

// displayNeeds are the permissions of who has displays: one makes them, and
// the other reads what they show.
var displayNeeds = []string{"projects:settings", "hosts:read"}

// GivesDisplays reports whether a member with the role, and without a limit to
// chosen hosts, may have displays.
func (r *Role) GivesDisplays() bool {
	return len(without(displayNeeds, r.Permissions)) == 0
}

// endDisplays deletes the links whose makers may not have them any more. Each
// change of a member or a role calls it in its transaction, so that a link has
// ended for good, also if its maker gets the access back.
func endDisplays(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `
		DELETE FROM displays
		 WHERE made_by NOT IN (SELECT id FROM users WHERE role = ?)
		   AND NOT EXISTS (
		    SELECT 1 FROM project_members m
		     WHERE m.project_id = displays.project_id AND m.user_id = displays.made_by AND m.host_tags = '' AND `+stillMember+`
		       AND (SELECT COUNT(*) FROM role_permissions rp WHERE rp.role_slug = m.role AND rp.perm_slug IN (?, ?)) = 2)`,
		string(user.RoleAdmin), endsNow(), displayNeeds[0], displayNeeds[1])
	return err
}

// DisplayRepo stores the links of displays.
type DisplayRepo struct{ db *sql.DB }

// Displays returns the repo handle.
func (db *DB) Displays() *DisplayRepo { return &DisplayRepo{db: db.DB} }

const displayCols = `id, project_id, secret_hash, name, names, addresses, made_by, created_at, last_used_at, last_used_from`

// inUse is the condition of a link that did not end; its argument is
// displayCutoff.
const inUse = `(created_at > ? OR last_used_at > ?)`

func displayCutoff(now time.Time) int64 { return now.Add(-DisplayUnused).UnixMilli() }

// Create stores l, and deletes the links of its project that ended.
func (r *DisplayRepo) Create(ctx context.Context, l *DisplayLink) error {
	addresses, err := json.Marshal(l.Addresses)
	if err != nil {
		return err
	}
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	cutoff := displayCutoff(l.CreatedAt)
	if _, err := tx.ExecContext(ctx, `DELETE FROM displays WHERE project_id = ? AND NOT `+inUse, l.ProjectID, cutoff, cutoff); err != nil {
		return err
	}
	n, err := txCount(ctx, tx, `SELECT COUNT(*) FROM displays WHERE project_id = ?`, l.ProjectID)
	if err != nil {
		return err
	}
	if n >= MaxDisplays {
		return ErrTooManyDisplays
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO displays (`+displayCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, '')`,
		l.ID, l.ProjectID, hex.EncodeToString(l.SecretHash), l.Name, boolToInt(l.Names), string(addresses), l.MadeBy, l.CreatedAt.UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

// Get is a link that did not end, or ErrNotFound.
func (r *DisplayRepo) Get(ctx context.Context, id string, now time.Time) (*DisplayLink, error) {
	cutoff := displayCutoff(now)
	l, err := scanDisplay(r.db.QueryRowContext(ctx, `SELECT `+displayCols+` FROM displays WHERE id = ? AND `+inUse, id, cutoff, cutoff))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return l, err
}

// List has the links of a project that did not end, the newest first.
func (r *DisplayRepo) List(ctx context.Context, projectID string, now time.Time) ([]*DisplayLink, error) {
	cutoff := displayCutoff(now)
	rows, err := r.db.QueryContext(ctx, `SELECT `+displayCols+` FROM displays WHERE project_id = ? AND `+inUse+` ORDER BY created_at DESC, id`, projectID, cutoff, cutoff)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*DisplayLink{}
	for rows.Next() {
		l, err := scanDisplay(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Used notes that l was used now, unless it was a short time ago.
func (r *DisplayRepo) Used(ctx context.Context, l *DisplayLink, now time.Time, from string) error {
	if now.Sub(l.LastUsedAt) < displayUseEvery {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `UPDATE displays SET last_used_at = ?, last_used_from = ? WHERE id = ? AND last_used_at < ?`,
		now.UnixMilli(), from, l.ID, now.UnixMilli())
	return err
}

// Delete withdraws a link of a project and returns it. ErrNotFound when there is none.
func (r *DisplayRepo) Delete(ctx context.Context, projectID, id string) (*DisplayLink, error) {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	l, err := scanDisplay(tx.QueryRowContext(ctx, `DELETE FROM displays WHERE id = ? AND project_id = ? RETURNING `+displayCols, id, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return l, tx.Commit()
}

// DeleteAll ends every link in the SQLite database of a backup. An older one
// has no such table.
func (r *DisplayRepo) DeleteAll(ctx context.Context) error {
	return deleteAllFrom(ctx, r.db, "displays")
}

// deleteAllFrom empties a table of the SQLite database of a backup, if it has
// that table.
func deleteAllFrom(ctx context.Context, db *sql.DB, table string) error {
	var exists bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, table).Scan(&exists)
	if err != nil || !exists {
		return err
	}
	_, err = db.ExecContext(ctx, `DELETE FROM `+table) //nolint:gosec // G202: a literal name
	return err
}

func scanDisplay(s rowScanner) (*DisplayLink, error) {
	var (
		l               DisplayLink
		hash, addresses string
		names           int
		created, used   int64
	)
	if err := s.Scan(&l.ID, &l.ProjectID, &hash, &l.Name, &names, &addresses, &l.MadeBy, &created, &used, &l.LastUsedFrom); err != nil {
		return nil, err
	}
	l.Names, l.CreatedAt = names != 0, time.UnixMilli(created).UTC()
	if used > 0 {
		l.LastUsedAt = time.UnixMilli(used).UTC()
	}
	var err error
	if l.SecretHash, err = hex.DecodeString(hash); err != nil {
		return nil, err
	}
	return &l, json.Unmarshal([]byte(addresses), &l.Addresses)
}
