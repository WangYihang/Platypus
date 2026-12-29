package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// ProofState is different once the user has another password, another app for
// codes or other passkeys. It tells nothing about them.
func (r *UserRepo) ProofState(ctx context.Context, userID string) (string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT 'password', password_hash FROM users WHERE id = ?
		UNION ALL SELECT 'app', CAST(created_at_ms AS TEXT) FROM user_totp WHERE user_id = ?
		UNION ALL SELECT 'passkey', id FROM user_passkeys WHERE user_id = ?
		ORDER BY 1, 2`, userID, userID, userID)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	sum := sha256.New()
	for rows.Next() {
		var kind, value string
		if err := rows.Scan(&kind, &value); err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(sum, "%s %q\n", kind, value)
	}
	return hex.EncodeToString(sum.Sum(nil)), rows.Err()
}
