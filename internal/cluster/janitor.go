package cluster

import (
	"context"
	"time"
)

// Janitor is leader-only cleanup after replicas that died without
// leaving cleanly: their agent presence rows, open terminal recordings,
// session audit rows, tunnels and host work, and finally their heartbeat rows. It also drops
// WebSocket tickets and counts of wrong passwords that have expired. Register it
// with the elector.
func (n *Node) Janitor(ctx context.Context) {
	t := time.NewTicker(n.cfg.Liveness)
	defer t.Stop()
	for {
		n.sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// deadRowRetention is how long a dead replica's heartbeat row is kept
// (for the operator to see) once its other rows were cleaned up.
const deadRowRetention = time.Hour

func (n *Node) sweep(ctx context.Context) {
	live := n.LiveSince()
	now := time.Now().UTC()
	log := func(what string, k int64, err error) {
		switch {
		case err != nil && ctx.Err() == nil:
			n.logger.Warn("cluster: janitor "+what+" failed", "error", err.Error())
		case k > 0:
			n.logger.Info("cluster: janitor "+what, "rows", k)
		}
	}
	k, err := n.db.AgentPresence().SweepDead(ctx, live)
	log("dropped presence of dead replicas", k, err)
	k, err = n.db.TerminalRecordings().MarkDeadReplicasAbandoned(ctx, "server replica stopped before the session ended", now, live)
	log("closed recordings of dead replicas", k, err)
	k, err = n.db.Sessions().StampDeadReplicaRowsClosed(ctx, live)
	log("closed session audit rows of dead replicas", k, err)
	k, err = n.db.Tunnels().DeleteOfDeadReplicas(ctx, live)
	log("forgot tunnels of dead replicas", k, err)
	k, err = n.db.HostWork().DeleteOfDeadReplicas(ctx, live)
	log("forgot host work of dead replicas", k, err)
	if err := n.db.WSTickets().DeleteExpired(ctx, now); err != nil && ctx.Err() == nil {
		n.logger.Warn("cluster: janitor ws tickets", "error", err.Error())
	}
	if err := n.db.LoginThrottle().DeleteExpired(ctx, now); err != nil && ctx.Err() == nil {
		n.logger.Warn("cluster: janitor login throttle", "error", err.Error())
	}
	ids, err := n.db.Replicas().DeleteDead(ctx, now.Add(-deadRowRetention))
	log("forgot long-dead replicas", int64(len(ids)), err)
}
