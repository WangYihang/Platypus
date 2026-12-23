package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const testPart = 1000

// uploadHost is an agent's registry with sys-files-write granted, and a
// folder to upload into.
type uploadHost struct {
	t   *testing.T
	reg *Registry
	dir string
}

func newUploadHost(t *testing.T) *uploadHost {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &uploadHost{t: t, dir: dir}
	h.restart(NewPaths(t.TempDir()), dir)
	return h
}

// restart is the agent stopping and starting: only the disk stays.
func (h *uploadHost) restart(paths Paths, allowed string) {
	h.t.Helper()
	reg, err := New(Options{Paths: paths})
	if err != nil {
		h.t.Fatal(err)
	}
	m := &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{FSWrite: &pluginbundle.CapFSWriteSpec{Paths: []string{allowed}}}}
	reg.plugins[uploadPluginID] = &loaded{
		id: uploadPluginID, manifest: m, entry: CatalogEntry{ID: uploadPluginID, Enabled: true},
		pctx: &pluginCtx{id: uploadPluginID, manifest: m, granted: map[pluginbundle.CapabilityID]bool{pluginbundle.CapFSWrite: true}},
	}
	h.reg = reg
}

func (h *uploadHost) path(name string) string { return filepath.Join(h.dir, name) }

// start runs a step and returns the server's end of its stream.
func (h *uploadHost) start(req *v2pb.FileUploadRequest) net.Conn {
	h.t.Helper()
	meta, err := proto.Marshal(req)
	if err != nil {
		h.t.Fatal(err)
	}
	server, agent := net.Pipe()
	h.t.Cleanup(func() { _ = server.Close() })
	go func() {
		_, _ = h.reg.DispatchStream(context.Background(), v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD, agent, meta)
	}()
	return server
}

// last returns the final answer on conn, past the progress of a finish.
func (h *uploadHost) last(conn net.Conn) *v2pb.FileUploadReply {
	h.t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var last *v2pb.FileUploadReply
	for {
		r := &v2pb.FileUploadReply{}
		if err := link.ReadFrame(conn, r); err != nil {
			if last == nil {
				h.t.Fatalf("no answer: %v", err)
			}
			return last
		}
		last = r
	}
}

func openReq(_, path string, size int) *v2pb.FileUploadOpen {
	return &v2pb.FileUploadOpen{Path: path, Size: int64(size), PartSize: testPart}
}

func (h *uploadHost) open(id string, o *v2pb.FileUploadOpen) *v2pb.FileUploadReply {
	h.t.Helper()
	return h.last(h.start(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Open{Open: o}}))
}

func (h *uploadHost) startPart(id string, off int) net.Conn {
	h.t.Helper()
	return h.start(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Part{Part: &v2pb.FileUploadPart{Offset: int64(off)}}})
}

// part sends one part; the answer is read meanwhile, as an agent that
// refuses the part does not wait for its bytes.
func (h *uploadHost) part(id string, off int, data []byte) *v2pb.FileUploadReply {
	h.t.Helper()
	conn := h.startPart(id, off)
	go func() {
		for chunk := range bytesChunks(data, 300) {
			if link.WriteFrame(conn, &v2pb.FileChunk{Data: chunk}) != nil {
				return
			}
		}
		_ = link.WriteFrame(conn, &v2pb.FileChunk{Eof: true})
	}()
	return h.last(conn)
}

func bytesChunks(b []byte, n int) func(func([]byte) bool) {
	return func(yield func([]byte) bool) {
		for len(b) > 0 {
			k := min(n, len(b))
			if !yield(b[:k]) {
				return
			}
			b = b[k:]
		}
	}
}

func (h *uploadHost) sendAll(id string, data []byte, from int) {
	h.t.Helper()
	for off := from; off < len(data); off += testPart {
		end := min(off+testPart, len(data))
		h.ok(h.part(id, off, data[off:end]))
	}
}

