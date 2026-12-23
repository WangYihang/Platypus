package inventory

import (
	"context"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/server/sysplugins"
	"github.com/WangYihang/Platypus/internal/storage"
)

// requirementsOf reads the staged build of pluginID from the embedded
// system bundle.
func requirementsOf(t *testing.T, pluginID string) plugincompat.Requirements {
	t.Helper()
	bundle := sysplugins.PrebuiltFS()
	var wasm, manifest []byte
	err := fs.WalkDir(bundle, pluginID, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch {
		case path.Ext(p) == ".wasm":
			wasm, err = fs.ReadFile(bundle, p)
		case path.Base(p) == "plugin.yaml":
			manifest, err = fs.ReadFile(bundle, p)
		}
		return err
	})
	if err != nil || wasm == nil {
		t.Fatalf("%s not staged: %v", pluginID, err)
	}
	req, err := plugincompat.NewCache().ForBytes(pluginID, "staged", wasm, manifest)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// The inventory collectors need host_fs_listdir_page: a legacy agent
// (no advertisement) is told to upgrade, the current agent runs them
// (#463).
func TestInventoryCollectorsCompat(t *testing.T) {
	current := plugincompat.Resolve(new(agentplugin.Advertisement()))
	for _, id := range []string{EnvPluginID, HistoryPluginID} {
		req := requirementsOf(t, id)
		legacy := plugincompat.Check(req, plugincompat.Resolve(nil))
		if legacy.OK() || legacy.Unsupported || !strings.HasPrefix(legacy.Reason(), plugincompat.NeedsUpgradePrefix) {
			t.Errorf("%s on a legacy agent: %+v (%s)", id, legacy, legacy.Reason())
		}
		if !strings.Contains(legacy.Reason(), "host_fs_listdir_page") {
			t.Errorf("%s: reason %q does not name host_fs_listdir_page", id, legacy.Reason())
		}
		if v := plugincompat.Check(req, current); !v.OK() {
			t.Errorf("%s on the current agent: %s", id, v.Reason())
		}
	}
}

func TestHeldBackAndScheduler(t *testing.T) {
	db, host := newInventoryTestDB(t)
	ctx := context.Background()
	setAgent(t, db, host, "agent-old")
	if _, err := db.PluginInstallBlocks().Record(ctx, storage.PluginInstallBlock{
		AgentID: "agent-old", PluginID: EnvPluginID, Version: "1.2.0",
		Reason: "needs agent upgrade: missing host_fs_listdir_page", Missing: []string{"host_fs_listdir_page"},
		Source: storage.BlockSourceReconcile,
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	held, err := HeldBack(ctx, db, "agent-old")
	if err != nil || held[EnvPluginID] == nil || held[HistoryPluginID] != nil {
		t.Fatalf("held = %v, %v", held, err)
	}
	if msg := HeldBackError(held[EnvPluginID]).Error(); !strings.Contains(msg, "upgrade the agent") || !strings.Contains(msg, "host_fs_listdir_page") {
		t.Fatalf("message = %q", msg)
	}
	var ran []string
	s := &Scheduler{
		db: db, settings: fixedInterval(time.Hour), logger: discardLogger(), lanes: []lane{{kinds: Kinds, concurrency: 1}}, now: time.Now,
		connected: func() []string { return []string{"agent-old"} },
		collect: func(_ context.Context, _ *storage.Host, kind, _ string) error {
			ran = append(ran, kind)
			return nil
		},
	}
	s.Sweep(ctx)
	if !slices.Equal(ran, []string{storage.InventoryKindHistory, storage.InventoryKindSSHAudit, storage.InventoryKindAuthEvents, storage.InventoryKindAutostart, storage.InventoryKindContainers, storage.InventoryKindCredentialFiles, storage.InventoryKindNetworkSecurity, storage.InventoryKindPackageAudit, storage.InventoryKindHardware, storage.InventoryKindDeveloperTools, storage.InventoryKindGitRepositories, storage.InventoryKindFileIntegrity, storage.InventoryKindServices}) {
		t.Fatalf("scheduler ran %v; want all but env, which is held back", ran)
	}
}

// Collectors are per OS (#462): a block on the darwin build is held
// back for darwin hosts and does not affect Linux hosts.
func TestHeldBackPerOS(t *testing.T) {
	db, _ := newInventoryTestDB(t)
	ctx := context.Background()
	if _, err := db.PluginInstallBlocks().Record(ctx, storage.PluginInstallBlock{
		AgentID: "agent-mac", PluginID: EnvPluginDarwinID, Version: "1.0.0",
		Reason: "needs agent upgrade: missing host_fs_listdir_page", Source: storage.BlockSourceReconcile,
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	held, err := HeldBack(ctx, db, "agent-mac")
	if err != nil {
		t.Fatal(err)
	}
	if held[PluginFor(storage.InventoryKindEnv, "darwin")] == nil || held[PluginFor(storage.InventoryKindEnv, "linux")] != nil ||
		held[PluginFor(storage.InventoryKindHistory, "darwin")] != nil {
		t.Fatalf("held = %v", held)
	}
}
