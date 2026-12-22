package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Agent upgrade batches of replicas from before bulk tasks (#533). Such a
// replica keeps its batches in memory and mirrors them to
// agent_upgrade_batches; during a rolling upgrade they may still run.
//
// DELETE one release after the one that stores upgrades as bulk tasks
// (#533 step 6), with storage.UpgradeBatchesRepo, its test and the table:
// this file, its two callers in ops_upgrades.go and the old-batch part of
// ops_upgrades_bulk_test.go.

// oldUpgradesSince is the oldest heartbeat of a live replica. A server
// running alone has no old replica beside it.
func (b *BulkTasks) oldUpgradesSince() time.Time {
	if b.LiveSince == nil {
		return time.Now()
	}
	return b.LiveSince()
}

// oldUpgradesRunning maps each agent an old replica is upgrading, or has
// queued, to its batch.
func (b *BulkTasks) oldUpgradesRunning(ctx context.Context) (map[string]string, error) {
	rows, err := b.db.UpgradeBatches().Unfinished(ctx, b.oldUpgradesSince())
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i := range rows {
		batch := readOldUpgradeBatch(&rows[i])
		for _, it := range batch.Items {
			if it.State == UpgradeItemQueued || it.State == UpgradeItemRunning {
				out[it.AgentID] = batch.ID
			}
		}
	}
	return out, nil
}

// oldUpgradeBatch is the batch id of project from an old replica.
func (b *BulkTasks) oldUpgradeBatch(ctx context.Context, project, id string) (*UpgradeBatch, error) {
	row, err := b.db.UpgradeBatches().Get(ctx, id, b.oldUpgradesSince())
	if errors.Is(err, storage.ErrNotFound) || (err == nil && row.ProjectID != project) {
		return nil, Errorf(apierror.CodeNotFound, "batch not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read upgrade batch", Err: err}
	}
	batch := readOldUpgradeBatch(row)
	if batch.ID == "" {
		return nil, Errorf(apierror.CodeNotFound, "batch not found")
	}
	return &batch, nil
}

// readOldUpgradeBatch is row's batch. When the replica running it is
// gone, its open items are errors: the upgrade may or may not have
// happened, and the host page shows the agent's version.
func readOldUpgradeBatch(row *storage.UpgradeBatch) UpgradeBatch {
	var b UpgradeBatch
	if json.Unmarshal([]byte(row.State), &b) != nil {
		return UpgradeBatch{}
	}
	if b.Done || row.Running {
		return b
	}
	b.Done, b.FinishedAtMs = true, row.UpdatedAt.UnixMilli()
	for i := range b.Items {
		if it := &b.Items[i]; it.State == UpgradeItemQueued || it.State == UpgradeItemRunning {
			it.State, it.ErrorMessage, it.FinishedAtMs = UpgradeItemError, "server replica stopped during the upgrade", b.FinishedAtMs
		}
	}
	return b
}
