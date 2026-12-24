//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/hostfacts/devtools"
	"github.com/WangYihang/Platypus/internal/hostfacts/gitrepos"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// serverCollects runs the server's collection of a kind against a real
// plugin on this machine. It returns the items of user and the findings.
func serverCollects[T any](t *testing.T, reg *plugin.Registry, kind, user string) ([]T, []*storage.AuditFinding) {
	t.Helper()
	ctx := context.Background()
	agent := "agent-" + kind
	db, host := serverWithHost(t, agent)
	audit, warnings, err := inventory.RefreshAudit(ctx, serveRegistry(t, reg, agent), db, host, kind, storage.InventoryTriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d items %v, warnings %q", audit.ItemsTotal, audit.Types, warnings)
	stored, _, _, err := db.HostAudits(kind).List(ctx, storage.AuditItemFilter{HostID: host.ID, User: user}, storage.PageOpts{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	items := make([]T, len(stored))
	for i, it := range stored {
		if err := json.Unmarshal(it.Item.(json.RawMessage), &items[i]); err != nil {
			t.Fatal(err)
		}
	}
	found, err := db.HostAudits(kind).Findings(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	return items, found
}

// newHome makes a home with these files, and directories where a name ends
// with /.
func newHome(t *testing.T, files map[string]string) string {
	t.Helper()
	home, err := os.MkdirTemp("/home", "platypus-server-test-")
	if err != nil {
		t.Skipf("cannot create a home in /home: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	for name, text := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, "/") {
			err = os.MkdirAll(path, 0o755)
		} else {
			err = os.WriteFile(path, []byte(text), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestSysDevtoolsLinux_CollectedByServer(t *testing.T) {
	reg := installSourceInventoryPluginCaps(t, "sys-devtools-linux", inventory.DeveloperToolsPluginID, "sys_devtools_linux.wasm", []pluginbundle.CapabilityID{"exec", "fs.read"})
	home := newHome(t, map[string]string{".pyenv/versions/3.12.1/bin/": "", ".pyenv/version": "3.12.1\n"})
	tools, found := serverCollects[devtools.Tool](t, reg, storage.InventoryKindDeveloperTools, filepath.Base(home))
	want := devtools.Tool{Tool: "python", Version: "3.12.1", Path: home + "/.pyenv/versions/3.12.1", Source: "pyenv", User: filepath.Base(home), Default: true}
	if len(tools) != 1 || tools[0] != want || len(found) != 0 {
		t.Errorf("tools = %+v, findings %v; want %+v", tools, found, want)
	}
}

func TestSysGitReposLinux_CollectedByServer(t *testing.T) {
	reg := installSourceInventoryPlugin(t, "sys-git-repos-linux", inventory.GitRepositoriesPluginID, "sys_git_repos_linux.wasm")
	home := newHome(t, map[string]string{
		"shop/.git/HEAD":         "ref: refs/heads/main\n",
		"shop/.git/refs/heads/":  "",
		"shop/.git/objects/":     "",
		"shop/.git/config":       "[remote \"origin\"]\n\turl = https://ann:hunter2@example.com/shop.git\n[core]\n\tfsmonitor = /bin/true\n",
		"clean/.git/HEAD":        "ref: refs/heads/dev\n",
		"clean/.git/refs/heads/": "",
		"clean/.git/objects/":    "",
	})
	repos, found := serverCollects[gitrepos.Repository](t, reg, storage.InventoryKindGitRepositories, filepath.Base(home))
	if len(repos) != 2 {
		t.Fatalf("repositories = %+v", repos)
	}
	byName := map[string]gitrepos.Repository{}
	for _, r := range repos {
		byName[filepath.Base(r.Path)] = r
	}
	shop := byName["shop"]
	if shop.Branch != "main" || !slices.Equal(shop.Remotes, []gitrepos.Remote{{Name: "origin", URL: "https://example.com/shop.git", Credential: true}}) ||
		!slices.Equal(shop.Traits, []string{"runs_programs"}) || len(shop.Flags) != 1 || shop.Flags[0].Flag != "credential_in_config" {
		t.Errorf("shop = %+v", shop)
	}
	if clean := byName["clean"]; clean.Branch != "dev" || len(clean.Flags) != 0 {
		t.Errorf("clean = %+v", clean)
	}
	i := slices.IndexFunc(found, func(f *storage.AuditFinding) bool { return f.CheckID == "git_repositories.credential_in_config" })
	if i < 0 || !strings.Contains(found[i].Evidence, home+"/shop, remote origin") || strings.Contains(found[i].Evidence, "hunter2") {
		t.Errorf("findings = %+v", found)
	}
}
