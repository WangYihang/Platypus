package guardfixture

import (
	"context"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Storage reads a host directly.
func Storage(ctx context.Context, db *storage.DB) {
	_, _ = db.Hosts().GetByAgentID(ctx, "a")
}
