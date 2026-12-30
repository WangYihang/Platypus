package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// registrySession is a link to an agent that runs its own plugin
// manager.
type registrySession struct{ reg *agentplugin.Registry }

func (s registrySession) OpenContext(_ context.Context, _ v2pb.StreamType, metadata []byte, _ string) (io.ReadWriteCloser, error) {
	var req v2pb.PluginMgmtRequest
	if err := proto.Unmarshal(metadata, &req); err != nil {
		return nil, err
	}
	server, agent := net.Pipe()
	go func() { _ = s.reg.HandleMgmt(context.Background(), agent, &req) }()
	return server, nil
}

// The automatic system plugin sync installs a build larger than one link
// frame.
func TestPluginSyncLargeBuild(t *testing.T) {
	const id = "com.platypus.sys-large"
	root := t.TempDir()
	stageBundle(t, root, id, "1.0.0", nil)
	stageWasm(t, root, id, "1.0.0", wasmtest.Pad(wasmtest.Module(), 3<<20))
	reg, err := agentplugin.New(agentplugin.Options{Paths: agentplugin.NewPaths(t.TempDir()), SystemPublisherKey: []byte(bundlePublisher(t).Pubkey)})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err = installOneViaMgmt(ctx, registrySession{reg}, "ag", systemPluginInfo{ID: id, Version: "1.0.0"},
		storage.PluginSpec{PluginID: id}, nil, []byte(bundlePublisher(t).Pubkey), os.DirFS(root), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if l := reg.List(); len(l) != 1 || l[0].GetId() != id {
		t.Errorf("installed = %+v", l)
	}
}

// The sync replaces a build under a built-in id that another key signed,
// also at the same version.
func TestPluginSyncReplacesOtherKey(t *testing.T) {
	const id = "com.platypus.sys-info"
	root := t.TempDir()
	stagePublisherKey(t, root)
	stageBundle(t, root, id, "2.0.0", nil)
	p, paths := newTestPublisher(t), agentplugin.NewPaths(t.TempDir())
	// An agent that trusted the other key for these ids, and then the one of now.
	reg, err := agentplugin.New(agentplugin.Options{Paths: paths, SystemPublisherKey: []byte(p.Pubkey)})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, id, "2.0.0", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, wasm := []byte(strings.Replace(string(raw), bundlePublisher(t).KeyID, p.KeyID, 1)), wasmtest.Module()
	if err := reg.InstallFromBytes(t.Context(), agentplugin.InstallParams{
		PluginID: id, Version: "2.0.0", PublisherPubkey: []byte(p.Pubkey), Manifest: manifest, Wasm: wasm, Signature: p.sign(t, manifest, wasm),
	}, nil); err != nil {
		t.Fatal(err)
	}
	reg.Close(t.Context())
	if reg, err = agentplugin.New(agentplugin.Options{Paths: paths, SystemPublisherKey: []byte(bundlePublisher(t).Pubkey)}); err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())
	for range 2 {
		if err := reconcileSystemPlugins(t.Context(), registrySession{reg}, "ag", nil, "linux", "amd64", os.DirFS(root), nil); err != nil {
			t.Fatal(err)
		}
		if l := reg.List(); len(l) != 1 || l[0].GetPublisherKeyId() != bundlePublisher(t).KeyID {
			t.Errorf("installed = %+v", l)
		}
	}
}

// An artefact above the limit is an error that says so, not a cut-off
// file that then fails its checksum.
func TestArtefactFetcherLimit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x.wasm")
	if err := os.WriteFile(file, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := (&httpArtefactFetcher{maxBytes: 5, dir: filepath.Dir(file)}).Fetch(context.Background(), "file://"+file); err != nil || string(b) != "12345" {
		t.Errorf("at the limit = %q, %v", b, err)
	}
	if _, err := (&httpArtefactFetcher{maxBytes: 4, dir: filepath.Dir(file)}).Fetch(context.Background(), "file://"+file); err == nil || !strings.Contains(err.Error(), "4 bytes") {
		t.Errorf("above the limit: %v", err)
	}
}

// file:// artefacts are read for an index that is a file, from its
// directory only.
func TestArtefactFetcherFiles(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "index")
	if err := os.MkdirAll(filepath.Join(dir, "p"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index/p/a.wasm", "other"} {
		if err := os.WriteFile(filepath.Join(base, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "other"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	local := NewHTTPArtefactFetcher(http.DefaultClient, "file://"+dir+"/index.json")
	remote := NewHTTPArtefactFetcher(http.DefaultClient, "https://plugins.example.com/index.json")
	inside := "file://" + dir + "/p/a.wasm"
	if b, err := local.Fetch(t.Context(), inside); err != nil || string(b) != "index/p/a.wasm" {
		t.Errorf("in the index's directory: %q, %v", b, err)
	}
	if _, err := remote.Fetch(t.Context(), inside); err == nil {
		t.Error("an index from the web read a file")
	}
	for _, u := range []string{"file://" + base + "/other", "file://" + dir + "/../other", "file://" + dir + "/link", "file://relative"} {
		if b, err := local.Fetch(t.Context(), u); err == nil {
			t.Errorf("%s: read %q", u, b)
		}
	}
}
