package cluster

import (
	"context"
	"time"
)

// BatchCloser closes the bulk upgrade batches a dead replica was
// running (api.FleetUpgradesHandler in production).
type BatchCloser interface {
	CloseOrphanedBatches(ctx context.Context, liveSince time.Time) (int, error)
}

// Janitor is leader-only cleanup after replicas that died without
// leaving cleanly: their agent presence rows, open terminal recordings
// and session audit rows, orphaned upgrade batches, and finally their
// heartbeat rows. Register it with the elector.
func (n *Node) Janitor(batches BatchCloser) func(ctx context.Context) {
	return func(ctx context.Context) {
		t := time.NewTicker(n.cfg.Liveness)
		defer t.Stop()
		for {
			n.sweep(ctx, batches)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}
}

// deadRowRetention is how long a dead replica's heartbeat row is kept
// (for the operator to see) once its other rows were cleaned up.
const deadRowRetention = time.Hour

func (n *Node) sweep(ctx context.Context, batches BatchCloser) {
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
	if batches != nil {
		c, err := batches.CloseOrphanedBatches(ctx, live)
		log("closed upgrade batches of dead replicas", int64(c), err)
	}
	if err := n.db.WSTickets().DeleteExpired(ctx, now); err != nil && ctx.Err() == nil {
		n.logger.Warn("cluster: janitor ws tickets", "error", err.Error())
	}
	ids, err := n.db.Replicas().DeleteDead(ctx, now.Add(-deadRowRetention))
	log("forgot long-dead replicas", int64(len(ids)), err)
}
