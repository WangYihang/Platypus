package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Server link key states; see migration 000039.
const (
	LinkKeyPrimary  = "primary"
	LinkKeyAccepted = "accepted"
	LinkKeyRetired  = "retired"
)

// ServerLinkKey is one row of server_link_keys: a Noise static key the
// server answers agent handshakes with. The private half is sealed by
// the caller (internal/linkkey) before it gets here.
type ServerLinkKey struct {
	KeyID        string
	PublicKey    []byte
	PrivKeyNonce []byte
	PrivKeyCT    []byte
	State        string
	CreatedAt    time.Time
	RetiredAt    *time.Time
}

func (db *DB) ServerLinkKeys() *ServerLinkKeyRepo { return &ServerLinkKeyRepo{db: db.Pool} }

// ServerLinkKeyRepo reads and writes server_link_keys.
type ServerLinkKeyRepo struct {
	db *Pool
}

const serverLinkKeyCols = `key_id, public_key, privkey_nonce, privkey_ct, state, created_at, retired_at`

// Get returns one key by id (any state), or ErrNotFound.
func (r *ServerLinkKeyRepo) Get(ctx context.Context, keyID string) (*ServerLinkKey, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+serverLinkKeyCols+` FROM server_link_keys WHERE key_id = ?`, keyID)
	k, err := scanServerLinkKey(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return k, err
}

// List returns every key: primary first, then accepted, then
// retired, newest first within each state.
func (r *ServerLinkKeyRepo) List(ctx context.Context) ([]*ServerLinkKey, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+serverLinkKeyCols+` FROM server_link_keys
		ORDER BY CASE state WHEN 'primary' THEN 0 WHEN 'accepted' THEN 1 ELSE 2 END, created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*ServerLinkKey
	for rows.Next() {
		k, err := scanServerLinkKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// InsertPrimary adds k as the new primary key. Any existing primary
// becomes accepted in the same transaction.
func (r *ServerLinkKeyRepo) InsertPrimary(ctx context.Context, k *ServerLinkKey) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`UPDATE server_link_keys SET state = 'accepted' WHERE state = 'primary'`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO server_link_keys (`+serverLinkKeyCols+`)
		VALUES (?, ?, ?, ?, 'primary', ?, NULL)`,
		k.KeyID, k.PublicKey, k.PrivKeyNonce, k.PrivKeyCT, k.CreatedAt.UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

// RetireAccepted retires every accepted (non-primary) key and returns
// how many were retired.
func (r *ServerLinkKeyRepo) RetireAccepted(ctx context.Context, at time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE server_link_keys SET state = 'retired', retired_at = ? WHERE state = 'accepted'`, at.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanServerLinkKey(s interface{ Scan(...any) error }) (*ServerLinkKey, error) {
	var (
		k       ServerLinkKey
		retired sql.NullTime
	)
	if err := s.Scan(&k.KeyID, &k.PublicKey, &k.PrivKeyNonce, &k.PrivKeyCT, &k.State, &k.CreatedAt, &retired); err != nil {
		return nil, err
	}
	if retired.Valid {
		t := retired.Time
		k.RetiredAt = &t
	}
	return &k, nil
}
