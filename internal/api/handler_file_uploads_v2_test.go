package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const testUploadPart = 8 << 20

// uploadEnv is two server replicas on one database and one agent with
// the real sys-files-write, linked as in production.
type uploadEnv struct {
	*agentRouteFixture
	t       *testing.T
	dir     string // on the host
	links   *core.AgentLinkService
	reg     *agentplugin.Registry
	policy  *testUploadPolicy
	rec     *activity.Recorder
	uploads []*operations.FileUploads
	servers []*httptest.Server
	drain   *drain.State // of both
	// before, when set, runs before the agent serves a step.
	before atomic.Pointer[func(*v2pb.FileUploadRequest)]
	// refuse, when set, is the code the agent refuses uploads in parts with.
	refuse atomic.Pointer[string]
	mu     sync.Mutex
	ends   []*link.Session // both of the link
}

type testUploadPolicy struct {
	keep time.Duration
	max  int64
}

func (p *testUploadPolicy) UploadKeep() time.Duration { return p.keep }
func (p *testUploadPolicy) UploadMaxBytes() int64     { return p.max }

// writePlugin is an agent's registry with sys-files-write installed.
func writePlugin(t *testing.T) *agentplugin.Registry {
	t.Helper()
	src, err := filepath.Glob(filepath.Join("..", "server", "sysplugins", "embedded", "system-plugins", "com.platypus.sys-files-write", "*"))
	if err != nil || len(src) != 1 {
		t.Fatalf("staged versions: %v, %v", src, err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(src[0], name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	wasm := read("sys_files_write.wasm")
	paths := agentplugin.NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	pub := []byte(pluginbundle.EncodePublicKey(pk, ""))
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)), pub, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := pluginbundle.SetKeyID(read("plugin.yaml"), pk)
	sig, err := pluginbundle.SignPackage(sk, manifest, wasm)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := agentplugin.New(agentplugin.Options{Paths: paths, SystemPublisherKey: pub})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	if err := reg.InstallFromBytes(context.Background(), agentplugin.InstallParams{
		PluginID: "com.platypus.sys-files-write", Version: filepath.Base(src[0]), PublisherPubkey: pub,
		Manifest: manifest, Wasm: wasm, Signature: sig,
		Actor: "test", GrantedCapabilities: []pluginbundle.CapabilityID{"fs.write"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

func newUploadEnv(t *testing.T) *uploadEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &uploadEnv{
		agentRouteFixture: newAgentRouteFixture(t, "agent-uploads"), t: t, dir: dir,
		links: core.NewAgentLinkService(), reg: writePlugin(t), policy: &testUploadPolicy{keep: time.Hour}, drain: drain.New(),
	}
	e.RBAC.accessRecheck = 50 * time.Millisecond
	adv := agentplugin.Advertisement()
	if err := e.DB.Hosts().SetAgentSupport(context.Background(), e.AgentID, &adv); err != nil {
		t.Fatal(err)
	}
	e.rec = activity.New(e.DB)
	activity.SetRecorder(e.rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	for range 2 {
		audit := operations.NewTransferAudit(e.rec)
		uploads := operations.NewFileUploads(e.DB, e.links, e.policy, audit)
		cancels := NewTransferCancelRegistry()
		r := gin.New()
		RegisterV2FileArchiveRoutes(r, FileArchiveDeps{
			Service: e.links, RBAC: e.RBAC, Recorder: NewDBTransferRecorder(e.DB), Cancels: cancels, Activity: audit, Uploads: uploads, Drain: e.drain,
		})
		RegisterV1TransferRoutes(r, TransferRoutesDeps{DB: e.DB, RBAC: e.RBAC, Cancels: cancels, Uploads: uploads})
		srv := httptest.NewServer(r)
		t.Cleanup(srv.Close)
		e.uploads, e.servers = append(e.uploads, uploads), append(e.servers, srv)
	}
	e.connect()
	return e
}

// connect links the agent; disconnect cuts the link.
func (e *uploadEnv) connect() {
	e.t.Helper()
	sc, ac := net.Pipe()
	server, err := link.NewClientSession(sc)
	if err != nil {
		e.t.Fatal(err)
	}
	agent, err := link.NewServerSession(ac)
	if err != nil {
		e.t.Fatal(err)
	}
	e.mu.Lock()
	e.ends = []*link.Session{server, agent}
	e.mu.Unlock()
	e.t.Cleanup(func() { _ = server.Close(); _ = agent.Close() })
	e.links.Register(e.AgentID, server)
	go func() {
		for {
			hdr, stream, err := agent.Accept()
			if err != nil {
				return
			}
			go func() {
				if before := e.before.Load(); before != nil && hdr.GetType() == v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD {
					var req v2pb.FileUploadRequest
					_ = proto.Unmarshal(hdr.GetMetadata(), &req)
					(*before)(&req)
				}
				if code := e.refuse.Load(); code != nil && hdr.GetType() == v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD {
					_ = link.WriteFrame(stream, &v2pb.FileUploadReply{Error: *code, Message: "not here"})
					_ = stream.Close()
					return
				}
				_, _ = e.reg.DispatchStream(context.Background(), hdr.GetType(), stream, hdr.GetMetadata())
			}()
		}
	}()
}

func (e *uploadEnv) disconnect() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.ends {
		_ = s.Close()
	}
	e.links.Unregister(e.AgentID, e.ends[0])
}

type uploadAnswer struct {
	operations.UploadStatus
	Code   string                   `json:"code"`
	Upload *operations.UploadStatus `json:"upload"`
	Target *operations.UploadTarget `json:"target"`
}

// call sends a request as the fixture's admin to replica n.
func (e *uploadEnv) call(n int, method, suffix string, body io.Reader, hdr ...string) (int, uploadAnswer) {
	return e.callAs(e.Token, n, method, e.URL(suffix), body, hdr...)
}

func (e *uploadEnv) callAs(token string, n int, method, url string, body io.Reader, hdr ...string) (int, uploadAnswer) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.servers[n].URL+url, body)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	for i := 0; i < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	var a uploadAnswer
	if len(b) > 0 {
		if err := json.Unmarshal(b, &a); err != nil {
			e.t.Fatalf("%s %s: %d %s", method, url, resp.StatusCode, b)
		}
	}
	a.UploadStatus.Target = a.Target // the outer field takes it
	return resp.StatusCode, a
}

func (e *uploadEnv) start(name string, size int, replace bool) (int, uploadAnswer) {
	e.t.Helper()
	b, _ := json.Marshal(map[string]any{"path": filepath.Join(e.dir, name), "size": size, "file_name": "my " + name, "replace": replace})
	return e.call(0, http.MethodPost, "/fs/uploads", bytes.NewReader(b))
}

func (e *uploadEnv) mustStart(name string, data []byte) operations.UploadStatus {
	e.t.Helper()
	code, a := e.start(name, len(data), true)
	if code != http.StatusCreated {
		e.t.Fatalf("start: %d %+v", code, a)
	}
	return a.UploadStatus
}

func partURL(st operations.UploadStatus) string {
	return fmt.Sprintf("/fs/uploads/%s?offset=%d&chain=%s", st.TransferID, st.Received, st.Chain)
}

func nextPart(st operations.UploadStatus, data []byte) []byte {
	return data[st.Received:min(st.Received+st.PartSize, int64(len(data)))]
}

func (e *uploadEnv) part(n int, st operations.UploadStatus, data []byte) operations.UploadStatus {
	e.t.Helper()
	code, a := e.call(n, http.MethodPut, partURL(st), bytes.NewReader(nextPart(st, data)))
	if code != http.StatusOK {
		e.t.Fatalf("part at %d: %d %+v", st.Received, code, a)
	}
	return a.UploadStatus
}

func (e *uploadEnv) sendAll(st operations.UploadStatus, data []byte) operations.UploadStatus {
	e.t.Helper()
	for n := 0; st.Received < int64(len(data)); n++ {
		st = e.part(n%2, st, data) // the replicas in turn
	}
	return st
}

func (e *uploadEnv) finish(id string, replace bool) (int, uploadAnswer) {
	e.t.Helper()
	return e.call(1, http.MethodPost, "/fs/uploads/"+id+"/finish", strings.NewReader(fmt.Sprintf(`{"replace":%v}`, replace)))
}

func (e *uploadEnv) status(id string) operations.UploadStatus {
	e.t.Helper()
	code, a := e.call(0, http.MethodGet, "/fs/uploads/"+id, nil)
	if code != http.StatusOK {
		e.t.Fatalf("status: %d %+v", code, a)
	}
	return a.UploadStatus
}

// settled waits until no finish runs.
func (e *uploadEnv) settled(id string) operations.UploadStatus {
	e.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if st := e.status(id); st.State != storage.UploadFinishing {
			return st
		}
	}
	e.t.Fatal("still finishing")
	return operations.UploadStatus{}
}

func (e *uploadEnv) finishDone(id string) {
	e.t.Helper()
	if code, a := e.finish(id, false); code != http.StatusAccepted {
		e.t.Fatalf("finish: %d %+v", code, a)
	}
	if st := e.settled(id); st.Status != storage.TransferStatusDone {
		e.t.Fatalf("ended as %+v", st)
	}
}

func (e *uploadEnv) wantFile(name string, data []byte) {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dir, name))
	if err != nil || !bytes.Equal(b, data) {
		e.t.Fatalf("%s: %d bytes, %v; want the %d sent", name, len(b), err, len(data))
	}
}

