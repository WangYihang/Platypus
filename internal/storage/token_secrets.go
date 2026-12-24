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

// NewPATSecret gives a token the secret with this hash. The one before works
// until a time, and one before that ends now. usable is asked with the token
// as it is now; its error ends the change. ErrNotFound for a token that is
// not there.
func (r *AuthTokenRepo) NewPATSecret(ctx context.Context, tokenID string, hash []byte, until time.Time, usable func(*PAT) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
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
	if _, err := tx.ExecContext(ctx, `
		UPDATE auth_tokens
		   SET secret_hash = ?, old_secret_hash = ?, old_secret_until = ?, old_secret_used_at = 0
		 WHERE token_id = ?`,
		p.mark().Put(hash), hex.EncodeToString(p.SecretHash), until.UnixMilli(), tokenID); err != nil {
		return err
	}
	return tx.Commit()
}

// EndOldPATSecret ends the old secret of a token now, if one works.
func (r *AuthTokenRepo) EndOldPATSecret(ctx context.Context, tokenID string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_tokens SET old_secret_until = ? WHERE token_id = ? AND kind = 'pat' AND old_secret_until > ?`,
		now.UnixMilli(), tokenID, now.UnixMilli())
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
