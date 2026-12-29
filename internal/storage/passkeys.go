package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
)

// FormatPasskeys: a session may come from a passkey. An older server would send
// it to the page that sets up a second factor, so nobody can add one until every
// replica knows them.
const FormatPasskeys = "passkeys"

// Errors about a passkey.
var (
	ErrChallengeUsed   = errors.New("storage: the challenge was answered already")
	ErrPasskeyChanged  = errors.New("storage: the passkey was removed or used since")
	ErrPasskeyExists   = errors.New("storage: the passkey is known already")
	ErrTooManyPasskeys = errors.New("storage: the user has too many passkeys")
)

// Passkey is one of a user.
type Passkey struct {
	ID, UserID string
	// RPID is the host name that it belongs to.
	RPID string
	Name string
	// Credential is its public part, as passkey.Marshal writes it.
	Credential string
	CreatedAt  time.Time
	LastUsedAt time.Time // zero if never
}

// Challenge is one that was answered.
type Challenge struct {
	Hash string
	Ends time.Time
}

// PasskeyUse is an answer that was found right.
type PasskeyUse struct {
	// Passkey is the one it was checked with.
	Passkey *Passkey
	// Credential is that with the new counter.
	Credential string
	Challenge  Challenge
	At         time.Time
}

// PasskeyRepo reads and writes user_passkeys and what goes with it.
type PasskeyRepo struct{ db *Pool }

// Passkeys returns the repository of passkeys.
func (db *DB) Passkeys() *PasskeyRepo { return &PasskeyRepo{db: db.Pool} }

const passkeySelect = `SELECT id, user_id, rp_id, name, credential, created_at_ms, last_used_at_ms FROM user_passkeys ` //nolint:gosec // G101: no password, but the names of columns

