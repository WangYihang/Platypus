package operations

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Plugin builds larger than one link frame (#534).

const bigWasm = 5 << 20

// signedBuild is a build an agent accepts, its wasm grown by pad bytes,
// and the publisher that signed it.
func signedBuild(t *testing.T, pad int) (testPublisher, *PluginBuild) {
	t.Helper()
	p := newTestPublisher()
	return p, p.sign("com.example.trust", "1.0.0", p.manifest("com.example.trust", "1.0.0"), wasmtest.Pad(wasmtest.Module(), pad))
}

func newRegistry(t *testing.T) *plugin.Registry {
	t.Helper()
	reg, err := plugin.New(plugin.Options{Paths: plugin.NewPaths(t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	return reg
}

// realPluginAgents registers agents that run the agent's own plugin
// manager.
func realPluginAgents(t *testing.T, agentIDs ...string) (*core.AgentLinkService, map[string]*plugin.Registry) {
	t.Helper()
	regs := map[string]*plugin.Registry{}
	for _, id := range agentIDs {
		regs[id] = newRegistry(t)
	}
	links := fakePluginAgents(t, func(id string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		_ = regs[id].HandleMgmt(context.Background(), stream, req)
	}, agentIDs...)
	return links, regs
}

func hasPlugin(reg *plugin.Registry, b *PluginBuild) bool {
	for _, p := range reg.List() {
		if p.GetId() == b.PluginID && p.GetVersion() == b.Version {
			return true
		}
	}
	return false
}

func TestPushPluginInstallFrames(t *testing.T) {
	manifest, sig := bytes.Repeat([]byte("m"), pluginChunkBytes+1), []byte("sig")
	for _, size := range []int{0, 1, pluginChunkBytes - 1, pluginChunkBytes, pluginChunkBytes + 1, 2 * pluginChunkBytes, bigWasm} {
		wasm := wasmtest.Pad(nil, size)[:size]
		var wire bytes.Buffer
		if err := PushPluginInstall(&wire, manifest, wasm, sig); err != nil {
			t.Fatal(err)
		}
		var got [3][]byte
		var frames [3]int
		part := 0
		for wire.Len() > 0 {
			if n := binary.BigEndian.Uint32(wire.Bytes()); n > link.FrameMaxBytes/2 {
				t.Errorf("wasm of %d: a frame of %d bytes", size, n)
			}
			var c v2pb.PluginInstallChunk
			if err := link.ReadFrame(&wire, &c); err != nil {
				t.Fatal(err)
			}
			if part > 2 || c.GetKind() != []v2pb.PluginInstallChunk_Kind{
				v2pb.PluginInstallChunk_KIND_MANIFEST, v2pb.PluginInstallChunk_KIND_WASM, v2pb.PluginInstallChunk_KIND_SIGNATURE,
			}[part] {
				t.Fatalf("wasm of %d: %s as part %d", size, c.GetKind(), part)
			}
			got[part] = append(got[part], c.GetData()...)
			frames[part]++
			if c.GetLast() {
				part++
			}
		}
		if part != 3 || !bytes.Equal(got[0], manifest) || !bytes.Equal(got[1], wasm) || !bytes.Equal(got[2], sig) {
			t.Errorf("wasm of %d did not arrive as sent", size)
		}
		if want := max(1, (size+pluginChunkBytes-1)/pluginChunkBytes); frames != [3]int{2, want, 1} {
			t.Errorf("wasm of %d: %v frames, want 2, %d, 1", size, frames, want)
		}
	}
}

// A build of several MiB installs through the agent's own code, by a
// single install and by a bulk task.
func TestInstallLargePlugin(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	hosts := threeHosts(t, f)
	ids := agentsOf(hosts)
	links, regs := realPluginAgents(t, ids...)
	f.svc = New(Deps{DB: f.db, Links: links})
	p, b := signedBuild(t, bigWasm)
	p.trust(t, f.db)

	out, err := installBuild(f, b, "inline")
	if err != nil || out.Status != BulkInstallInstalled || !hasPlugin(regs[f.hostA.AgentID], b) {
		t.Fatalf("install = %+v, %v", out, err)
	}
	res, err := f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], &BulkInstallPluginRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: ids[1:]}, Source: "inline", Resolve: resolveTo(b),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Replies {
		if r.Status != BulkInstallInstalled || !hasPlugin(regs[r.AgentID], b) {
			t.Errorf("reply = %+v", r)
		}
	}
}

// An agent gone in the middle of the transfer certainly did not install;
// one gone after the last frame may have.
func TestInstallCutShort(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	hosts := threeHosts(t, f)
	mid, full, refuses := hosts[0].AgentID, hosts[1].AgentID, hosts[2].AgentID
	links := fakePluginAgents(t, func(id string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if emptyList(req, stream) {
			return
		}
		_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_RECEIVE})
		if id == refuses {
			_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{
				Phase: v2pb.PluginInstallProgress_PHASE_FAILED, ErrorCode: "invalid_request", ErrorMessage: "not today",
			})
			return
		}
		for n := 0; ; n++ {
			var c v2pb.PluginInstallChunk
			if err := link.ReadFrame(stream, &c); err != nil {
				t.Errorf("%s: read chunk: %v", id, err)
				return
			}
			if (id == mid && n == 5) || c.GetKind() == v2pb.PluginInstallChunk_KIND_SIGNATURE {
				return
			}
		}
	}, agentsOf(hosts)...)
	f.svc = New(Deps{DB: f.db, Links: links})
	p, b := signedBuild(t, bigWasm)
	p.trust(t, f.db)

	if _, err := installBuild(f, b, "inline"); KindOf(err) != apierror.CodeUpstream || !strings.Contains(err.Error(), "was not installed") {
		t.Errorf("single install cut short: %v, want an upstream error", err)
	}
	res, err := f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], &BulkInstallPluginRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: agentsOf(hosts)}, Source: "inline", Resolve: resolveTo(b),
		BulkTaskOptions: BulkTaskOptions{Async: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := ended(t, f.db, res.Task.ID)
	if h := got[mid]; h.State != storage.BulkFailed || h.Code != bulkCodeNotSent || !strings.Contains(h.Error, "was not installed") {
		t.Errorf("cut short = %+v", h)
	}
	if h := got[full]; h.State != storage.BulkUnknown || h.Code != bulkCodeNoReply {
		t.Errorf("gone after the last frame = %+v", h)
	}
	if h := got[refuses]; h.State != storage.BulkFailed || h.Code != bulkCodeAgentError || h.Error != "not today" {
		t.Errorf("refused while sending = %+v", h)
	}
}