func (e *uploadEnv) partFiles() int {
	m, _ := filepath.Glob(filepath.Join(e.dir, ".platypus-upload-*"))
	return len(m)
}

func (e *uploadEnv) transfers() []transferItem {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.servers[1].URL+"/api/v1/projects/"+e.ProjectID+"/transfers", nil)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var l transferListResponse
	if err := json.NewDecoder(resp.Body).Decode(&l); err != nil {
		e.t.Fatal(err)
	}
	return l.Items
}

// uploadRows are the activity rows about uploads, once all are written.
func (e *uploadEnv) uploadRows() (outcomes []string) {
	e.t.Helper()
	e.rec.Close()
	rows, _, err := e.DB.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{
		ProjectID: &e.ProjectID, Categories: []string{storage.CategoryFile},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range rows {
		if r.Action == "upload.file" {
			outcomes = append(outcomes, r.Outcome)
		}
	}
	return outcomes
}

func uploadData(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(int64(n))).Read(b) //nolint:gosec // test data
	return b
}

func wantCode(t *testing.T, what string, status int, a uploadAnswer, wantStatus int, wantCode string) {
	t.Helper()
	if status != wantStatus || a.Code != wantCode {
		t.Fatalf("%s: %d %q %s; want %d %q", what, status, a.Code, a.Error, wantStatus, wantCode)
	}
}

