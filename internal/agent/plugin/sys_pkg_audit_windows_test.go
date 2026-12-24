package plugin_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysPkgAuditWindows_CollectedByServer runs the server's collection against
// the real plugin and the Windows of this machine, whatever it knows.
func TestSysPkgAuditWindows_CollectedByServer(t *testing.T) {
	reg := installSourceInventoryPluginCaps(t, "sys-pkg-audit-windows", inventory.PackageAuditWindowsPluginID, "sys_pkg_audit_windows.wasm", []pluginbundle.CapabilityID{"exec"})
	ctx := context.Background()
	db, host := serverWithHost(t, "agent-windows")
	host.OS = "windows"
	kind := storage.InventoryKindPackageAudit
	started := time.Now()
	audit, warnings, err := inventory.RefreshAudit(ctx, serveRegistry(t, reg, "agent-windows"), db, host, kind, storage.InventoryTriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d items %v in %s, incomplete %q, warnings %q", audit.ItemsTotal, audit.Types, time.Since(started).Round(time.Millisecond), audit.IncompleteReasons, warnings)
	items, _, _, err := db.HostAudits(kind).List(ctx, storage.AuditItemFilter{HostID: host.ID}, storage.PageOpts{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		raw := it.Item.(json.RawMessage)
		t.Logf("%s: %s", it.Type, raw)
		v := &packageaudit.Item{}
		if err := json.Unmarshal(raw, v); err != nil {
			t.Fatal(err)
		}
		if u := v.Updates; u != nil && ((u.Total == nil) != (u.Unknown != "") || (u.Total != nil && u.RefreshedUnix == 0)) {
			t.Errorf("not known and none are mixed up: %s", raw)
		}
		if v.Restart != nil && v.Restart.State == packageaudit.NotKnown {
			t.Errorf("a restart is not known: %s", raw)
		}
	}
	for _, one := range []string{packageaudit.TypeUpdates, packageaudit.TypeAutomatic, packageaudit.TypeRestart} {
		if audit.Types[one] != 1 {
			t.Errorf("%d items of type %s; want 1", audit.Types[one], one)
		}
	}
	findings, err := db.HostAudits(kind).Findings(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Logf("%s %s: %s", f.CheckID, f.Severity, f.Evidence)
	}
}
