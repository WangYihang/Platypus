package operations

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// summary aggregates the plugin versions held back from each host
// because its agent is too old (#406) with each host's build against
// latest. Only affected hosts are listed.
func (u *AgentUpgrades) summary(ctx context.Context, projectID, latest string) (UpgradeSummary, error) {
	out := UpgradeSummary{
		LatestAgentVersion: latest,
		HeldBackPlugins:    []HeldBackPlugin{},
		Hosts:              []UpgradeSummaryHost{},
	}
	hosts, err := u.db.Hosts().ListByProject(ctx, projectID)
	if err != nil {
		return out, err
	}
	blocks, err := u.db.PluginInstallBlocks().ListByProject(ctx, projectID)
	if err != nil {
		return out, err
	}
	byAgent := map[string][]storage.PluginInstallBlock{}
	for _, b := range blocks {
		byAgent[b.AgentID] = append(byAgent[b.AgentID], b)
	}
	agg := heldBackAggregate{plugins: map[heldBackKey]*HeldBackPlugin{}, ids: map[string]bool{}}
	for _, host := range hosts {
		if host.AgentID == "" {
			continue
		}
		row := u.summaryRow(host, latest, byAgent[host.AgentID], &agg)
		if !row.HeldBack && !row.Outdated {
			continue
		}
		out.add(row)
	}
	for _, p := range agg.plugins {
		out.HeldBackPlugins = append(out.HeldBackPlugins, *p)
	}
	sort.Slice(out.HeldBackPlugins, func(i, j int) bool {
		a, b := out.HeldBackPlugins[i], out.HeldBackPlugins[j]
		if a.PluginID != b.PluginID {
			return a.PluginID < b.PluginID
		}
		return a.Version < b.Version
	})
	out.HeldBackPluginCount = len(agg.ids)
	return out, nil
}

func (s *UpgradeSummary) add(row UpgradeSummaryHost) {
	s.AffectedHosts++
	if row.Online {
		s.OnlineAffectedHosts++
	}
	if row.HeldBack {
		s.HeldBackHosts++
	}
	if row.Outdated {
		s.OutdatedHosts++
	}
	s.Hosts = append(s.Hosts, row)
}

type heldBackKey struct{ id, version string }

// heldBackAggregate counts held-back plugin versions across hosts.
type heldBackAggregate struct {
	plugins map[heldBackKey]*HeldBackPlugin
	ids     map[string]bool
}

func (a *heldBackAggregate) add(b storage.PluginInstallBlock) {
	a.ids[b.PluginID] = true
	k := heldBackKey{b.PluginID, b.Version}
	p := a.plugins[k]
	if p == nil {
		p = &HeldBackPlugin{PluginID: b.PluginID, Version: b.Version, Reasons: []string{}}
		a.plugins[k] = p
	}
	p.Hosts++
	if !slices.Contains(p.Reasons, b.Reason) {
		p.Reasons = append(p.Reasons, b.Reason)
	}
}

func (u *AgentUpgrades) summaryRow(host *storage.Host, latest string, blocks []storage.PluginInstallBlock, agg *heldBackAggregate) UpgradeSummaryHost {
	row := UpgradeSummaryHost{
		HostID:       host.ID,
		AgentID:      host.AgentID,
		Hostname:     host.Hostname,
		Online:       u.online(host.AgentID),
		BuildVersion: host.BuildVersion,
		LegacyAgent:  host.AgentSupport == nil,
		Outdated:     AgentVersionOlder(host.BuildVersion, latest),
		Blocks:       []PluginInstallBlock{},
	}
	for _, b := range blocks {
		missing := append([]string{}, b.Missing...)
		row.Blocks = append(row.Blocks, PluginInstallBlock{
			PluginID: b.PluginID, Version: b.Version, Reason: b.Reason, Missing: missing,
			Source: b.Source, CreatedAtMs: b.CreatedAt, UpdatedAtMs: b.UpdatedAt,
		})
		// An "unsupported plugin" block is not fixed by an agent
		// upgrade; it shows on the host but does not count.
		if !strings.HasPrefix(b.Reason, plugincompat.NeedsUpgradePrefix) {
			continue
		}
		row.HeldBack = true
		agg.add(b)
	}
	return row
}

// ---- shared batches (#425) ---------------------------------------------

func batchStatus(b UpgradeBatch) string {
	if b.Done {
		return storage.UpgradeBatchDone
	}
	return storage.UpgradeBatchRunning
}