// Get returns a passkey, or ErrNotFound.
func (r *PasskeyRepo) Get(ctx context.Context, id string) (*Passkey, error) {
	list, err := r.list(ctx, `WHERE id = ?`, id)
	if err == nil && len(list) == 0 {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// OfUser returns the passkeys of a user, the oldest first.
func (r *PasskeyRepo) OfUser(ctx context.Context, userID string) ([]*Passkey, error) {
	return r.list(ctx, `WHERE user_id = ? ORDER BY created_at_ms, id`, userID)
}

func (r *PasskeyRepo) list(ctx context.Context, where string, args ...any) ([]*Passkey, error) {
	rows, err := r.db.QueryContext(ctx, passkeySelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*Passkey
	for rows.Next() {
		var p Passkey
		var created, used int64
		if err := rows.Scan(&p.ID, &p.UserID, &p.RPID, &p.Name, &p.Credential, &created, &used); err != nil {
			return nil, err
		}
		p.CreatedAt = time.UnixMilli(created).UTC()
		if used > 0 {
			p.LastUsedAt = time.UnixMilli(used).UTC()
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

// AnyFor reports whether somebody has a passkey for the host name.
func (r *PasskeyRepo) AnyFor(ctx context.Context, rpID string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM user_passkeys WHERE rp_id = ? LIMIT 1) p`, rpID).Scan(&n)
	return n > 0, err
}

// PasskeyNames are the host names of the passkeys of each user, once for each
// passkey.
func (r *PasskeyRepo) PasskeyNames(ctx context.Context) (map[string][]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT user_id, rp_id FROM user_passkeys`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = append(out[id], name)
	}
	return out, rows.Err()
}

// Add stores a new passkey with the challenge that it answers. A user has at
// most limit. The session of the caller is held until it is done (WriteCheck): one
// that has ended adds none, and a reset that ends them removes this one too.
func (r *PasskeyRepo) Add(ctx context.Context, p *Passkey, c Challenge, limit int) error {
	return r.inTx(ctx, func(tx *sql.Tx) error {
		if err := useChallenge(ctx, tx, c, p.CreatedAt); err != nil {
			return err
		}
		if err := mustLive(ctx, tx, p.UserID); err != nil {
			return err
		}
		n, err := txCount(ctx, tx, `SELECT COUNT(*) FROM user_passkeys WHERE user_id = ?`, p.UserID)
		if err != nil {
			return err
		}
		if n >= limit {
			return ErrTooManyPasskeys
		}
		added, err := execCount(ctx, tx, `
			INSERT INTO user_passkeys (id, user_id, rp_id, name, credential, created_at_ms) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO NOTHING`, p.ID, p.UserID, p.RPID, p.Name, p.Credential, p.CreatedAt.UnixMilli())
		if err == nil && added == 0 {
			return ErrPasskeyExists
		}
		return err
	})
}

// Use stores that a passkey was used, for something other than a new session
// (AuthTokenRepo.CreateSessionWith).
func (r *PasskeyRepo) Use(ctx context.Context, u *PasskeyUse) error {
	return r.inTx(ctx, func(tx *sql.Tx) error { return usePasskey(ctx, tx, u) })
}

func usePasskey(ctx context.Context, tx *sql.Tx, u *PasskeyUse) error {
	if err := useChallenge(ctx, tx, u.Challenge, u.At); err != nil {
		return err
	}
	// Two at the same moment read one counter: only one of them may count.
	n, err := execCount(ctx, tx, `UPDATE user_passkeys SET credential = ?, last_used_at_ms = ? WHERE id = ? AND credential = ?`,
		u.Credential, u.At.UnixMilli(), u.Passkey.ID, u.Passkey.Credential)
	if err == nil && n == 0 {
		return ErrPasskeyChanged
	}
	return err
}

// challengeKept is how long one is kept after its end, for replicas whose clocks
// differ.
const challengeKept = time.Hour

func useChallenge(ctx context.Context, tx *sql.Tx, c Challenge, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM used_challenges WHERE expires_at_ms < ?`, now.Add(-challengeKept).UnixMilli()); err != nil {
		return err
	}
	n, err := execCount(ctx, tx, `INSERT INTO used_challenges (hash, expires_at_ms) VALUES (?, ?) ON CONFLICT (hash) DO NOTHING`, c.Hash, c.Ends.UnixMilli())
	if err == nil && n == 0 {
		return ErrChallengeUsed
	}
	return err
}

// Rename names a passkey of the user, or returns ErrNotFound.
func (r *PasskeyRepo) Rename(ctx context.Context, userID, id, name string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE user_passkeys SET name = ? WHERE id = ? AND user_id = ?`, name, id, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}

// Remove deletes a passkey of the user and ends the sessions made with it but
// keep. It also ends every sign-in for terminals that one of them gave, even one
// that has ended since, and keep too. It returns their ids.
func (r *PasskeyRepo) Remove(ctx context.Context, userID, id, keep string, at time.Time) (ended []string, err error) {
	const made = `(SELECT token_id FROM passkey_sessions WHERE passkey_id = ?)`
	err = r.inTx(ctx, func(tx *sql.Tx) error {
		// First, so that a sign-in with it at the same moment is refused or seen.
		n, err := execCount(ctx, tx, `DELETE FROM user_passkeys WHERE id = ? AND user_id = ?`, id, userID)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		end := func(which string, args ...any) error {
			ids, err := revokeWhere(ctx, tx, userID, "passkey removed", at, which, args...)
			ended = append(ended, ids...)
			return err
		}
		if err := end(`token_id IN `+made+` AND token_id <> ?`, id, keep); err != nil {
			return err
		}
		// After the sessions: one that is giving a sign-in holds its row until
		// that can be seen here (CreateSessionWith).
		return end(`kind = 'user_session' AND user_id = ? AND substr(token_id, 1, ?) = ? AND description IN `+made,
			userID, len(optoken.TerminalsPrefix), optoken.TerminalsPrefix, id)
	})
	return ended, err
}

// revokeWhere revokes the live tokens that match and returns their ids.
func revokeWhere(ctx context.Context, tx *sql.Tx, byUser, reason string, at time.Time, which string, args ...any) ([]string, error) {
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := tx.QueryContext(ctx, `
		UPDATE auth_tokens SET revoked_at = ?, revoked_by_user = ?, revoked_reason = ?
		 WHERE revoked_at IS NULL AND `+which+`
		RETURNING token_id`, append([]any{at.UTC(), byUser, reason}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RemoveAll deletes the passkeys of a user, of a role that check allows, and
// returns how many. It ends no session.
func (r *PasskeyRepo) RemoveAll(ctx context.Context, userID string, check RoleCheck) (n int64, err error) {
	err = r.inTx(ctx, func(tx *sql.Tx) error {
		if err := check.ofUser(ctx, tx, userID); err != nil {
			return err
		}
		n, err = deletePasskeys(ctx, tx, userID)
		return err
	})
	return n, err
}

func deletePasskeys(ctx context.Context, tx *sql.Tx, userID string) (int64, error) {
	return execCount(ctx, tx, `DELETE FROM user_passkeys WHERE user_id = ?`, userID)
}

// MadeSession reports whether a session was signed in with a passkey.
func (r *PasskeyRepo) MadeSession(ctx context.Context, tokenID string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkey_sessions WHERE token_id = ?`, tokenID).Scan(&n)
	return n > 0, err
}

func (r *PasskeyRepo) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