// Parts through two replicas in turn, then one file, one transfer and
// one activity row.
func TestFileUploads_TwoReplicas(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(2*testUploadPart + 12345)
	st := e.mustStart("f", data)
	if st.PartSize != testUploadPart || st.Received != 0 || st.Chain != strings.Repeat("0", 64) || st.State != storage.UploadOpen {
		t.Fatalf("started: %+v", st)
	}
	st = e.part(0, st, data)
	items := e.transfers()
	if len(items) != 1 || items[0].Status != storage.TransferStatusRunning || items[0].BytesTransferred != testUploadPart {
		t.Fatalf("transfers: %+v", items)
	}
	if u := items[0].Upload; u == nil || u.FileName != "my f" || u.Received != testUploadPart || u.State != storage.UploadOpen {
		t.Fatalf("upload: %+v", u)
	}
	sum := sha256.Sum256(data[:testUploadPart])
	chain := sha256.Sum256(append(make([]byte, 32), sum[:]...))
	if st.Chain != hex.EncodeToString(chain[:]) {
		t.Fatalf("chain %s, want %x", st.Chain, chain)
	}
	st = e.sendAll(st, data)
	if _, err := os.Stat(filepath.Join(e.dir, "f")); err == nil {
		t.Fatal("the file is there before the finish")
	}
	e.finishDone(st.TransferID)
	e.wantFile("f", data)
	if code, a := e.finish(st.TransferID, false); code != http.StatusAccepted || a.Status != storage.TransferStatusDone {
		t.Fatalf("finish again: %d %+v", code, a)
	}
	items = e.transfers()
	if len(items) != 1 || items[0].Status != storage.TransferStatusDone || items[0].BytesTransferred != int64(len(data)) || items[0].Upload != nil {
		t.Fatalf("transfers: %+v", items)
	}
	if rows := e.uploadRows(); len(rows) != 1 || rows[0] != storage.OutcomeSuccess {
		t.Fatalf("activity rows: %v", rows)
	}
}

func TestFileUploads_EmptyFile(t *testing.T) {
	e := newUploadEnv(t)
	e.finishDone(e.mustStart("empty", nil).TransferID)
	e.wantFile("empty", nil)
}

func TestFileUploads_WrongPart(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(testUploadPart + 1000)
	first := e.mustStart("f", data)
	st := e.part(0, first, data)

	position := func(what string, st operations.UploadStatus, body []byte) {
		t.Helper()
		code, a := e.call(1, http.MethodPut, partURL(st), bytes.NewReader(body))
		wantCode(t, what, code, a, http.StatusConflict, "upload_position")
		if a.Upload == nil || a.Upload.Received != testUploadPart {
			t.Fatalf("%s: position %+v", what, a.Upload)
		}
	}
	position("the first part again", first, data[:testUploadPart])
	other := st
	other.Chain = first.Chain
	position("another file", other, data[testUploadPart:])
	other = st
	other.Received = 0
	position("another place", other, data[testUploadPart:])

	code, a := e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data[testUploadPart:len(data)-1]))
	wantCode(t, "too short", code, a, http.StatusBadRequest, "invalid_argument")
	code, a = e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data[testUploadPart-1:]))
	wantCode(t, "too long", code, a, http.StatusBadRequest, "invalid_argument")
	digest := func(b []byte) string {
		s := sha256.Sum256(b)
		return "sha-256=:" + base64.StdEncoding.EncodeToString(s[:]) + ":"
	}
	code, a = e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data[testUploadPart:]), "Content-Digest", digest(data))
	wantCode(t, "wrong digest", code, a, http.StatusBadRequest, "invalid_argument")
	code, a = e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data[testUploadPart:]), "Content-Digest", "sha-256=:x:")
	wantCode(t, "malformed digest", code, a, http.StatusBadRequest, "invalid_argument")
	code, a = e.finish(st.TransferID, false)
	wantCode(t, "finish without the last part", code, a, http.StatusConflict, "upload_position")

	code, a = e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data[testUploadPart:]), "Content-Digest", digest(data[testUploadPart:]))
	if code != http.StatusOK {
		t.Fatalf("right digest: %d %+v", code, a)
	}
	e.finishDone(st.TransferID)
	e.wantFile("f", data)
}

