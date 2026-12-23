package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// PluginBlocks is the storage of the server's own plugin reconcile
// (not a route): what an agent advertised it can run, and the plugin
// versions held back from it because it cannot. Like
// TransferRecorder, it is server-internal bookkeeping with no caller
// to authorize.
type PluginBlocks struct {
	db *storage.DB
}

// NewPluginBlocks returns the store over db, nil without one (refusals
// are then only logged, every agent treated as legacy).
func NewPluginBlocks(db *storage.DB) *PluginBlocks {
	if db == nil {
		return nil
	}
	return &PluginBlocks{db: db}
}

// Support is what agentID can run. A nil store, or no host row for the
// agent, means nothing is known about it: legacy, the conservative
// choice.
func (b *PluginBlocks) Support(ctx context.Context, agentID string) plugincompat.Support {
	if b == nil {
		return plugincompat.Resolve(nil)
	}
	s, err := b.db.Hosts().AgentSupportByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.Warn("plugin compat: load agent support for %s: %v", agentID, err)
		}
		return plugincompat.Resolve(nil)
	}
	return s
}

// ListByAgent lists the agent's recorded refusals.
func (b *PluginBlocks) ListByAgent(ctx context.Context, agentID string) ([]storage.PluginInstallBlock, error) {
	return b.db.PluginInstallBlocks().ListByAgent(ctx, agentID)
}

// Record stores a refusal; changed reports a new one or a new reason.
func (b *PluginBlocks) Record(ctx context.Context, blk storage.PluginInstallBlock, now time.Time) (changed bool, err error) {
	return b.db.PluginInstallBlocks().Record(ctx, blk, now)
}

// DeleteMany drops the agent's refusals of pluginIDs.
func (b *PluginBlocks) DeleteMany(ctx context.Context, agentID string, pluginIDs []string) (int64, error) {
	return b.db.PluginInstallBlocks().DeleteMany(ctx, agentID, pluginIDs)
}

// SystemScopeChange is how upgrading installed to the system build
// with manifest, granted granted, changes what it may do (#475).
func SystemScopeChange(installed *v2pb.PluginInfo, manifest []byte, granted []string) (*ScopeChange, error) {
	m, err := pluginbundle.ParseManifest(manifest)
	if err != nil {
		return nil, err
	}
	return computeScopeChange(installed, m, pluginbundle.SystemPublisherKeyID(), granted), nil
}

// RecordSystemScopeWidened logs that the reconcile upgraded a system
// plugin on agentID to a build that widens its scope, and records an
// activity row (plugin.system.scope_widened). System plugins need no
// approval (#475); the row lets an operator see what changed.
func (b *PluginBlocks) RecordSystemScopeWidened(ctx context.Context, agentID string, ch *ScopeChange) {
	log.Warn("plugin sync: system plugin %s %s -> %s on %s widens its scope (known=%v added=%v widened=%v)",
		ch.PluginID, ch.FromVersion, ch.ToVersion, agentID, ch.Known, ch.AddedFamilies, ch.Widened)
	if b == nil {
		return
	}
	in := activity.Input{
		ActorType: storage.ActorTypeSystem, ActorUser: "system:reconcile",
		Category: storage.CategoryAgent, Action: "plugin.system.scope_widened",
		TargetType: "agent", TargetID: agentID, TargetLabel: agentID,
		Outcome: storage.OutcomeSuccess, At: time.Now().UTC(),
		Meta: map[string]any{
			"plugin_id": ch.PluginID, "from_version": ch.FromVersion, "to_version": ch.ToVersion,
			"known": ch.Known, "added_families": ch.AddedFamilies, "widened": ch.Widened,
			"revoked": ch.Revoked, "granted_capabilities": ch.Granted, "scope_digest": ch.Digest,
		},
	}
	if h, err := b.db.Hosts().GetByAgentID(ctx, agentID); err == nil {
		pid := h.ProjectID
		in.ProjectID = &pid
		if h.Hostname != "" {
			in.TargetLabel = h.Hostname
		}
	}
	activity.RecordWithContext(ctx, in)
}