func (h *uploadHost) finish(id string, data []byte, replace bool) *v2pb.FileUploadReply {
	h.t.Helper()
	return h.last(h.start(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Finish{
		Finish: &v2pb.FileUploadFinish{Chain: testChain(data), Replace: replace}}}))
}

func (h *uploadHost) abort(id string) *v2pb.FileUploadReply {
	h.t.Helper()
	return h.last(h.start(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Abort{Abort: &v2pb.FileUploadAbort{}}}))
}

// testChain is the chain as the proto file describes it.
func testChain(data []byte) []byte {
	chain := make([]byte, 32)
	for part := range bytesChunks(data, testPart) {
		p := sha256.Sum256(part)
		c := sha256.Sum256(append(append([]byte{}, chain...), p[:]...))
		chain = c[:]
	}
	return chain
}

func (h *uploadHost) ok(r *v2pb.FileUploadReply) *v2pb.FileUploadReply {
	h.t.Helper()
	if r.GetError() != "" {
		h.t.Fatalf("step failed: %s: %s", r.GetError(), r.GetMessage())
	}
	return r
}

func (h *uploadHost) refused(r *v2pb.FileUploadReply, code string) *v2pb.FileUploadReply {
	h.t.Helper()
	if r.GetError() != code {
		h.t.Fatalf("answer %q (%s), want %q", r.GetError(), r.GetMessage(), code)
	}
	return r
}

func (h *uploadHost) want(name string, data []byte) {
	h.t.Helper()
	got, err := os.ReadFile(h.path(name))
	if err != nil {
		h.t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		h.t.Fatalf("%s has %d bytes that differ from the %d expected", name, len(got), len(data))
	}
}

func (h *uploadHost) partFiles() []string {
	h.t.Helper()
	m, err := filepath.Glob(filepath.Join(h.dir, ".platypus-upload-*"))
	if err != nil {
		h.t.Fatal(err)
	}
	return m
}

func (h *uploadHost) write(name string, data string, mode fs.FileMode) {
	h.t.Helper()
	if err := os.WriteFile(h.path(name), []byte(data), mode); err != nil {
		h.t.Fatal(err)
	}
	if err := os.Chmod(h.path(name), mode); err != nil {
		h.t.Fatal(err)
	}
}

func randomData(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(int64(n))).Read(b) //nolint:gosec // test data
	return b
}

func TestUpload_NameAppearsOnlyAtTheEnd(t *testing.T) {
	for _, size := range []int{0, 1, testPart, testPart + 1, 3*testPart - 1} {
		h := newUploadHost(t)
		data := randomData(size)
		h.ok(h.open("u1", openReq("u1", h.path("f"), size)))
		h.sendAll("u1", data, 0)
		if _, err := os.Lstat(h.path("f")); err == nil {
			t.Fatal("the target has its name before the finish")
		}
		if r := h.ok(h.finish("u1", data, false)); !r.GetDone() {
			t.Fatal("finish did not say done")
		}
		h.want("f", data)
		if left := h.partFiles(); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
		if info, _ := os.Stat(h.path("f")); runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
			t.Fatalf("mode %v, want 0644", info.Mode())
		}
		// The answer was lost: the same finish again, before and after
		// the agent restarts.
		h.ok(h.finish("u1", data, false))
		h.restart(h.reg.paths, h.dir)
		h.ok(h.finish("u1", data, false))
		h.refused(h.abort("u1"), "finished")
		h.want("f", data)
	}
}

func TestUpload_GoesOnAfterRestartAndBrokenPart(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(3*testPart + 5)
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))
	h.ok(h.part("u1", 0, data[:testPart]))

	// The connection ends in the middle of the second part.
	conn := h.startPart("u1", testPart)
	if err := link.WriteFrame(conn, &v2pb.FileChunk{Data: data[testPart : testPart+400]}); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	h.restart(h.reg.paths, h.dir)

	// A repeated open tells how much is there.
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))
	// The first part again: its answer may have been lost.
	h.sendAll("u1", data, 0)
	h.ok(h.finish("u1", data, false))
	h.want("f", data)
}