// Of the same part twice at once, one is taken and the other is told
// where the upload is.
func TestFileUploads_SamePartTwice(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(testUploadPart)
	st := e.mustStart("f", data)
	var mu sync.Mutex
	var codes []int
	var wg sync.WaitGroup
	for n := range 2 {
		wg.Go(func() {
			code, _ := e.call(n, http.MethodPut, partURL(st), bytes.NewReader(data))
			mu.Lock()
			codes = append(codes, code)
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes[0]+codes[1] != http.StatusOK+http.StatusConflict {
		t.Fatalf("answers %v, want one 200 and one 409", codes)
	}
	e.finishDone(st.TransferID)
	e.wantFile("f", data)

	// The other request is stored between the agent's answer and ours.
	st = e.mustStart("g", data)
	before := func(req *v2pb.FileUploadRequest) {
		if req.GetPart() == nil {
			return
		}
		ctx := context.Background()
		u, err := e.DB.FileUploads().Get(ctx, st.TransferID)
		if err == nil {
			_, err = e.DB.FileUploads().Advance(ctx, u, testUploadPart, strings.Repeat("a", 64), time.Now())
		}
		if err != nil {
			t.Error(err)
		}
	}
	e.before.Store(&before)
	code, a := e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data))
	wantCode(t, "the later one", code, a, http.StatusConflict, "upload_position")
}

// The connection breaks in a part: the client asks and goes on. The
// broken request writes no activity row.
func TestFileUploads_BrokenConnection(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(testUploadPart + 5)
	st := e.mustStart("f", data)
	pr, pw := io.Pipe()
	req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL(partURL(st)), pr)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.ContentLength = testUploadPart
	go func() {
		_, _ = pw.Write(data[:3<<20])
		_ = pw.CloseWithError(io.ErrClosedPipe)
	}()
	if resp, err := http.DefaultClient.Do(req); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("the broken request got %d", resp.StatusCode)
	}
	if got := e.status(st.TransferID); got.Received != 0 || got.State != storage.UploadOpen {
		t.Fatalf("after the break: %+v", got)
	}
	e.disconnect()
	code, a := e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data[:testUploadPart]))
	wantCode(t, "agent offline", code, a, http.StatusNotFound, "offline")
	e.connect()
	// The broken request may still be on its way, and takes the upload over
	// when it reaches the agent. The page then sends the part again.
	for range 2 {
		code, a = e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data[:testUploadPart]))
		if code == http.StatusOK {
			break
		}
		wantCode(t, "overtaken", code, a, http.StatusConflict, "upload_position")
		if a.Upload == nil || a.Upload.Received != 0 {
			t.Fatalf("overtaken: %+v", a.Upload)
		}
	}
	if code != http.StatusOK {
		t.Fatalf("overtaken twice by one request: %d %+v", code, a)
	}
	e.sendAll(a.UploadStatus, data)
	e.finishDone(st.TransferID)
	e.wantFile("f", data)
	if rows := e.uploadRows(); len(rows) != 1 {
		t.Fatalf("activity rows: %v", rows)
	}
}

// The bytes of a part show while it is on its way, not only at its end:
// on a slow line that is minutes.
func TestFileUploads_ProgressInAPart(t *testing.T) {
	e := newUploadEnv(t)
	var most atomic.Int64
	next := e.uploads[0].OnChange
	e.uploads[0].OnChange = func(ft *storage.FileTransfer, u *storage.FileUpload) {
		if u != nil && u.Received == 0 {
			most.Store(max(most.Load(), ft.BytesTransferred))
		}
		next(ft, u)
	}
	data := uploadData(2 << 20)
	st := e.mustStart("f", data)
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(data[:1<<20])
		time.Sleep(700 * time.Millisecond)
		_, _ = pw.Write(data[1<<20:])
		_ = pw.Close()
	}()
	req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL(partURL(st)), pr)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.ContentLength = int64(len(data))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if n := most.Load(); resp.StatusCode != http.StatusOK || n < 1<<20 {
		t.Fatalf("status %d, showed %d bytes", resp.StatusCode, n)
	}
}

func TestFileUploads_SilentClient(t *testing.T) {
	setUploadIdle(t, 500*time.Millisecond)
	e := newUploadEnv(t)
	data := uploadData(1000)
	st := e.mustStart("f", data)
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	go func() { _, _ = pw.Write(data[:10]) }()
	req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL(partURL(st)), pr)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.ContentLength = int64(len(data))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusGatewayTimeout {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	// Longer than uploadIdle until the agent answers: that is no silence.
	before := func(req *v2pb.FileUploadRequest) {
		if req.GetPart() != nil {
			time.Sleep(3 * uploadIdle)
		}
	}
	e.before.Store(&before)
	e.part(0, st, data)
}