func (u *AgentUpgrades) createShared(ctx context.Context, b UpgradeBatch) {
	if u.shared == nil {
		return
	}
	raw, _ := json.Marshal(b)
	now := u.Now()
	if err := u.shared.Create(ctx, storage.UpgradeBatch{
		ID: b.ID, ProjectID: b.ProjectID, OwnerReplica: u.replicaID,
		Status: batchStatus(b), State: string(raw), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		log.L.Warn("agent upgrade batch: share", "batch_id", b.ID, "error", err.Error())
	}
}

// saveShared writes b's current state; progress-only updates at most
// once per sharedSaveInterval unless force.
func (u *AgentUpgrades) saveShared(b *upgradeBatch, force bool) {
	if u.shared == nil {
		return
	}
	now := u.Now()
	u.mu.Lock()
	if !force && now.Sub(b.savedAt) < sharedSaveInterval {
		u.mu.Unlock()
		return
	}
	b.savedAt = now
	snap := cloneBatch(b.json)
	u.mu.Unlock()
	raw, _ := json.Marshal(snap)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := u.shared.Update(ctx, snap.ID, batchStatus(snap), string(raw), now); err != nil {
		log.L.Warn("agent upgrade batch: save", "batch_id", snap.ID, "error", err.Error())
	}
}

func (u *AgentUpgrades) loadShared(ctx context.Context, id string) (UpgradeBatch, bool) {
	if u.shared == nil {
		return UpgradeBatch{}, false
	}
	row, err := u.shared.Get(ctx, id)
	if err != nil {
		return UpgradeBatch{}, false
	}
	var b UpgradeBatch
	if json.Unmarshal([]byte(row.State), &b) != nil {
		return UpgradeBatch{}, false
	}
	return b, true
}

// sharedBusy maps agent_id → batch id for the agents another replica's
// unfinished batch has queued or running.
func (u *AgentUpgrades) sharedBusy(ctx context.Context) map[string]string {
	out := map[string]string{}
	if u.shared == nil {
		return out
	}
	rows, err := u.shared.Unfinished(ctx)
	if err != nil {
		return out
	}
	for _, row := range rows {
		if row.OwnerReplica == u.replicaID {
			continue // this replica's own batches are in busy
		}
		var b UpgradeBatch
		if json.Unmarshal([]byte(row.State), &b) != nil {
			continue
		}
		for _, it := range b.Items {
			if it.State == UpgradeItemQueued || it.State == UpgradeItemRunning {
				out[it.AgentID] = b.ID
			}
		}
	}
	return out
}

// CloseOrphanedBatches finishes the unfinished batches of replicas
// without a heartbeat after liveSince: their queued and running items
// become errors (the upgrade may or may not have happened; the host
// page shows the agent's version). The cluster janitor calls it on the
// leader.
func (u *AgentUpgrades) CloseOrphanedBatches(ctx context.Context, liveSince time.Time) (int, error) {
	if u.shared == nil {
		return 0, nil
	}
	rows, err := u.shared.DeadOwned(ctx, liveSince)
	if err != nil {
		return 0, err
	}
	now := u.Now()
	closed := 0
	for _, row := range rows {
		b := orphanedBatch(row, now)
		raw, _ := json.Marshal(b)
		if err := u.shared.Update(ctx, row.ID, storage.UpgradeBatchDone, string(raw), now); err != nil {
			return closed, err
		}
		closed++
	}
	if err := u.shared.DeleteFinishedBefore(ctx, now.Add(-u.Retention)); err != nil {
		return closed, err
	}
	return closed, nil
}

// orphanedBatch is row's batch closed at now.
func orphanedBatch(row storage.UpgradeBatch, now time.Time) UpgradeBatch {
	var b UpgradeBatch
	if json.Unmarshal([]byte(row.State), &b) != nil {
		b = UpgradeBatch{ID: row.ID, ProjectID: row.ProjectID}
	}
	for i := range b.Items {
		it := &b.Items[i]
		if it.State == UpgradeItemQueued || it.State == UpgradeItemRunning {
			it.State = UpgradeItemError
			it.ErrorMessage = "server replica stopped during the upgrade"
			it.FinishedAtMs = now.UnixMilli()
		}
	}
	b.Done, b.FinishedAtMs = true, now.UnixMilli()
	return b
}
