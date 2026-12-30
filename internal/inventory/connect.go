package inventory

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// CollectOnConnect runs the collectors after an agent link connects, each
// one through turn, which waits for its turn and returns false once ctx, the
// link's, has ended. What was collected within its interval is left out: a host
// behind others changes its link with its way. It is best effort: a missing plugin, an offline agent
// or a policy that disables collection never affects the link itself.
func CollectOnConnect(ctx context.Context, db *storage.DB, svc *core.AgentLinkService, s ScheduleSettings, agentID, projectID string, turn func(do func()) bool) {
	defer onConnect.begin(agentID)()
	for _, kind := range Kinds {
		if !turn(func() { collectOnConnect(ctx, db, svc, s, agentID, projectID, kind) }) {
			return
		}
	}
}

// collectOnConnect reads the policy only at its turn, as it can change during
// the wait. A missing plugin is not an error here, the status says so.
func collectOnConnect(ctx context.Context, db *storage.DB, svc *core.AgentLinkService, s ScheduleSettings, agentID, projectID, kind string) {
	host, pol := connectTarget(ctx, db, agentID, projectID)
	if host == nil || !pol.AutoCollects(kind) || !canAsk(kind, host.OS) {
		return
	}
	if plugincompat.Resolve(host.AgentSupport).HasFeature(plugincompat.FeatureLookOnly) && RefusedByLookOnly(kind, host.OS) {
		return
	}
	ctx, stop := context.WithTimeout(ctx, Timeout)
	defer stop()
	if !Wanted(ctx, db, host.ID, kind) {
		return
	}
	if ok, err := recent(ctx, db, s, host, kind, time.Now()); ok {
		return
	} else if err != nil {
		log.L.Warn("host inventory: cannot tell when "+kind+" was collected", "host_id", host.ID, "error", err.Error())
	}
	if err := Refresh(ctx, svc, db, host, kind, storage.InventoryTriggerConnect); err != nil && !PluginUnavailable(err) && !givenUp(ctx) {
		log.L.Warn("host inventory: "+kind+" collection failed",
			"host_id", host.ID, "agent_id", agentID, "error", err.Error())
	}
}

// connectTarget returns the host behind agentID and its effective
// policy when the host belongs to projectID and the policy allows
// collection, else a nil host.
func connectTarget(ctx context.Context, db *storage.DB, agentID, projectID string) (*storage.Host, *storage.InventoryPolicy) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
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