// The agent may write any amount while the server is still sending, and
// may stop reading: the push is then stuck on flow control (yamux's
// window is 256 KiB each way), but the drain goes on.
func TestInstallDoesNotDeadlock(t *testing.T) {
	_, b := signedBuild(t, bigWasm)
	noise := &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_RECEIVE, ErrorMessage: strings.Repeat("x", 64<<10)}
	for name, tc := range map[string]struct {
		reads bool
		last  v2pb.PluginInstallProgress_Phase
	}{
		"reads after writing 4 MiB": {true, v2pb.PluginInstallProgress_PHASE_INSTALLED},
		"never reads":               {false, v2pb.PluginInstallProgress_PHASE_FAILED},
	} {
		t.Run(name, func(t *testing.T) {
			sess := fakeStreamSession(t, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) {
				for range 64 {
					if err := link.WriteFrame(stream, noise); err != nil {
						t.Errorf("agent write: %v", err)
						return
					}
				}
				if tc.reads {
					if err := readBuild(stream); err != nil {
						t.Errorf("agent read: %v", err)
					}
				}
				_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: tc.last})
			})
			stream, err := sess.Open(v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, nil, "t")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			progress, err := InstallOverStream(ctx, stream, b.Manifest, b.Wasm, b.Signature)
			if err != nil || len(progress) != 65 || progress[64].GetPhase() != tc.last {
				t.Fatalf("%d frames, %v", len(progress), err)
			}
		})
	}
}