func TestFileUploads_Target(t *testing.T) {
	e := newUploadEnv(t)
	target := filepath.Join(e.dir, "f")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, a := e.start("f", 10, false)
	wantCode(t, "existing target", code, a, http.StatusConflict, "already_exists")
	if a.Target == nil || a.Target.Size != 3 || a.Target.ModifiedAt == "" {
		t.Fatalf("target: %+v", a.Target)
	}
	if a.Target.LinkTo != "" {
		t.Fatalf("a plain file leads to %q", a.Target.LinkTo)
	}
	if err := os.Symlink("f", filepath.Join(e.dir, "link")); err == nil {
		code, a = e.start("link", 10, false)
		wantCode(t, "a link to a file", code, a, http.StatusConflict, "already_exists")
		if real, _ := filepath.EvalSymlinks(target); a.Target.LinkTo != real {
			t.Fatalf("the link leads to %q, want %q", a.Target.LinkTo, real)
		}
	}
	if n := len(e.transfers()); n != 0 {
		t.Fatalf("the question left %d transfers", n)
	}

	data := uploadData(10)
	st := e.sendAll(e.mustStart("f", data), data)
	if err := os.WriteFile(target, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.finish(st.TransferID, false); code != http.StatusAccepted {
		t.Fatalf("finish: %d", code)
	}
	got := e.settled(st.TransferID)
	if got.State != storage.UploadTargetChanged || got.Target == nil || got.Target.Size != 7 {
		t.Fatalf("after the change: %+v", got)
	}
	e.wantFile("f", []byte("changed"))
	if code, _ := e.finish(st.TransferID, true); code != http.StatusAccepted {
		t.Fatalf("finish with replace: %d", code)
	}
	if got := e.settled(st.TransferID); got.Status != storage.TransferStatusDone {
		t.Fatalf("after replace: %+v", got)
	}
	e.wantFile("f", data)

	// A refusal for good is a failed transfer, as for any upload.
	code, a = e.start(".", 10, true)
	wantCode(t, "a folder", code, a, http.StatusConflict, "conflict")
	if items := e.transfers(); len(items) != 2 || items[0].Status != storage.TransferStatusFailed {
		t.Fatalf("transfers: %+v", items)
	}
}

// Access is read again for every request.
func TestFileUploads_Access(t *testing.T) {
	e := newUploadEnv(t)
	ctx := context.Background()
	op := seedUserForAPITest(t, e.DB, "op", user.RoleViewer)
	other := seedUserForAPITest(t, e.DB, "other", user.RoleViewer)
	for _, u := range []*user.User{op, other} {
		if err := e.DB.Projects().AddMember(ctx, e.ProjectID, u.ID, user.RoleOperator); err != nil {
			t.Fatal(err)
		}
	}
	token := mintSessionForTest(t, e.DB, op)
	data := uploadData(10)
	body, _ := json.Marshal(map[string]any{"path": filepath.Join(e.dir, "f"), "size": len(data)})
	code, a := e.callAs(token, 0, http.MethodPost, e.URL("/fs/uploads"), bytes.NewReader(body))
	if code != http.StatusCreated {
		t.Fatalf("start: %d %+v", code, a)
	}
	st := a.UploadStatus
	put := func(token, url string) (int, uploadAnswer) {
		return e.callAs(token, 0, http.MethodPut, url, bytes.NewReader(data))
	}

	for name, tok := range map[string]string{"another member": mintSessionForTest(t, e.DB, other), "a server admin": e.Token} {
		code, a = put(tok, e.URL(partURL(st)))
		wantCode(t, name, code, a, http.StatusForbidden, "forbidden")
		code, a = e.callAs(tok, 0, http.MethodGet, e.URL("/fs/uploads/"+st.TransferID), nil)
		wantCode(t, name+" asks", code, a, http.StatusForbidden, "forbidden")
		code, a = e.callAs(tok, 0, http.MethodPost, e.URL("/fs/uploads/"+st.TransferID+"/finish"), nil)
		wantCode(t, name+" finishes", code, a, http.StatusForbidden, "forbidden")
	}
	code, a = put(token, e.URL(strings.Replace(partURL(st), st.TransferID, "nothing", 1)))
	wantCode(t, "unknown upload", code, a, http.StatusNotFound, "not_found")

	// Another host of the project, linked to the same agent process.
	if _, err := e.DB.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: e.ProjectID, MachineID: "m2", Fingerprint: "fp2",
		Hostname: "h2", OS: "linux", SeenAt: time.Now().UTC(), AgentID: "agent-2"}); err != nil {
		t.Fatal(err)
	}
	e.links.Register("agent-2", e.ends[0])
	code, a = put(token, strings.Replace(e.URL(partURL(st)), e.AgentID, "agent-2", 1))
	wantCode(t, "another host", code, a, http.StatusNotFound, "not_found")

	if err := e.DB.Projects().RemoveMember(ctx, e.ProjectID, op.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ = put(token, e.URL(partURL(st))); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Fatalf("after leaving the project: %d", code)
	}
	if err := e.DB.Projects().AddMember(ctx, e.ProjectID, op.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	code, a = put(token, e.URL(partURL(st)))
	wantCode(t, "as a viewer", code, a, http.StatusForbidden, "forbidden")
	if u, err := e.DB.FileUploads().Get(ctx, st.TransferID); err != nil || u.Received != 0 {
		t.Fatalf("something was taken: %+v, %v", u, err)
	}
}

