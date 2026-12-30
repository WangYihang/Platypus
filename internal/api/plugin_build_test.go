package api

import (
	"bytes"
	"context"
	"io"
	"os"
	"sync/atomic"
	"testing"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// countingSession counts the bytes that go to the agent.
type countingSession struct {
	registrySession
	sent *atomic.Int64
}

type countingStream struct {
	io.ReadWriteCloser
	sent *atomic.Int64
}

func (s countingStream) Write(b []byte) (int, error) {
	s.sent.Add(int64(len(b)))
	return s.ReadWriteCloser.Write(b)
}

func (s countingSession) OpenContext(ctx context.Context, t v2pb.StreamType, meta []byte, id string) (io.ReadWriteCloser, error) {
	stream, err := s.registrySession.OpenContext(ctx, t, meta, id)
	return countingStream{stream, s.sent}, err
}

// A build goes compressed to an agent that says it can unpack it, and as it is
// to any other. Both install the same.
func TestPluginSyncCompressesForAgentsThatUnpack(t *testing.T) {
	const id, size = "com.platypus.sys-large", 3 << 20
	root := t.TempDir()
	stagePublisherKey(t, root)
	stageBundle(t, root, id, "1.0.0", nil)
	stageWasm(t, root, id, "1.0.0", wasmtest.Pad(wasmtest.Module(), size))
	cat, err := loadSystemPluginCatalog(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, takesGzip := range []bool{true, false} {
		reg, err := agentplugin.New(agentplugin.Options{Paths: agentplugin.NewPaths(t.TempDir()), SystemPublisherKey: []byte(bundlePublisher(t).Pubkey)})
		if err != nil {
			t.Fatal(err)
		}
		defer reg.Close(context.Background())
		sess := countingSession{registrySession{reg}, new(atomic.Int64)}
		list, err := listInstalledViaMgmt(t.Context(), sess, "ag")
		if err != nil || !list.GetTakesGzip() {
			t.Fatalf("the agent says %v, %v; it can unpack", list, err)
		}
		if _, err := installOneViaMgmt(t.Context(), sess, "ag", cat.latestByID[id], storage.PluginSpec{PluginID: id}, nil, cat.pubkey, os.DirFS(root), takesGzip, nil); err != nil {
			t.Fatalf("takes gzip %v: %v", takesGzip, err)
		}
		if l := reg.List(); len(l) != 1 || l[0].GetId() != id {
			t.Errorf("takes gzip %v: installed = %+v", takesGzip, l)
		}
		if sent := sess.sent.Load(); (sent < size) != takesGzip {
			t.Errorf("takes gzip %v: %d bytes sent of a build of %d", takesGzip, sent, size)
		}
	}
	if b := newSystemBuild(nil, []byte("x"), nil); b.packed() != nil {
		t.Error("a build that gets no smaller is sent compressed")
	}
	if b := cat.latestByID[id].build; !bytes.Equal(b.packed(), b.packed()) {
		t.Error("two hosts get different bytes")
	}
}
