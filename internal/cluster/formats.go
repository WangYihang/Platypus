package cluster

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// FormatReady implements storage.FormatGate (#484): a new on-disk
// format is written only once every live replica, this one included,
// advertises that it reads it. During a rolling upgrade that is once
// the last replica of the previous release has gone. The live rows are
// cached for one heartbeat interval; on an error the answer is no, so
// the writer keeps the format every replica reads.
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
