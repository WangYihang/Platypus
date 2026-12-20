package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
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
