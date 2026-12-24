package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RequireSecondFactor says who must have a second factor. It reads the
// database, not the cache: an error must not look like the default, which asks
// nobody.
func (r *Registry) RequireSecondFactor(ctx context.Context) (string, error) {
	if r.db == nil {
		return secondfactor.RequireNobody, nil
	}
	row, err := r.db.AdminSettings().Get(ctx, KeyAuthRequireSecondFactor)
	if errors.Is(err, storage.ErrNotFound) {
		return secondfactor.RequireNobody, nil
	}
	if err != nil {
		return "", err
	}
	var v string
	if err := json.Unmarshal([]byte(row.Value), &v); err != nil {
		return "", fmt.Errorf("setting %s: %w", KeyAuthRequireSecondFactor, err)
	}
	return v, nil
}
