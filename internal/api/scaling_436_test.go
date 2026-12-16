package api

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestCAPool_ParsesConstantAcrossConnects proves the per-agent-connect
// CA parse work is constant: repeated Project() lookups for the same
// project reparse the CA zero extra times once cached (#436).
func TestCAPool_ParsesConstantAcrossConnects(t *testing.T) {
	db, _, proj := seedProjectWithCA(t)
	pool := NewCAPool(db)
	ctx := context.Background()

	for i := 0; i < 50; i++ {
		if _, err := pool.Project(ctx, proj.ID); err != nil {
			t.Fatalf("Project #%d: %v", i, err)
		}
	}
	if got := pool.Parses(); got != 1 {
		t.Fatalf("parses after 50 connects = %d; want 1", got)
	}

	// Invalidate forces exactly one reparse, not one per connect.
	pool.Invalidate(proj.ID)
	if _, err := pool.Project(ctx, proj.ID); err != nil {
		t.Fatalf("Project after invalidate: %v", err)
	}
	if got := pool.Parses(); got != 2 {
		t.Fatalf("parses after invalidate = %d; want 2", got)
	}
}

// TestCAPool_AllCachesCombinedPool proves the all-projects pool (mesh
// link) is built once and reused: parses scale with CA writes, not with
// handshakes. A write (new CA) changes the set signature and triggers
// exactly one rebuild.
func TestCAPool_AllCachesCombinedPool(t *testing.T) {
	db, admin, _ := seedProjectWithCA(t)
	ctx := context.Background()

	// A second project CA so there are two distinct anchors.
	proj2 := &storage.Project{ID: "proj-ca-2", Name: "CA2", Slug: "ca2", CreatedAt: time.Now().UTC(), CreatedBy: admin.ID}
	if err := db.Projects().Create(ctx, proj2); err != nil {
		t.Fatalf("create project 2: %v", err)
	}
	if _, err := pki.New(db).EnsureCA(ctx, proj2.ID, admin.ID); err != nil {
		t.Fatalf("EnsureCA proj2: %v", err)
	}

	pool := NewCAPool(db)
	for i := 0; i < 20; i++ {
		_ = pool.All(ctx)
	}
	if got := pool.Parses(); got != 2 {
		t.Fatalf("parses after 20 All() over 2 CAs = %d; want 2 (one rebuild)", got)
	}

	// A third CA changes the set; the next All rebuilds once (3 more
	// parses for the 3 CAs), then caches again.
	proj3 := &storage.Project{ID: "proj-ca-3", Name: "CA3", Slug: "ca3", CreatedAt: time.Now().UTC(), CreatedBy: admin.ID}
	if err := db.Projects().Create(ctx, proj3); err != nil {
		t.Fatalf("create project 3: %v", err)
	}
	if _, err := pki.New(db).EnsureCA(ctx, proj3.ID, admin.ID); err != nil {
		t.Fatalf("EnsureCA proj3: %v", err)
	}
	for i := 0; i < 10; i++ {
		_ = pool.All(ctx)
	}
	if got := pool.Parses(); got != 5 {
		t.Fatalf("parses after adding a 3rd CA = %d; want 5 (2 + 3)", got)
	}
}

// TestPluginGate_ClearBatchesOnlyExistingBlocks proves connect-time
// block clearing issues at most one DELETE and only for blocks that
// actually exist, instead of a speculative DELETE per installed
// plugin (#436).
func TestPluginGate_ClearBatchesOnlyExistingBlocks(t *testing.T) {
	const agentID = "agent-gate"
	ctx := context.Background()
	db := compatTestDB(t, agentID)
	repo := db.PluginInstallBlocks()
	now := time.Now()
	for _, id := range []string{"plug.a", "plug.b"} {
		if _, err := repo.Record(ctx, storage.PluginInstallBlock{
			AgentID: agentID, PluginID: id, Version: "1", Reason: "r", Source: storage.BlockSourceReconcile,
		}, now); err != nil {
			t.Fatalf("record %s: %v", id, err)
		}
	}

	g := newPluginGate(ctx, db, agentID)
	// Clearing a plugin with no block must queue nothing.
	g.clear(ctx, agentID, "plug.c")
	if len(g.toClear) != 0 {
		t.Fatalf("queued a clear for a non-existent block: %v", g.toClear)
	}
	// Existing blocks queue once each, deduped on repeat.
	g.clear(ctx, agentID, "plug.a")
	g.clear(ctx, agentID, "plug.b")
	g.clear(ctx, agentID, "plug.a")
	if len(g.toClear) != 2 {
		t.Fatalf("toClear = %v; want [plug.a plug.b]", g.toClear)
	}

	g.flush(ctx, agentID)
	left, err := repo.ListByAgent(ctx, agentID)
	if err != nil {
		t.Fatalf("list after flush: %v", err)
	}
	if len(left) != 0 {
		t.Fatalf("blocks left after flush = %+v; want none", left)
	}
	// A second flush is a no-op (nothing queued).
	g.flush(ctx, agentID)
}

// countingFS wraps an fs.FS and counts Open calls whose name ends in
// the configured suffix, so a test can assert plugin.yaml is parsed at
// catalog-build time but not on every reconcile.
type countingFS struct {
	fs.FS
	suffix string
	opens  int
}

func (c *countingFS) Open(name string) (fs.File, error) {
	if strings.HasSuffix(name, c.suffix) {
		c.opens++
	}
	return c.FS.Open(name)
}

// TestReconcileWithCatalog_NoManifestReadsPerConnect proves a connect
// that reuses the enumerate-once catalog does not re-read / reparse
// system-plugin manifests (#436): manifest reads happen only when the
// catalog is built.
func TestReconcileWithCatalog_NoManifestReadsPerConnect(t *testing.T) {
	const agentID = "agent-cat"
	ctx := context.Background()
	db := compatTestDB(t, agentID)

	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", nil)
	stageBundle(t, root, "com.example.one", "1.0.0", nil)
	stageBundle(t, root, "com.example.two", "1.0.0", nil)

	cfs := &countingFS{FS: os.DirFS(root), suffix: "plugin.yaml"}

	cat, err := loadSystemPluginCatalog(cfs)
	if err != nil {
		t.Fatalf("loadSystemPluginCatalog: %v", err)
	}
	atLoad := cfs.opens
	if atLoad == 0 {
		t.Fatal("catalog load read no manifests")
	}

	// Agent already has every desired plugin at the staged version, so
	// reconcile lists and clears but installs nothing.
	installed := map[string]string{
		"com.platypus.sys-info": "2.0.0",
		"com.example.one":       "1.0.0",
		"com.example.two":       "1.0.0",
	}
	specs := specsOf("com.example.one", "com.example.two")
	for i := 0; i < 5; i++ {
		sess := &fakeSession{installedVersions: installed}
		g := newPluginGate(ctx, db, agentID)
		g.catalog = cat
		if err := reconcileSystemPlugins(ctx, sess, agentID, specs, "linux", "amd64", cfs, g); err != nil {
			t.Fatalf("reconcile #%d: %v", i, err)
		}
	}
	if cfs.opens != atLoad {
		t.Fatalf("manifest reads grew across reconciles: load=%d after=%d", atLoad, cfs.opens)
	}
}