func TestUpload_StoppedBetweenRenameAndJournal(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(testPart)
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))
	h.sendAll("u1", data, 0)
	h.ok(h.finish("u1", data, false))
	u, err := h.reg.loadUpload("u1")
	if err != nil {
		t.Fatal(err)
	}
	u.Done = false
	if err := h.reg.saveUpload(u); err != nil {
		t.Fatal(err)
	}
	h.restart(h.reg.paths, h.dir)
	h.ok(h.finish("u1", data, false))

	// The same with another file under the name: not ours.
	if err := h.reg.saveUpload(u); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(h.path("f")); err != nil {
		t.Fatal(err)
	}
	h.write("f", "someone else's", 0o644)
	h.refused(h.finish("u1", data, false), "parts_lost")
}

// A finish ends when the server closes its stream, and can be repeated.
func TestUpload_FinishEndsWithItsStream(t *testing.T) {
	h := newUploadHost(t)
	const size = 32 << 20
	h.ok(h.open("u1", openReq("u1", h.path("f"), size)))
	if err := os.Truncate(h.partFiles()[0], size); err != nil {
		t.Fatal(err)
	}
	meta, err := proto.Marshal(&v2pb.FileUploadRequest{UploadId: "u1", Step: &v2pb.FileUploadRequest_Finish{Finish: &v2pb.FileUploadFinish{}}})
	if err != nil {
		t.Fatal(err)
	}
	server, agent := net.Pipe()
	_ = server.Close()
	if _, err := h.reg.uploadStep(context.Background(), agent, meta); !errors.Is(err, errServerGone) {
		t.Errorf("got %v, want %v", err, errServerGone)
	}
	if _, err := os.Stat(h.path("f")); err == nil {
		t.Error("the file has its name")
	}
	// It was not checked to the end, or it would be gone.
	if _, err := h.reg.loadUpload("u1"); err != nil {
		t.Error(err)
	}
}

func TestUpload_NewerStreamTakesOver(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(testPart)
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))

	// Over yamux, as on a real link: closing a stream there does not
	// end a read that waits for the other side.
	sc, ac := net.Pipe()
	server, err := yamux.Client(sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := yamux.Server(ac, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(); _ = agent.Close() })
	hung, err := server.Open()
	if err != nil {
		t.Fatal(err)
	}
	stream, err := agent.Accept()
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := proto.Marshal(&v2pb.FileUploadRequest{UploadId: "u1", Step: &v2pb.FileUploadRequest_Part{Part: &v2pb.FileUploadPart{}}})
	ended := make(chan error, 1)
	go func() {
		_, err := h.reg.DispatchStream(context.Background(), v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD, stream, meta)
		ended <- err
	}()
	if err := link.WriteFrame(hung, &v2pb.FileChunk{Data: bytes.Repeat([]byte{'x'}, 700)}); err != nil {
		t.Fatal(err)
	}
	h.waitForSize(700)

	h.ok(h.part("u1", 0, data))
	h.refused(h.last(hung), "superseded")
	select {
	case err := <-ended:
		if err == nil || !strings.Contains(err.Error(), "superseded") {
			t.Fatalf("older stream ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the older stream still runs")
	}
	h.ok(h.finish("u1", data, false))
	h.want("f", data)
}

func (h *uploadHost) waitForSize(n int64) {
	h.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if info, err := os.Stat(h.partFiles()[0]); err == nil && info.Size() == n {
			return
		}
	}
	h.t.Fatalf("the part file did not reach %d bytes", n)
}

