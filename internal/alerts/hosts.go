package alerts

import (
	"context"
	"slices"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Hosts notes which hosts went online or offline since the last time,
// for the channels that want to know. The state is stored, so a restart
// or another server repeats nothing. A new leader waits until agents had
// time to reconnect before it calls a host offline.
func (e *Engine) Hosts(ctx context.Context) error {
	now := e.now()
	for after := ""; ; {
		changes, err := e.db.Alerts().HostChanges(ctx, now.Add(-onlineWindow), after, batch)
		if err != nil || len(changes) == 0 {
			return err
		}
		after = changes[len(changes)-1].ID
		if now.Before(e.offlineFrom) {
			changes = slices.DeleteFunc(changes, func(h storage.HostChange) bool { return !h.Online && !h.Quiet })
		}
		if err := e.db.Alerts().NoteHostChanges(ctx, changes, now); err != nil {
			return err
		}
	}
}

func hostEvent(h storage.NoticedHost) string {
	if h.Online {
		return "online"
	}
	return "offline"
}