// loseAccess signs the fixture's admin out.
func (e *uploadEnv) loseAccess() { accessLosses["session revoked"](e.t, e.agentRouteFixture) }

// A server that stops says that it is not the host that failed.
func TestFileUploads_LinkEndsDuringPart(t *testing.T) {
	for _, tc := range []struct {
		stops  bool
		status int
		code   string
	}{{true, http.StatusServiceUnavailable, "unavailable"}, {false, http.StatusBadGateway, "upstream"}} {
		t.Run(tc.code, func(t *testing.T) {
			e := newUploadEnv(t)
			data := uploadData(1000)
			st := e.mustStart("f", data)
			before := func(*v2pb.FileUploadRequest) {
				if tc.stops {
					e.drain.Begin()
				}
				e.disconnect()
			}
			e.before.Store(&before)
			if code, a := e.call(0, http.MethodPut, partURL(st), bytes.NewReader(data)); code != tc.status || a.Code != tc.code {
				t.Fatalf("answer %d %+v", code, a)
			}
			e.before.Store(nil)
			e.connect()
			if st = e.sendAll(st, data); st.Received != int64(len(data)) {
				t.Errorf("received %d", st.Received)
			}
		})
	}
}

// A part on its way when the access ends does not count, and the upload
// can go on after signing in again.
func TestFileUploads_AccessEndsDuringPart(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(1000)
	st := e.mustStart("f", data)
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	go func() { _, _ = pw.Write(data[:10]) }() // then nothing
	before := func(*v2pb.FileUploadRequest) { e.loseAccess() }
	e.before.Store(&before)
	req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL(partURL(st)), pr)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.ContentLength = int64(len(data))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestTimeout || !strings.Contains(string(b), "access ended") {
		t.Fatalf("answer %d %s, want 408 with the reason", resp.StatusCode, b)
	}
	u, err := e.DB.FileUploads().Get(context.Background(), st.TransferID)
	if err != nil || u.Received != 0 || u.State != storage.UploadOpen {
		t.Fatalf("upload: %+v, %v", u, err)
	}
}

// A finish runs on after its request; it ends with the access all the
// same, and the upload waits as before.
func TestFileUploads_AccessEndsDuringFinish(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(1000)
	st := e.sendAll(e.mustStart("f", data), data)
	resume := make(chan struct{})
	before := func(req *v2pb.FileUploadRequest) {
		if req.GetFinish() != nil {
			<-resume
			runtime.Goexit() // the agent never served it
		}
	}
	e.before.Store(&before)
	if code, a := e.finish(st.TransferID, false); code != http.StatusAccepted {
		t.Fatalf("finish: %d %+v", code, a)
	}
	e.loseAccess()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		u, err := e.DB.FileUploads().Get(context.Background(), st.TransferID)
		if err == nil && u.State == storage.UploadOpen && u.Error == operations.ErrAccessEnded.Error() {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("upload: %+v, %v", u, err)
		}
	}
	close(resume)
}

func (e *uploadEnv) cancel(id string) (int, uploadAnswer) {
	return e.callAs(e.Token, 1, http.MethodPost, "/api/v1/projects/"+e.ProjectID+"/transfers/"+id+"/cancel", nil)
}

func TestFileUploads_Cancel(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(testUploadPart + 10)

	// Waiting between two parts, online and offline.
	for _, online := range []bool{true, false} {
		st := e.part(0, e.mustStart("f", data), data)
		if !online {
			e.disconnect()
		}
		if code, a := e.cancel(st.TransferID); code != http.StatusAccepted {
			t.Fatalf("cancel: %d %+v", code, a)
		}
		code, a := e.cancel(st.TransferID)
		wantCode(t, "cancel twice", code, a, http.StatusNotFound, "not_found")
		if got := e.transfers()[0]; got.Status != storage.TransferStatusCanceled || got.Upload != nil {
			t.Fatalf("transfer: %+v", got)
		}
		if !online {
			e.connect()
			break
		}
		if n := e.partFiles(); n != 0 {
			t.Fatalf("%d part files left", n)
		}
		code, a = e.call(0, http.MethodPut, partURL(st), bytes.NewReader(nextPart(st, data)))
		wantCode(t, "part after cancel", code, a, http.StatusGone, "gone")
		code, a = e.finish(st.TransferID, false)
		wantCode(t, "finish after cancel", code, a, http.StatusGone, "gone")
	}

	// While a part is under way on the other replica.
	st := e.mustStart("g", data)
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	go func() { _, _ = pw.Write(data[:1<<20]) }()
	done := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL(partURL(st)), pr)
		req.Header.Set("Authorization", "Bearer "+e.Token)
		req.ContentLength = testUploadPart
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- 0
			return
		}
		_ = resp.Body.Close()
		done <- resp.StatusCode
	}()
	for e.partBytes() < 1<<20 {
		time.Sleep(5 * time.Millisecond)
	}
	if code, a := e.cancel(st.TransferID); code != http.StatusAccepted {
		t.Fatalf("cancel: %d %+v", code, a)
	}
	select {
	case code := <-done:
		// 409 if the part ended before the cancel was stored.
		if code != http.StatusGone && code != http.StatusConflict {
			t.Fatalf("the part got %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the part still waits")
	}
	if got := e.transfers()[0]; got.Status != storage.TransferStatusCanceled {
		t.Fatalf("transfer: %+v", got)
	}
}

