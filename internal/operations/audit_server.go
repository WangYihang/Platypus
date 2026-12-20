package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RecordServerEvent writes the activity row of something the server
// itself did, not on any caller's behalf: its start and stop (action
// server.start, server.stop). Everything done for a caller is recorded
// by its operation's audit interceptor instead.
func RecordServerEvent(ctx context.Context, action string, meta map[string]any) {
	activity.RecordWithContext(ctx, activity.Input{
		ActorType:   storage.ActorTypeSystem,
		Category:    storage.CategoryServer,
		Action:      action,
		TargetType:  "server",
		TargetLabel: "platypus-server",
		Meta:        meta,
	})
}
