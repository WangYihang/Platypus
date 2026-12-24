package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"time"
)

// permissionUseMigration is the migration since which uses are noted.
const permissionUseMigration = 119

// PermissionUse says how a token used one permission. A zero time is never.
type PermissionUse struct {
	Permission string
	UsedAt     time.Time
	// RefusedAt and Refused are about calls for which the permission was
	// missing: the last one, and how many.
	RefusedAt time.Time
	Refused   int64
}

// merge adds what u says to the use p.
func (p *PermissionUse) merge(u PermissionUse) {
	if u.UsedAt.After(p.UsedAt) {
		p.UsedAt = u.UsedAt
	}
	if u.RefusedAt.After(p.RefusedAt) {
		p.RefusedAt = u.RefusedAt
	}
	p.Refused += u.Refused
}

type permissionUseKey struct{ token, permission string }

// PermissionUses notes which permissions the personal access tokens use.
// Every request notes some, so they are collected here and written by Run.
// It belongs to the DB, which all that decide on permissions share.
type PermissionUses struct {
	db *sql.DB

	mu      sync.Mutex
	pending map[permissionUseKey]PermissionUse
	// writing keeps a Flush from returning while another has the notes.
	writing sync.Mutex
}

// PermissionUses returns the notes of this process.
func (db *DB) PermissionUses() *PermissionUses { return db.permissionUses }

func newPermissionUses(db *sql.DB) *PermissionUses {
	return &PermissionUses{db: db, pending: map[permissionUseKey]PermissionUse{}}
}

// Used notes that the token used the permissions.
func (r *PermissionUses) Used(tokenID string, permissions ...string) {
	now := time.Now()
	for _, p := range permissions {
		r.note(tokenID, PermissionUse{Permission: p, UsedAt: now})
	}
}

// Refused notes that a call failed because the token lacks the permission.
func (r *PermissionUses) Refused(tokenID, permission string) {
	r.note(tokenID, PermissionUse{Permission: permission, RefusedAt: time.Now(), Refused: 1})
}

func (r *PermissionUses) note(tokenID string, u PermissionUse) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := permissionUseKey{tokenID, u.Permission}
	sum := r.pending[key]
	sum.merge(u)
	r.pending[key] = sum
}

// Run writes the notes once a minute until ctx is done. Then Flush writes the
// last ones.
func (r *PermissionUses) Run(ctx context.Context, failed func(error)) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.Flush(ctx); err != nil && ctx.Err() == nil {
				failed(err)
			}
		}
	}
}

// Flush writes the notes. After an error they stay for the next time.
func (r *PermissionUses) Flush(ctx context.Context) error {
	r.writing.Lock()
	defer r.writing.Unlock()
	r.mu.Lock()
	notes := r.pending
	r.pending = map[permissionUseKey]PermissionUse{}
	r.mu.Unlock()
	if len(notes) == 0 {
		return nil
	}
	err := r.write(ctx, notes)
	if err != nil {
		for key, u := range notes {
			u.Permission = key.permission
			r.note(key.token, u)
		}
	}
	return err
}

func (r *PermissionUses) write(ctx context.Context, notes map[permissionUseKey]PermissionUse) error {
	keys := make([]permissionUseKey, 0, len(notes))
	for key := range notes {
		keys = append(keys, key)
	}
	// In one order, or two replicas could wait for each other.
	slices.SortFunc(keys, func(a, b permissionUseKey) int {
		return cmp.Or(cmp.Compare(a.token, b.token), cmp.Compare(a.permission, b.permission))
	})
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, key := range keys {
		u := notes[key]
		// From auth_tokens: the token may be deleted by now.
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO token_permission_use (token_id, permission, used_at, refused_at, refused)
			SELECT token_id, CAST(? AS TEXT), CAST(? AS BIGINT), CAST(? AS BIGINT), CAST(? AS BIGINT)
			  FROM auth_tokens WHERE token_id = ?
			ON CONFLICT (token_id, permission) DO UPDATE SET
				used_at = CASE WHEN excluded.used_at > token_permission_use.used_at
					THEN excluded.used_at ELSE token_permission_use.used_at END,
				refused_at = CASE WHEN excluded.refused_at > token_permission_use.refused_at
					THEN excluded.refused_at ELSE token_permission_use.refused_at END,
				refused = token_permission_use.refused + excluded.refused`,
			key.permission, millis(u.UsedAt), millis(u.RefusedAt), u.Refused, key.token); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// List returns what is noted of a token, by permission, with the notes of this
// process; those of another replica are up to a minute late.
func (r *PermissionUses) List(ctx context.Context, tokenID string) ([]PermissionUse, error) {
	if err := r.Flush(ctx); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT permission, used_at, refused_at, refused
		  FROM token_permission_use WHERE token_id = ? ORDER BY permission`, tokenID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PermissionUse
	for rows.Next() {
		var u PermissionUse
		var used, refused int64
		if err := rows.Scan(&u.Permission, &used, &refused, &u.Refused); err != nil {
			return nil, err
		}
		u.UsedAt, u.RefusedAt = fromMillis(used), fromMillis(refused)
		out = append(out, u)
	}
	return out, rows.Err()
}

// Since is when this database began to note uses: nothing is known of what a
// token did before. It is zero if that is not known.
func (r *PermissionUses) Since(ctx context.Context) (time.Time, error) {
	var at int64
	err := r.db.QueryRowContext(ctx, `SELECT applied_at FROM schema_migrations WHERE version = ?`, permissionUseMigration).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return time.Unix(at, 0).UTC(), err
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}
