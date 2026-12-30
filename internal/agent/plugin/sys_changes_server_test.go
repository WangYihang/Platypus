//go:build linux

package plugin_test

import (
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestInventoryChanges_RealCollectors collects this machine twice with the
// plugins of the repository, which need not be signed and staged, and once
// more with a port, a credential file and a repository that are new.
func TestInventoryChanges_RealCollectors(t *testing.T) {
	// The problems of the hardware are kept under a digest.
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	reg, paths, sk, pk := newInventoryRegistry(t)
	for _, p := range []struct{ crate, id, wasm string }{
		{"sys-net-security-linux", inventory.NetworkSecurityPluginID, "sys_net_security_linux.wasm"},
		{"sys-credential-files-linux", inventory.CredentialFilesPluginID, "sys_credential_files_linux.wasm"},
		{"sys-hardware-linux", inventory.PluginFor(storage.InventoryKindHardware, "linux"), "sys_hardware_linux.wasm"},
		{"sys-devtools-linux", inventory.PluginFor(storage.InventoryKindDeveloperTools, "linux"), "sys_devtools_linux.wasm"},
		{"sys-git-repos-linux", inventory.PluginFor(storage.InventoryKindGitRepositories, "linux"), "sys_git_repos_linux.wasm"},
		{"sys-pkg-audit-linux", inventory.PluginFor(storage.InventoryKindPackageAudit, "linux"), "sys_pkg_audit_linux.wasm"},
	} {
		addSourceInventoryPlugin(t, reg, paths, sk, pk, p.crate, p.id, p.wasm, []pluginbundle.CapabilityID{"fs.read"})
	}
	const agent = "agent-changes"
	db, host := serverWithHost(t, agent)
	svc := serveRegistry(t, reg, agent)
	engine := alerts.NewEngine(db, slog.New(slog.DiscardHandler))
	engine.ItemKey = changes.Key("a key of the server")

	kinds := slices.DeleteFunc(slices.Clone(storage.AuditItemKinds), func(kind string) bool { return !changes.Recorded(kind) })
	// collect returns the titles of what changed since the last time.
	collect := func() []string {
		t.Helper()
		since := time.Now().Unix()
		for _, kind := range kinds {
			if _, _, err := inventory.RefreshAudit(t.Context(), svc, db, host, kind, storage.InventoryTriggerManual); err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
		}
		if err := engine.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		rows, _, err := db.InventoryChanges().List(t.Context(), storage.AllHosts(), storage.InventoryChangeFilter{
			ProjectID: host.ProjectID, HostID: host.ID, Since: since, Limit: 200,
		})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r.Change+" "+r.Title)
			t.Logf("%s %s %+v", r.Change, r.Title, r.Details)
		}
		return out
	}
	if got := collect(); len(got) != 0 {
		t.Errorf("the first collection: %q", got)
	}
	since, err := db.InventoryChanges().Since(t.Context(), host.ID)
	if err != nil || len(since) != len(kinds) {
		t.Errorf("since = %v, %v", since, err)
	}
	time.Sleep(time.Second) // the time of a collection is in seconds
	// Other programs of the machine may do something meanwhile.
	t.Logf("unchanged: %q", collect())

	time.Sleep(time.Second)
	port, err := net.Listen("tcp4", "127.0.0.1:18453")
	if err != nil {
		t.Skipf("the port is taken: %v", err)
	}
	defer func() { _ = port.Close() }()
	home := newHome(t, map[string]string{
		".aws/credentials": "x", "app/.git/HEAD": "ref: refs/heads/main\n", "app/.git/config": "", "app/.git/objects/": "", "app/.git/refs/": "",
	})
	got := collect()
	for _, want := range []string{
		"added Port 18453/tcp on 127.0.0.1", "added Credential file " + filepath.Join(home, ".aws/credentials"), "added Repository " + filepath.Join(home, "app"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}