func TestUpload_RefusesBadParts(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(2*testPart + 10)
	h.refused(h.part("u1", 0, data[:testPart]), "unknown_upload")
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))
	h.refused(h.part("u1", testPart, data[testPart:2*testPart]), "parts_lost") // a hole
	h.refused(h.part("u1", 10, data[:testPart]), "invalid")
	h.refused(h.part("u1", -testPart, data[:testPart]), "invalid")
	h.refused(h.part("u1", 3*testPart, data[:testPart]), "invalid")
	h.refused(h.part("u1", 0, data[:testPart+1]), "invalid")
	h.refused(h.part("u1", 0, data[:testPart-1]), "incomplete")
	h.ok(h.part("u1", 0, data[:testPart]))
	h.refused(h.finish("u1", data, false), "parts_lost") // too short
	h.sendAll("u1", data, testPart)
	h.ok(h.finish("u1", data, false))
	h.refused(h.part("u1", 0, data[:testPart]), "finished")
	for _, id := range []string{"", "../x", "a/b", strings.Repeat("a", 65)} {
		h.refused(h.open(id, openReq(id, h.path("g"), 1)), "invalid")
	}
	h.refused(h.open("u2", &v2pb.FileUploadOpen{Path: h.path("g"), Size: -1, PartSize: 1}), "invalid")
	h.refused(h.open("u2", &v2pb.FileUploadOpen{Path: h.path("g"), Size: 1}), "invalid")
}

func TestUpload_WrongChecksumIsDeleted(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(2 * testPart)
	h.write("f", "old", 0o644)
	o := openReq("u1", h.path("f"), len(data))
	o.Replace = true
	h.ok(h.open("u1", o))
	h.sendAll("u1", data, 0)
	h.refused(h.finish("u1", randomData(2*testPart + 1)[:2*testPart], false), "checksum")
	h.want("f", []byte("old"))
	if left := h.partFiles(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	h.refused(h.finish("u1", data, false), "unknown_upload")
}

func TestUpload_AsksBeforeItReplaces(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(10)
	h.write("f", "old", 0o600)
	r := h.refused(h.open("u1", openReq("u1", h.path("f"), 10)), "target_exists")
	if tgt := r.GetTarget(); !tgt.GetExists() || tgt.GetSize() != 3 || tgt.GetMtimeUnixNano() == 0 {
		t.Fatalf("target %v", tgt)
	}

	// It appears during the upload.
	h.ok(h.open("u2", openReq("u2", h.path("g"), 10)))
	h.sendAll("u2", data, 0)
	h.write("g", "other", 0o600)
	h.refused(h.finish("u2", data, false), "target_changed")
	h.want("g", []byte("other"))
	h.ok(h.finish("u2", data, true))
	h.want("g", data)

	// It changes during the upload.
	o := openReq("u3", h.path("f"), 10)
	o.Replace = true
	h.ok(h.open("u3", o))
	h.sendAll("u3", data, 0)
	h.write("f", "newer", 0o600)
	h.refused(h.finish("u3", data, false), "target_changed")
	h.ok(h.finish("u3", data, true))
	h.want("f", data)
}

func TestUpload_RefusesWhatIsNoFile(t *testing.T) {
	h := newUploadHost(t)
	if err := os.Mkdir(h.path("d"), 0o700); err != nil {
		t.Fatal(err)
	}
	o := openReq("u1", h.path("d"), 1)
	o.Replace = true
	h.refused(h.open("u1", o), "target_unsupported")
	h.refused(h.open("u1", openReq("u1", h.path("no/such/f"), 1)), "io")
	o = openReq("u1", h.path("no/such/f"), 1)
	o.Mkdirs = true
	h.ok(h.open("u1", o))
}

func TestUpload_NoRoom(t *testing.T) {
	h := newUploadHost(t)
	r := h.refused(h.open("u1", openReq("u1", h.path("f"), 1<<60)), "no_space")
	if r.GetNeededBytes() != 1<<60 || r.GetFreeBytes() <= 0 {
		t.Fatalf("needed %d, free %d", r.GetNeededBytes(), r.GetFreeBytes())
	}
	// A refused upload leaves no folders behind.
	o := openReq("u1", h.path("a/b/f"), 1<<60)
	o.Mkdirs = true
	h.refused(h.open("u1", o), "no_space")
	if _, err := os.Stat(h.path("a")); err == nil {
		t.Fatal("the folder was made")
	}
	o.Size = 1
	h.ok(h.open("u1", o))
	h.ok(h.abort("u1"))
	// What other uploads still need counts.
	half := int(r.GetFreeBytes() / 10 * 6)
	h.ok(h.open("u2", openReq("u2", h.path("f"), half)))
	h.refused(h.open("u3", openReq("u3", h.path("g"), half)), "no_space")
	h.ok(h.abort("u2"))
	h.ok(h.open("u3", openReq("u3", h.path("g"), half)))
	if n := len(h.partFiles()); n != 1 {
		t.Fatalf("%d part files, want 1", n)
	}
}

func TestUpload_NeedsThePluginAndItsPaths(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(testPart)
	h.refused(h.open("u1", openReq("u1", filepath.Join(filepath.Dir(h.dir), "elsewhere"), 1)), "denied")
	h.refused(h.open("u1", openReq("u1", "relative", 1)), "denied")
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))

	l := h.reg.plugins[uploadPluginID]
	l.entry.Enabled = false
	h.refused(h.part("u1", 0, data), "denied")
	l.entry.Enabled = true
	l.pctx.granted[pluginbundle.CapFSWrite] = false
	h.refused(h.part("u1", 0, data), "denied")
	l.pctx.granted[pluginbundle.CapFSWrite] = true
	h.ok(h.part("u1", 0, data))
	delete(h.reg.plugins, uploadPluginID)
	h.refused(h.finish("u1", data, false), "denied")
	h.ok(h.abort("u1")) // cleaning up needs no permission
}