// partBytes is the size of the newest upload's part file.
func (e *uploadEnv) partBytes() (n int64) {
	m, _ := filepath.Glob(filepath.Join(e.dir, ".platypus-upload-*"))
	var newest time.Time
	for _, p := range m {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(newest) {
			newest, n = info.ModTime(), info.Size()
		}
	}
	return n
}

func TestFileUploads_Limits(t *testing.T) {
	e := newUploadEnv(t)
	for i := range 20 {
		e.mustStart(fmt.Sprint("f", i), uploadData(1))
	}
	code, a := e.start("more", 1, false)
	wantCode(t, "one too many", code, a, http.StatusConflict, "conflict")

	e.policy.max = 100
	code, a = e.start("big", 101, false)
	wantCode(t, "too large", code, a, http.StatusRequestEntityTooLarge, "too_large")
	e.policy.max = 0
	if err := e.DB.Hosts().SetAgentSupport(context.Background(), e.AgentID, nil); err != nil {
		t.Fatal(err)
	}
	code, a = e.start("old", 1, false)
	wantCode(t, "older agent", code, a, http.StatusConflict, "needs_agent_upgrade")

	code, a = e.call(0, http.MethodPost, "/fs/uploads", strings.NewReader(`{"size":1}`))
	wantCode(t, "no path", code, a, http.StatusBadRequest, "invalid_argument")
}

func TestFileUploads_NoRoom(t *testing.T) {
	e := newUploadEnv(t)
	code, a := e.start("f", 1<<60, false)
	wantCode(t, "no room", code, a, http.StatusInsufficientStorage, "no_space")
}

func TestFileUploads_Expire(t *testing.T) {
	e := newUploadEnv(t)
	st := e.mustStart("f", uploadData(10))
	run := func() {
		ctx, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer stop()
		e.uploads[0].Run(ctx)
	}
	run()
	if got := e.status(st.TransferID); got.Status != storage.TransferStatusRunning {
		t.Fatalf("too early: %+v", got)
	}
	if _, err := e.DB.ExecContext(context.Background(), `UPDATE file_uploads SET expires_at_ms = 1`); err != nil {
		t.Fatal(err)
	}
	run()
	run()
	if got := e.status(st.TransferID); got.Status != storage.TransferStatusFailed || !strings.Contains(got.Error, "expired") {
		t.Fatalf("after it expired: %+v", got)
	}
	if rows := e.uploadRows(); len(rows) != 1 || rows[0] != storage.OutcomeError {
		t.Fatalf("activity rows: %v", rows)
	}
}

// The host lost the data: the upload ends and says so.
func TestFileUploads_PartFileGone(t *testing.T) {
	e := newUploadEnv(t)
	data := uploadData(testUploadPart + 1)
	st := e.part(0, e.mustStart("f", data), data)
	m, _ := filepath.Glob(filepath.Join(e.dir, ".platypus-upload-*"))
	if err := os.Remove(m[0]); err != nil {
		t.Fatal(err)
	}
	code, a := e.call(0, http.MethodPut, partURL(st), bytes.NewReader(nextPart(st, data)))
	wantCode(t, "part", code, a, http.StatusGone, "gone")
	if got := e.status(st.TransferID); got.Status != storage.TransferStatusFailed {
		t.Fatalf("status: %+v", got)
	}
}

