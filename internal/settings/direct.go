package settings

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Direct tells whether files may go directly between hosts and computers
// (#646). It reads the database: after an error it is off.
func (r *Registry) Direct(ctx context.Context) (bool, error) {
	if r.db == nil {
		return DefaultDirectEnabled, nil
	}
	row, err := r.db.AdminSettings().Get(ctx, KeyDirectEnabled)
	if errors.Is(err, storage.ErrNotFound) {
		return DefaultDirectEnabled, nil
	}
	if err != nil {
		return false, err
	}
	var on bool
	return on, json.Unmarshal([]byte(row.Value), &on)
}