func TestUpload_CleanUp(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(testPart)
	o := openReq("old", h.path("f"), len(data))
	o.KeepSeconds = 3600
	h.ok(h.open("old", o))
	h.ok(h.part("old", 0, data))
	h.ok(h.open("new", openReq("new", h.path("g"), len(data))))
	h.ok(h.open("done", openReq("done", h.path("h"), 0)))
	h.ok(h.finish("done", nil, false))

	h.reg.cleanUploads(time.Now().Add(24 * time.Hour))
	if n := len(h.reg.uploads()); n != 3 {
		t.Fatalf("%d uploads left, want 3", n)
	}
	conn := h.startPart("old", 0) // a part under way is left alone
	if err := link.WriteFrame(conn, &v2pb.FileChunk{Data: data[:1]}); err != nil {
		t.Fatal(err)
	}
	h.reg.cleanUploads(time.Now().Add(26 * time.Hour))
	if n := len(h.reg.uploads()); n != 3 {
		t.Fatalf("%d uploads left during a part, want 3", n)
	}
	_ = conn.Close()
	h.reg.waitIdle(t, "old")
	h.reg.cleanUploads(time.Now().Add(26 * time.Hour))
	h.refused(h.part("old", 0, data), "unknown_upload")
	if n := len(h.partFiles()); n != 1 {
		t.Fatalf("%d part files, want 1", n)
	}
	h.reg.cleanUploads(time.Now().Add(9 * 24 * time.Hour))
	if n := len(h.reg.uploads()) + len(h.partFiles()); n != 0 {
		t.Fatalf("%d entries and part files left", n)
	}
	h.want("h", nil) // the finished file stays
}

func (r *Registry) waitIdle(t *testing.T, id string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if release, free := r.writers.tryAcquire(id); free {
			release()
			return
		}
	}
	t.Fatal("the upload stays busy")
}

// An older agent answers with a StreamReject; the server reads it as a
// FileUploadReply.
func TestUpload_RejectOfOlderAgentDecodes(t *testing.T) {
	b, err := proto.Marshal(&v2pb.StreamReject{Code: "unsupported_type", Message: "no handler"})
	if err != nil {
		t.Fatal(err)
	}
	var r v2pb.FileUploadReply
	if err := proto.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.GetError() != "unsupported_type" || r.GetMessage() != "no handler" {
		t.Fatalf("decoded %v", &r)
	}
}
