package plugin_test

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The server collects the services of this machine from the real plugin: they
// are stored, or it says that nothing manages services here.
func TestSysSystemd_CollectedByServer(t *testing.T) {
	reg := installSourceInventoryPluginCaps(t, "sys-systemd-linux", inventory.ServicesPluginID, "sys_systemd_linux.wasm", []pluginbundle.CapabilityID{"exec"})
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32)) // what is collected is sealed
	const agent = "agent-services"
	db, host := serverWithHost(t, agent)
	snapshot, _, err := inventory.RefreshAudit(t.Context(), serveRegistry(t, reg, agent), db, host, storage.InventoryKindServices, storage.InventoryTriggerManual)
	if err != nil {
		if !strings.Contains(err.Error(), "not_available: ") {
			t.Fatal(err)
		}
		t.Log(err)
		return
	}
	if snapshot.CollectedAtUnix == 0 {
		t.Errorf("nothing stored: %+v", snapshot)
	}
}