// A finish that broke may be sent again: after the link was lost, after
// its replica died, and when only the answer was lost.
func TestFileUploads_FinishAgain(t *testing.T) {
	e := newUploadEnv(t)
	ctx := context.Background()
	data := uploadData(100)
	st := e.sendAll(e.mustStart("f", data), data)

	before := func(req *v2pb.FileUploadRequest) {
		if req.GetFinish() != nil {
			e.disconnect()
		}
	}
	e.before.Store(&before)
	if code, a := e.finish(st.TransferID, false); code != http.StatusAccepted {
		t.Fatalf("finish: %d %+v", code, a)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		u, err := e.DB.FileUploads().Get(ctx, st.TransferID)
		if err != nil || time.Now().After(end) {
			t.Fatalf("upload: %+v, %v", u, err)
		}
		if u.State == storage.UploadOpen && u.Error != "" {
			break
		}
	}
	e.before.Store(nil)
	e.connect()

	// A replica that died a while ago, and one that lives.
	u, _ := e.DB.FileUploads().Get(ctx, st.TransferID)
	now := time.Now()
	if ok, err := e.DB.FileUploads().BeginFinish(ctx, u, now, now); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, a := e.finish(st.TransferID, false); a.State != storage.UploadFinishing {
		t.Fatalf("while another replica finishes: %+v", a)
	}
	time.Sleep(50 * time.Millisecond)
	if got := e.status(st.TransferID); got.State != storage.UploadFinishing {
		t.Fatalf("two finishes at once: %+v", got)
	}
	if _, err := e.DB.ExecContext(ctx, `UPDATE file_uploads SET last_active_at_ms = 1`); err != nil {
		t.Fatal(err)
	}
	e.finishDone(st.TransferID)
	e.wantFile("f", data)
}

// PUT /fs/upload, one request for the whole file, replaces it at the end
// or not at all.
func TestFileUpload_WholeLeavesNoHalfFile(t *testing.T) {
	e := newUploadEnv(t)
	target := filepath.Join(e.dir, "f")
	if err := os.WriteFile(target, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	put := func(body io.Reader, size int64) (int, error) {
		req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL("/fs/upload?path="+target), body)
		req.Header.Set("Authorization", "Bearer "+e.Token)
		req.ContentLength = size
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}
	data := uploadData(2*testUploadPart + 100)
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(data[:testUploadPart+10])
		_ = pw.CloseWithError(io.ErrClosedPipe)
	}()
	if code, err := put(pr, int64(len(data))); err == nil {
		t.Fatalf("the broken request got %d", code)
	}
	for end := time.Now().Add(10 * time.Second); e.partFiles() > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the part file stays")
		}
	}
	e.wantFile("f", []byte("old"))

	if code, err := put(bytes.NewReader(data), int64(len(data))); code != http.StatusOK {
		t.Fatalf("whole file: %d %v", code, err)
	}
	e.wantFile("f", data)
	if info, _ := os.Stat(target); info.Mode() != 0o640 {
		t.Fatalf("mode %v", info.Mode())
	}
	if code, err := put(http.NoBody, 0); code != http.StatusOK {
		t.Fatalf("empty file: %d %v", code, err)
	}
	e.wantFile("f", nil)
	if n := len(e.transfers()); n != 3 {
		t.Fatalf("%d transfers", n)
	}
}

// The agent refuses in the middle of a request: that is a failure with
// its reason, not a cancellation.
func TestFileUpload_WholeRefused(t *testing.T) {
	e := newUploadEnv(t)
	before := func(req *v2pb.FileUploadRequest) {
		if req.GetPart().GetOffset() > 0 {
			m, _ := filepath.Glob(filepath.Join(e.dir, ".platypus-upload-*"))
			for _, p := range m {
				_ = os.Remove(p)
			}
		}
	}
	e.before.Store(&before)
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	data := uploadData(testUploadPart + 1000)
	go func() { _, _ = pw.Write(data) }() // and then nothing
	req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL("/fs/upload?path="+filepath.Join(e.dir, "f")), pr)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.ContentLength = 3 * testUploadPart
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("status %d", resp.StatusCode)
	}
	items := e.transfers()
	if len(items) != 1 || items[0].Status != storage.TransferStatusFailed || items[0].ErrorMessage == "" {
		t.Fatalf("transfers: %+v", items)
	}
}

// What a rename cannot replace is still written in place.
func TestFileUpload_WholeFallsBack(t *testing.T) {
	e := newUploadEnv(t)
	put := func(name, content string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, e.servers[0].URL+e.URL("/fs/upload?path="+filepath.Join(e.dir, name)), strings.NewReader(content))
		req.Header.Set("Authorization", "Bearer "+e.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, string(b)
	}
	for _, code := range []string{"target_unsupported", "io", "unsupported_type"} {
		e.refuse.Store(&code)
		if status, b := put("f", code); status != http.StatusOK {
			t.Fatalf("%s: status %d: %s", code, status, b)
		}
		e.wantFile("f", []byte(code))
	}
	e.refuse.Store(nil)

	// A link that leads to no file is no name for a new one.
	if err := os.Symlink("behind", filepath.Join(e.dir, "dangling")); err != nil {
		t.Skip(err)
	}
	if status, b := put("dangling", "abc"); status != http.StatusConflict || !strings.Contains(b, "leads to no file") {
		t.Fatalf("status %d: %s", status, b)
	}
	if _, err := os.Lstat(filepath.Join(e.dir, "behind")); !os.IsNotExist(err) {
		t.Fatalf("behind: %v", err)
	}
}
