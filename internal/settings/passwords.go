package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// MinPasswordLength is the fewest characters of a new password. It reads the
// database, not the cache of a Registry, which on another replica could be old: a
// page would then name one number and the server ask for another. The commands of
// platypus-server, which have no Registry, use it too.
func MinPasswordLength(ctx context.Context, db *storage.DB) (int, error) {
	row, err := db.AdminSettings().Get(ctx, KeyAuthMinPasswordLength)
	if errors.Is(err, storage.ErrNotFound) {
		return user.DefaultMinPasswordLength, nil
	}
	if err != nil {
		return 0, err
	}
	var n int
	if err := json.Unmarshal([]byte(row.Value), &n); err != nil {
		return 0, fmt.Errorf("setting %s: %w", KeyAuthMinPasswordLength, err)
	}
	return min(max(n, user.MinPasswordLength), user.MaxMinPasswordLength), nil
}
