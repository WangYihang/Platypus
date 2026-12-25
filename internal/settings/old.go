package settings

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/storage"
)

// oldKeys are settings that are gone. The two of v2.3.0 had no effect: how long
// a sign-in lasts is not a setting.
var oldKeys = []string{"auth.access_token_ttl", "auth.refresh_token_ttl"}

// RemoveOld deletes the stored values of settings that are gone and returns
// their keys, so that an administrator hears of it once.
func (r *Registry) RemoveOld(ctx context.Context) ([]string, error) {
	var found []string
	for _, key := range oldKeys {
		if _, err := r.db.AdminSettings().Get(ctx, key); errors.Is(err, storage.ErrNotFound) {
			continue
		} else if err != nil {
			return found, err
		}
		if err := r.db.AdminSettings().Delete(ctx, key); err != nil {
			return found, err
		}
		found = append(found, key)
	}
	return found, nil
}