// failingStream fails every write after the first ok ones.
type failingStream struct {
	net.Conn
	ok int
}

var errLinkCut = errors.New("link cut")

func (s *failingStream) Write(p []byte) (int, error) {
	if s.ok--; s.ok < 0 {
		return 0, errLinkCut
	}
	return s.Conn.Write(p)
}

// A failed write is reported as such unless the agent said why; only
// when the last frame failed is the outcome unknown.
func TestInstallWriteFails(t *testing.T) {
	// A frame is two writes; this build is three frames.
	for name, tc := range map[string]struct {
		ok     int
		reason bool
		cut    bool
	}{
		"in the middle":                         {ok: 3, cut: true},
		"in the middle, the agent says why":     {ok: 3, reason: true},
		"in the last frame":                     {ok: 5},
		"in the last frame, the agent says why": {ok: 5, reason: true},
	} {
		t.Run(name, func(t *testing.T) {
			server, agent := net.Pipe()
			defer agent.Close()
			go func() {
				for range tc.ok / 2 {
					_ = link.ReadFrame(agent, &v2pb.PluginInstallChunk{})
				}
				_, _ = io.ReadFull(agent, make([]byte, 4)) // the header of the frame cut off
				if tc.reason {
					_ = link.WriteFrame(agent, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_FAILED, ErrorMessage: "disk full"})
				}
				_ = agent.Close()
			}()
			progress, err := InstallOverStream(context.Background(), &failingStream{Conn: server, ok: tc.ok}, []byte("m"), []byte("w"), []byte("s"))
			if tc.reason {
				if err != nil || installStatus(progress) != BulkInstallFailed || progress[0].GetErrorMessage() != "disk full" {
					t.Errorf("= %v, %v, want the agent's reason", progress, err)
				}
				return
			}
			if !errors.Is(err, errLinkCut) && !errors.Is(err, io.EOF) {
				t.Errorf("err = %v", err)
			}
			if errors.Is(err, errBuildCutShort) != tc.cut {
				t.Errorf("err = %v, certainly not installed: want %v", err, tc.cut)
			}
		})
	}
}

// A build above what the agent takes is refused before anything is sent,
// naming the limit; one at the limit is not.
func TestInstallTooLarge(t *testing.T) {
	ok := make([]byte, pluginbundle.MaxWasmBytes)
	if err := CheckBuildSize(ok[:pluginbundle.MaxManifestBytes], ok, ok[:pluginbundle.MaxSignatureBytes]); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	f, _, pushed := publisherFixture(t)
	bulkTestPublisher.trust(t, f.db)
	b := bulkTestPublisher.build()
	b.Wasm = make([]byte, pluginbundle.MaxWasmBytes+1)
	refused := func(name string, err error) {
		t.Helper()
		if KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "wasm") || !strings.Contains(err.Error(), "64 MiB") {
			t.Errorf("%s: %v, want invalid argument naming the limit", name, err)
		}
	}
	_, err := installBuild(f, b, "inline")
	refused("install", err)
	_, err = f.upgrade(&UpgradePluginRequest{}, b)
	refused("upgrade", err)
	_, err = f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], &BulkInstallPluginRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: []string{f.hostA.AgentID}}, Source: "inline", Resolve: resolveTo(b),
	})
	refused("bulk", err)
	if pushed.Load() != 0 {
		t.Errorf("%d installs reached the agent", pushed.Load())
	}
}

// An agent that says nothing after the build does not hold the install
// past its context.
func TestInstallEndsWithItsContext(t *testing.T) {
	sess := fakeStreamSession(t, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) { _, _ = io.Copy(io.Discard, stream) })
	stream, err := sess.Open(v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, nil, "t")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := InstallOverStream(ctx, stream, []byte("m"), []byte("w"), []byte("s"))
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting 5 s later")
	}
}
