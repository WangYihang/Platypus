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
	host := connectTarget(db, agentID, projectID)
	if host == nil {
		return
	}
	// No host.OS gate here: on non-Linux agents the Linux-only
	// collector plugins aren't installed and the call returns
	// plugin_not_installed, which is ignored. Avoids skipping
	// collection when the cached OS column is stale or
	// distro-flavoured.
	run := func(name string, fn func(context.Context) error) {
		ctx, stop := context.WithTimeout(context.Background(), Timeout)
		defer stop()
		if err := fn(ctx); err != nil && !PluginUnavailable(err) {
			log.L.Warn("host inventory: "+name+" collection failed",
				"host_id", host.ID, "agent_id", agentID, "error", err.Error())
		}
	}
	run("environment", func(ctx context.Context) error {
		_, err := CollectEnvironment(ctx, svc, db, host)
		return err
	})
	run("command history", func(ctx context.Context) error {
		_, err := CollectCommandHistory(ctx, svc, db, host)
		return err
	})
}

// connectTarget returns the host behind agentID when it belongs to
// projectID and its policy allows collection, else nil.
func connectTarget(db *storage.DB, agentID, projectID string) *storage.Host {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	host, err := db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Debug("host inventory: host lookup failed", "agent_id", agentID, "error", err.Error())
		}
		return nil
	}
	if host.ProjectID != projectID {
		return nil
	}
	pol, err := db.InventoryPolicies().Effective(ctx, host.ProjectID, host.ID)
	if err != nil {
		log.L.Warn("host inventory: policy lookup failed", "host_id", host.ID, "error", err.Error())
		return nil
	}
	if pol != nil && pol.Mode == storage.InventoryModeDisabled {
		log.L.Debug("host inventory: collection disabled by policy", "host_id", host.ID)
		return nil
	}
	return host
}
