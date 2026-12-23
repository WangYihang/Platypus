package cluster

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// FormatReady implements storage.FormatGate: a new format is written only once
// every live replica says that it reads it, which in a rolling upgrade is when
// the last old one is gone. On an error the answer is no. The rows are cached
// for one heartbeat.
func (n *Node) FormatReady(ctx context.Context, format string) bool {
	live, err := n.liveReplicas(ctx)
	if err != nil {
		return false
	}
	return storage.FormatReadByAll(live, format)
}

func (n *Node) liveReplicas(ctx context.Context) ([]storage.Replica, error) {
	n.formatsMu.Lock()
	defer n.formatsMu.Unlock()
	if n.formatsLive != nil && time.Since(n.formatsAt) < n.cfg.Heartbeat {
		return n.formatsLive, nil
	}
	live, err := n.db.Replicas().Live(ctx, n.LiveSince())
	if err != nil {
		return nil, err
	}
	n.formatsLive, n.formatsAt = live, time.Now()
	return live, nil
}
