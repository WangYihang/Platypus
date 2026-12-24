package settings

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Relay tells whether hosts may carry the connections of others to the server
// (#595). It reads the database: an error must not look like off, which ends
// the links of the hosts that need it.
func (r *Registry) Relay(ctx context.Context) (bool, error) {
	on := DefaultRelayEnabled
	if r.db == nil {
		return on, nil
	}
	row, err := r.db.AdminSettings().Get(ctx, KeyRelayEnabled)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return on, nil
	case err != nil:
		return false, err
	}
	if json.Unmarshal([]byte(row.Value), &on) != nil {
		on = DefaultRelayEnabled
	}
	return on, nil
}
