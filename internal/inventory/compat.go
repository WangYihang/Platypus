package inventory

import (
	"context"
	"fmt"

	"github.com/WangYihang/Platypus/internal/storage"
)

// HeldBack returns, by plugin id, the inventory collector builds the
// server holds back from agentID because the agent cannot run them
// (#463), e.g. an agent built before host_fs_listdir_page existed.
func HeldBack(ctx context.Context, db *storage.DB, agentID string) (map[string]*storage.PluginInstallBlock, error) {
	out := map[string]*storage.PluginInstallBlock{}
	if agentID == "" {
		return out, nil
	}
	blocks, err := db.PluginInstallBlocks().ListByAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}
	for i := range blocks {
		if b := &blocks[i]; collectorPlugins[b.PluginID] {
			out[b.PluginID] = b
		}
	}
	return out, nil
}

// heldBackAgents is HeldBack for every agent, keyed "agent/plugin".
func heldBackAgents(ctx context.Context, db *storage.DB) (map[string]bool, error) {
	blocks, err := db.PluginInstallBlocks().All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, b := range blocks {
		if collectorPlugins[b.PluginID] {
			out[b.AgentID+"/"+b.PluginID] = true
		}
	}
	return out, nil
}

// HeldBackError explains a collection that failed because the
// collector plugin is held back from the agent.
func HeldBackError(b *storage.PluginInstallBlock) error {
	return fmt.Errorf("%s@%s is held back from this agent: %s; upgrade the agent", b.PluginID, b.Version, b.Reason)
}
