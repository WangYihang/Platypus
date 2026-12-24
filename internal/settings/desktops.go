package settings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// DesktopsEnabled reads the switch of remote desktops from the database, not
// from the cache, as Tunnels does.
func (r *Registry) DesktopsEnabled(ctx context.Context) (bool, error) {
	if r.db == nil {
		return DefaultDesktopsEnabled, nil
	}
	row, err := r.db.AdminSettings().Get(ctx, KeyDesktopsEnabled)
	if errors.Is(err, storage.ErrNotFound) {
		return DefaultDesktopsEnabled, nil
	}
	if err != nil {
		return false, err
	}
	var on bool
	return on, json.Unmarshal([]byte(row.Value), &on)
}

// IsDesktopKey reports whether key is one of the settings of remote desktops.
func IsDesktopKey(key string) bool { return strings.HasPrefix(key, "desktops.") }
