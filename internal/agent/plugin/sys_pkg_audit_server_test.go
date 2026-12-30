//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysPkgAuditLinux_CollectedByServer runs the server's collection against
// the two real plugins on this machine, whatever its package manager says.
func TestSysPkgAuditLinux_CollectedByServer(t *testing.T) {
	reg, paths, sk, pk := newInventoryRegistry(t)
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-pkg-audit-linux", inventory.PackageAuditPluginID, "sys_pkg_audit_linux.wasm", []pluginbundle.CapabilityID{"fs.read"})
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-pkg-linux", "com.platypus.sys-pkg-linux", "sys_pkg_linux.wasm", []pluginbundle.CapabilityID{"exec"})
	ctx := context.Background()
	db, host := serverWithHost(t, "agent-packages")
	kind := storage.InventoryKindPackageAudit
	started := time.Now()
	svc := serveRegistry(t, reg, "agent-packages")
	audit, warnings, err := inventory.RefreshAudit(ctx, svc, db, host, kind, storage.InventoryTriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(started)
	items, _, _, err := db.HostAudits(kind).List(ctx, storage.AuditItemFilter{HostID: host.ID}, storage.PageOpts{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		v := &packageaudit.Item{}
		if err := json.Unmarshal(it.Item.(json.RawMessage), v); err != nil {
			t.Fatal(err)
		}
		switch {
		case v.Updates != nil:
			u := v.Updates
			if (u.Total == nil) != (u.Unknown != "") || (u.SecurityTotal == nil) != (u.Security == packageaudit.NotKnown) {
				t.Errorf("not known and none are mixed up: %s", it.Item)
			}
			t.Logf("updates: %s", it.Item)
		case v.Key != nil && v.Key.Error != "":
			t.Errorf("key %s: %s", v.Key.Path, v.Key.Error)
		case v.Automatic != nil, v.Restart != nil, v.Key != nil, v.Repository != nil:
			t.Logf("%s: %s", it.Type, it.Item)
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
	t.Logf("%d items %v in %s, incomplete %q, warnings %q", audit.ItemsTotal, audit.Types, took.Round(time.Millisecond), audit.IncompleteReasons, warnings)

	check, err := inventory.CheckPackageFiles(ctx, svc, db, host)
	if err != nil {
		if check == nil && audit.Types[packageaudit.TypeRepository] == 0 {
			t.Skip(err) // no package manager
		}
		if strings.Contains(err.Error(), "took too long") {
			t.Skip(err) // a slow machine with many packages
		}
		t.Fatal(err)
	}
	again, _, err := inventory.RefreshAudit(ctx, svc, db, host, kind, storage.InventoryTriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	if again.Types[packageaudit.TypeFileCheck] != 1 || again.Types[packageaudit.TypeChanged] != min(check.ChangedTotal, 200) {
		t.Errorf("a collection did not carry the check over: %+v, %v", check, again.Types)
	}
	t.Logf("files: %+v", check)
}
