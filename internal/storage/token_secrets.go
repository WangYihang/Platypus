package storage

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
)

// SecretWorks says whether what was opened with the secret of this id
// (optoken.SecretID) may go on.
func (p *PAT) SecretWorks(id string, now time.Time) bool {
	return optoken.SecretWorks(id, p.mark().Off(p.SecretHash), p.Old, now)
}

// NewSecret is another secret for a token.
type NewSecret struct {
	Hash []byte
	// OldUntil is how long the one before works, but not longer than the
	// token would have. Zero ends it now.
	OldUntil time.Time
	End      time.Time // the new end of the token; zero keeps the one it has
}

// NewPATSecret gives a token another secret. One from before the last ends
// now. Its permissions count everywhere from now on, also for a server of
// v2.3.0 that is put back on this database. usable is asked with the token
// as it is now; its error ends the change. ErrNotFound for a token that is
// not there.
func (r *AuthTokenRepo) NewPATSecret(ctx context.Context, tokenID string, n NewSecret, usable func(*PAT) error) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p, err := patForUpdate(ctx, tx, tokenID)
	if err != nil {
		return err
	}
	if err := usable(p); err != nil {
		return err
	}
	until, end := n.OldUntil, p.ExpiresAt
	if !n.End.IsZero() {
		end = n.End
	}
	for _, e := range []time.Time{p.ExpiresAt, end} {
		if e.Before(until) {
			until = e
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE auth_tokens
		   SET secret_hash = ?, old_secret_hash = ?, old_secret_until = ?, old_secret_used_at = 0, expires_at = ?, scopes_enforced = 1
		 WHERE token_id = ?`,
		p.mark().Put(n.Hash), hex.EncodeToString(p.SecretHash), max(0, until.UnixMilli()), end.UTC(), tokenID); err != nil {
		return err
	}
	return tx.Commit()
}

// EndOldPATSecret ends the old secret of a token now, if one works: with the
// time 0, so that a server whose clock is behind refuses it, too.
func (r *AuthTokenRepo) EndOldPATSecret(ctx context.Context, tokenID string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_tokens SET old_secret_until = 0 WHERE token_id = ? AND kind = 'pat' AND old_secret_until > ?`,
		tokenID, now.UnixMilli())
	return err
}

// TouchOldSecret notes a use of the old secret with this id. By then the
// token may have yet another one.
func (r *AuthTokenRepo) TouchOldSecret(ctx context.Context, tokenID, secretID string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_tokens SET old_secret_used_at = ?
		 WHERE token_id = ? AND substr(old_secret_hash, 1, ?) = ? AND old_secret_used_at < ?`,
		at.UnixMilli(), tokenID, len(secretID), secretID, at.UnixMilli())
	return err
}
