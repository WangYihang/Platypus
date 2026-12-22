package api

import (
	"context"
	"io"
	"net"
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

func (s registrySession) Open(_ v2pb.StreamType, metadata []byte, _ string) (io.ReadWriteCloser, error) {
	var req v2pb.PluginMgmtRequest
	if err := proto.Unmarshal(metadata, &req); err != nil {
		return nil, err
	}
	server, agent := net.Pipe()
	go func() { _ = s.reg.HandleMgmt(context.Background(), agent, &req) }()
	return server, nil
}

// The automatic system plugin sync installs a build larger than one link
// frame (#534).
func TestPluginSyncLargeBuild(t *testing.T) {
	const id = "com.platypus.sys-large"
	root := t.TempDir()
	stageBundle(t, root, id, "1.0.0", nil)
	stageWasm(t, root, id, "1.0.0", wasmtest.Pad(wasmtest.Module(), 3<<20))
	reg, err := agentplugin.New(agentplugin.Options{Paths: agentplugin.NewPaths(t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = installOneViaMgmt(ctx, registrySession{reg}, "ag", systemPluginInfo{ID: id, Version: "1.0.0"},
		storage.PluginSpec{PluginID: id}, []byte(bundlePublisher(t).Pubkey), os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	if l := reg.List(); len(l) != 1 || l[0].GetId() != id {
		t.Errorf("installed = %+v", l)
	}
}

// An artefact above the limit is an error that says so, not a cut-off
// file that then fails its checksum.
func TestArtefactFetcherLimit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x.wasm")
	if err := os.WriteFile(file, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := (&httpArtefactFetcher{maxBytes: 5}).Fetch(context.Background(), "file://"+file); err != nil || string(b) != "12345" {
		t.Errorf("at the limit = %q, %v", b, err)
	}
	if _, err := (&httpArtefactFetcher{maxBytes: 4}).Fetch(context.Background(), "file://"+file); err == nil || !strings.Contains(err.Error(), "4 bytes") {
		t.Errorf("above the limit: %v", err)
	}
}
