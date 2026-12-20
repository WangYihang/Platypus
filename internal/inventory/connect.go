package inventory

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// CollectOnConnect runs both collectors after an agent link connects.
// It is best effort: a missing plugin, an offline agent or a policy
// that disables collection never affects the link itself.
func CollectOnConnect(db *storage.DB, svc *core.AgentLinkService, agentID, projectID string) {
	host, pol := connectTarget(db, agentID, projectID)
	if host == nil {
		return
	}
	// No host.OS gate here: on non-Linux agents the Linux-only
	// collector plugins aren't installed and the call returns
	// plugin_not_installed, which is only recorded in the status.
	// Avoids skipping collection when the cached OS column is stale
	// or distro-flavoured.
	for _, kind := range Kinds {
		if !pol.AutoCollects(kind) {
			continue
		}
		ctx, stop := context.WithTimeout(context.Background(), Timeout)
		err := Refresh(ctx, svc, db, host, kind, storage.InventoryTriggerConnect)
		stop()
		if err != nil && !PluginUnavailable(err) {
			log.L.Warn("host inventory: "+kind+" collection failed",
				"host_id", host.ID, "agent_id", agentID, "error", err.Error())
		}
	}
}

// connectTarget returns the host behind agentID and its effective
// policy when the host belongs to projectID and the policy allows
// collection, else a nil host.
func connectTarget(db *storage.DB, agentID, projectID string) (*storage.Host, *storage.InventoryPolicy) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	host, err := db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Debug("host inventory: host lookup failed", "agent_id", agentID, "error", err.Error())
		}
		return nil, nil
	}
	if host.ProjectID != projectID {
		return nil, nil
	}
	pol, err := db.InventoryPolicies().Effective(ctx, host.ProjectID, host.ID)
	if err != nil {
		log.L.Warn("host inventory: policy lookup failed", "host_id", host.ID, "error", err.Error())
		return nil, nil
	}
	if pol != nil && pol.Mode == storage.InventoryModeDisabled {
		log.L.Debug("host inventory: collection disabled by policy", "host_id", host.ID)
		return nil, nil
	}
	return host, pol
}
