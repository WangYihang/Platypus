package inventory

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestStatusHasTheCollectorsVersion(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-1"
	for _, version := range []string{"", "1.2.0", "1.3.0"} {
		if version != "" {
			p := storage.ReportedPlugin{PluginID: EnvPluginFor(host.OS), Version: version, Enabled: true}
			if err := db.HostPlugins().RecordReported(t.Context(), host.ID, p, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		recordAttempt(db, host, storage.InventoryKindEnv, storage.InventoryTriggerManual, nil, nil)
		if got, at, err := db.InventoryStatuses().Collector(t.Context(), host.ID, storage.InventoryKindEnv); err != nil || got != version || at == 0 {
			t.Errorf("collector = %q at %d, %v; want %q", got, at, err, version)
		}
	}
}
