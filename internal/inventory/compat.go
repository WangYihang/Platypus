package inventory

import (
	"context"
	"fmt"

	"github.com/WangYihang/Platypus/internal/storage"
)

// PluginFor is the system plugin that collects kind on a host running
// os (#462).
func PluginFor(kind, os string) string {
	if kind == storage.InventoryKindEnv {
		return EnvPluginFor(os)
	}
	return HistoryPluginFor(os)
}

// collectorPlugins are every inventory collector, all OSes.
var collectorPlugins = map[string]bool{
	EnvPluginID: true, EnvPluginDarwinID: true, EnvPluginWindowsID: true,
	HistoryPluginID: true, HistoryPluginDarwinID: true, HistoryPluginWindowsID: true,
}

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

// HeldBackError explains a collection that failed because the
// collector plugin is held back from the agent.
func HeldBackError(b *storage.PluginInstallBlock) error {
	return fmt.Errorf("%s@%s is held back from this agent: %s; upgrade the agent", b.PluginID, b.Version, b.Reason)
}
