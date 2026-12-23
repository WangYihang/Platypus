package api

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// archiveTestAgent registers a Session under agentID and answers
// STREAM_TYPE_FILE_SCAN + STREAM_TYPE_FILE_ARCHIVE streams via the
// supplied callbacks. Mirrors fileTestAgent but for the new
// archive-flavored streams.
type archiveTestAgent struct {
	svc      *core.AgentLinkService
	peer     *link.Session
	fixture  *agentRouteFixture
	cancels  *TransferCancelRegistry
	recorder *FakeTransferRecorder
}

// FakeTransferRecorder swaps in for the production recorder during
// tests, capturing all transfer state transitions in memory so
// assertions can inspect the timeline directly.
type FakeTransferRecorder struct {
	mu      sync.Mutex
	created []*storage.FileTransfer
	updates []TransferProgressUpdate
	finals  []TransferFinalUpdate
	// finishCh is closed (and cleared) by the next Finish; see
	// waitFinals.
	finishCh chan struct{}
	onCreate func() // may be nil
}

type TransferProgressUpdate struct {
	ID    string
	Bytes int64
	Wire  int64
	Total int64
}

type TransferFinalUpdate struct {
	ID     string
	Status string
	Bytes  int64
	Wire   int64
	Error  string
}

func (f *FakeTransferRecorder) Create(_ context.Context, ft *storage.FileTransfer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Snapshot the row at creation time so test assertions about
	// initial state aren't fooled by later mutations on the same
	// pointer (the production handler reuses the struct as the
	// "live" transfer state).
	cp := *ft
	f.created = append(f.created, &cp)
	if f.onCreate != nil {
		f.onCreate()
	}
	return nil
}

func (f *FakeTransferRecorder) UpdateProgress(_ context.Context, id string, bytes, wireBytes, total int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, TransferProgressUpdate{ID: id, Bytes: bytes, Wire: wireBytes, Total: total})
	return nil
}

func (f *FakeTransferRecorder) Finish(_ context.Context, id, status string, bytes, wireBytes int64, errMsg string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finals = append(f.finals, TransferFinalUpdate{ID: id, Status: status, Bytes: bytes, Wire: wireBytes, Error: errMsg})
	if f.finishCh != nil {
		close(f.finishCh)
		f.finishCh = nil
	}
	return nil
}

// waitFinals blocks until Finish has been called at least n times and
// returns a snapshot of the final updates.
//
// A test cannot assume Finish has run just because it read the response
// body to EOF. When a handler sets Content-Length, the client sees EOF
// as soon as the last byte is flushed, while the handler records the
// final status only after that, on its way out.
func (f *FakeTransferRecorder) waitFinals(t *testing.T, n int) []TransferFinalUpdate {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		f.mu.Lock()
		if len(f.finals) >= n {
			out := append([]TransferFinalUpdate(nil), f.finals...)
			f.mu.Unlock()
			return out
		}
		if f.finishCh == nil {
			f.finishCh = make(chan struct{})
		}
		ch := f.finishCh
		got := len(f.finals)
		f.mu.Unlock()
		select {
		case <-ch:
		case <-deadline:
			t.Fatalf("recorder.Finish called %d times after 5s; want %d", got, n)
		}
	}
}

func setupArchiveAgent(t *testing.T, agentID string,
	onScan func(*v2pb.FileScanRequest, io.ReadWriteCloser),
	onArchive func(*v2pb.FileArchiveRequest, io.ReadWriteCloser),
) *archiveTestAgent {
	t.Helper()
	fixture := newAgentRouteFixture(t, agentID)

	svc := core.NewAgentLinkService()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			return
		}
		serverCh <- s
	}()
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	peer := <-serverCh
	svc.Register(agentID, agentSess)

	go func() {
		for {
			hdr, stream, err := peer.Accept()
			if err != nil {
				return
			}
			switch hdr.Type {
			case v2pb.StreamType_STREAM_TYPE_FILE_SCAN:
				if onScan == nil {
					_ = stream.Close()
					continue
				}
				var req v2pb.FileScanRequest
				_ = proto.Unmarshal(hdr.Metadata, &req)
				go onScan(&req, stream)
			case v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE:
				if onArchive == nil {
					_ = stream.Close()
					continue
				}
				var req v2pb.FileArchiveRequest
				_ = proto.Unmarshal(hdr.Metadata, &req)
				go onArchive(&req, stream)
			default:
				_ = stream.Close()
			}
		}
	}()

	t.Cleanup(func() {
		agentSess.Close()
		peer.Close()
	})

	return &archiveTestAgent{
		svc:      svc,
		peer:     peer,
		fixture:  fixture,
		cancels:  NewTransferCancelRegistry(),
		recorder: &FakeTransferRecorder{},
	}
}

func (a *archiveTestAgent) registerArchiveRoutes(r *gin.Engine) {
	deps := FileArchiveDeps{
		Service:     a.svc,
		RBAC:        a.fixture.RBAC,
		Recorder:    a.recorder,
		Broadcaster: nil,
		Cancels:     a.cancels,
		IDGenerator: func() string { return "ft-test-1" },
	}
	RegisterV2FileArchiveRoutes(r, deps)
}

func (a *archiveTestAgent) authedPost(t *testing.T, srvURL, suffix string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, err := http.NewRequest(http.MethodPost, srvURL+a.fixture.URL(suffix), &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	return resp
}

// Scan endpoint round-trips and returns counts.
func TestFileV2_ScanHappy(t *testing.T) {
	a := setupArchiveAgent(t, "agent-scan",
		func(req *v2pb.FileScanRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileScanResponse{
				FileCount:  3,
				DirCount:   2,
				TotalBytes: 9001,
			})
		},
		nil,
	)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp := a.authedPost(t, srv.URL, "/fs/scan", map[string]any{
		"paths": []string{"/etc"},
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d; want 200; body=%s", resp.StatusCode, b)
	}
	var got struct {
		FileCount  int64 `json:"file_count"`
		DirCount   int64 `json:"dir_count"`
		TotalBytes int64 `json:"total_bytes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.FileCount != 3 || got.DirCount != 2 || got.TotalBytes != 9001 {
		t.Errorf("got %+v", got)
	}
}

// Archive endpoint streams agent-produced bytes back to the client
// AND records a file_transfers row.
func TestFileV2_ArchiveHappy(t *testing.T) {
	// Build a tiny tar payload so we can verify it round-trips
	// through the server.
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	hdr := &tar.Header{Name: "x.txt", Size: 5, Mode: 0o644}
	_ = tw.WriteHeader(hdr)
	_, _ = tw.Write([]byte("hello"))
	_ = tw.Close()
	want := tarBuf.Bytes()

	a := setupArchiveAgent(t, "agent-arch",
		func(req *v2pb.FileScanRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileScanResponse{
				FileCount: 1, TotalBytes: int64(len(want)),
			})
		},
		func(req *v2pb.FileArchiveRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileArchiveResponse{})
			// Send in two chunks to exercise the loop. tar with no
			// gzip → wire bytes equal source bytes, so we stamp
			// SourceBytesSoFar with the running wire count.
			mid := len(want) / 2
			_ = link.WriteFrame(stream, &v2pb.FileChunk{
				Data:             want[:mid],
				SourceBytesSoFar: int64(mid),
			})
			_ = link.WriteFrame(stream, &v2pb.FileChunk{
				Data:             want[mid:],
				Eof:              true,
				SourceBytesSoFar: int64(len(want)),
			})
		},
	)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp := a.authedPost(t, srv.URL, "/fs/archive", map[string]any{
		"paths":  []string{"/etc"},
		"format": "tar",
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d; want 200; body=%s", resp.StatusCode, b)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("body mismatch: got %d bytes, want %d", len(got), len(want))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/x-tar") {
		t.Errorf("Content-Type = %q; want application/x-tar", ct)
	}
	if disp := resp.Header.Get("Content-Disposition"); !strings.Contains(disp, ".tar") {
		t.Errorf("Content-Disposition = %q; want filename ending .tar", disp)
	}
	if id := resp.Header.Get("X-Transfer-Id"); id != "ft-test-1" {
		t.Errorf("X-Transfer-Id = %q; want ft-test-1", id)
	}
	// X-Total-Bytes carries the *source* total from the pre-scan
	// (uncompressed). Comparable to FileChunk.source_bytes_so_far
	// the agent stamps on every chunk, so the UI can render a real
	// percentage even for tar.gz / zip downloads.
	if total := resp.Header.Get("X-Total-Bytes"); total != fmt.Sprintf("%d", len(want)) {
		t.Errorf("X-Total-Bytes = %q; want %d", total, len(want))
	}

	// Verify recorder calls happened: 1 Create, ≥1 progress, 1 Finish.
	if len(a.recorder.created) != 1 {
		t.Fatalf("recorder.Create called %d times; want 1", len(a.recorder.created))
	}
	if a.recorder.created[0].Status != storage.TransferStatusRunning {
		t.Errorf("created status = %q; want running", a.recorder.created[0].Status)
	}
	if a.recorder.created[0].TotalBytes != int64(len(want)) {
		t.Errorf("created total_bytes = %d; want %d (from pre-scan)",
			a.recorder.created[0].TotalBytes, len(want))
	}
	if len(a.recorder.finals) != 1 {
		t.Fatalf("recorder.Finish called %d times; want 1", len(a.recorder.finals))
	}
	if a.recorder.finals[0].Status != storage.TransferStatusDone {
		t.Errorf("final status = %q; want done", a.recorder.finals[0].Status)
	}
	// Source bytes (logical progress) — comes from the agent's
	// SourceBytesSoFar stamp on the final chunk.
	if a.recorder.finals[0].Bytes != int64(len(want)) {
		t.Errorf("final source bytes = %d; want %d", a.recorder.finals[0].Bytes, len(want))
	}
	// Wire bytes (HTTP body bytes). For uncompressed tar this
	// equals the source total — the assertion still pins the
	// double-counter contract for when gzip / zip diverge.
	if a.recorder.finals[0].Wire != int64(len(want)) {
		t.Errorf("final wire bytes = %d; want %d", a.recorder.finals[0].Wire, len(want))
	}
}

// What the agent could not read is in the transfer, and the total is that of
// the rest.
func TestFileV2_ArchiveIncomplete(t *testing.T) {
	const missing = "incomplete: /etc/shadow: permission denied"
	a := setupArchiveAgent(t, "agent-arch-part",
		func(_ *v2pb.FileScanRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileScanResponse{FileCount: 1, TotalBytes: 4, Error: missing})
		},
		func(_ *v2pb.FileArchiveRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileArchiveResponse{})
			_ = link.WriteFrame(stream, &v2pb.FileChunk{Data: []byte("tar!")})
			_ = link.WriteFrame(stream, &v2pb.FileChunk{Eof: true, Incomplete: missing})
		},
	)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp := a.authedPost(t, srv.URL, "/fs/archive", map[string]any{"paths": []string{"/etc"}, "format": "tar"})
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil || string(got) != "tar!" {
		t.Fatalf("body = %q, %v", got, err)
	}
	if total := resp.Header.Get("X-Total-Bytes"); total != "4" {
		t.Errorf("X-Total-Bytes = %q, want 4", total)
	}
	if len(a.recorder.finals) != 1 || a.recorder.finals[0].Status != storage.TransferStatusDone || a.recorder.finals[0].Error != missing {
		t.Errorf("finals = %+v", a.recorder.finals)
	}
}

// Agent error during archive build → final transfer status=failed.
func TestFileV2_ArchiveAgentError(t *testing.T) {
	a := setupArchiveAgent(t, "agent-arch-err",
		func(req *v2pb.FileScanRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileScanResponse{
				FileCount: 0, TotalBytes: 0,
			})
		},
		func(req *v2pb.FileArchiveRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileArchiveResponse{Error: "permission denied"})
		},
	)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp := a.authedPost(t, srv.URL, "/fs/archive", map[string]any{
		"paths":  []string{"/root/secret"},
		"format": "tar",
	})
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("expected non-200 on agent error")
	}
	if len(a.recorder.finals) != 1 ||
		a.recorder.finals[0].Status != storage.TransferStatusFailed {
		t.Fatalf("finals = %+v", a.recorder.finals)
	}
}

// Cancellation: the cancel registry's Cancel(transferID) closes the
// in-flight HTTP request and finalizes the transfer as canceled.
func TestFileV2_ArchiveCancel(t *testing.T) {
	dataReady := make(chan struct{})
	a := setupArchiveAgent(t, "agent-cancel",
		func(req *v2pb.FileScanRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileScanResponse{
				FileCount: 1, TotalBytes: 1024 * 1024,
			})
		},
		func(req *v2pb.FileArchiveRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileArchiveResponse{})
			data := bytes.Repeat([]byte("X"), 4096)
			// Send chunks until WriteFrame errors (server tore the
			// stream down) or the agent runs out of data.
			for i := 0; i < 500; i++ {
				if err := link.WriteFrame(stream, &v2pb.FileChunk{Data: data}); err != nil {
					return
				}
				if i == 0 {
					close(dataReady)
				}
				time.Sleep(10 * time.Millisecond)
			}
			_ = link.WriteFrame(stream, &v2pb.FileChunk{Eof: true})
		},
	)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	respCh := make(chan struct{})
	go func() {
		defer close(respCh)
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(map[string]any{
			"paths": []string{"/big"}, "format": "tar",
		})
		req, _ := http.NewRequest(http.MethodPost,
			srv.URL+a.fixture.URL("/fs/archive"), &buf)
		req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	// Wait for the agent to start writing data so we know the
	// transfer was registered in the cancel registry.
	select {
	case <-dataReady:
	case <-time.After(3 * time.Second):
		t.Fatal("agent did not start writing data")
	}
	if !a.cancels.Cancel("ft-test-1") {
		t.Fatal("Cancel returned false; transfer not registered")
	}

	select {
	case <-respCh:
	case <-time.After(5 * time.Second):
		t.Fatal("HTTP response did not return after cancellation")
	}
	// Final status should be canceled.
	a.recorder.mu.Lock()
	finals := append([]TransferFinalUpdate(nil), a.recorder.finals...)
	a.recorder.mu.Unlock()
	if len(finals) != 1 || finals[0].Status != storage.TransferStatusCanceled {
		t.Fatalf("finals = %+v; want one canceled entry", finals)
	}
}

// TestFileV2_DownloadTracked covers the contract that single-file
// downloads (GET /fs/read) flow through the same file_transfers
// recorder the archive download path uses, so the global transfers
// drawer surfaces them too. The download response stays
// byte-identical to the un-tracked legacy path; the tracking only
// adds a file_transfers row + an X-Transfer-Id response header.
func TestFileV2_DownloadTracked(t *testing.T) {
	want := bytes.Repeat([]byte("ZQ"), 600) // 1200 bytes
	a := setupArchiveAgentWithRead(t, "agent-dl-tracked", want)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet,
		srv.URL+a.fixture.URL("/fs/read?path=/whatever"), nil)
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d; want 200; body=%s", resp.StatusCode, b)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("body mismatch: got %d bytes, want %d", len(got), len(want))
	}
	if id := resp.Header.Get("X-Transfer-Id"); id != "ft-test-1" {
		t.Errorf("X-Transfer-Id = %q; want ft-test-1", id)
	}

	// /fs/read sets Content-Length, so the body can hit EOF before the
	// handler has recorded the final status.
	finals := a.recorder.waitFinals(t, 1)
	a.recorder.mu.Lock()
	created := append([]*storage.FileTransfer(nil), a.recorder.created...)
	a.recorder.mu.Unlock()

	if len(created) != 1 {
		t.Fatalf("recorder.Create called %d times; want 1", len(created))
	}
	if created[0].Direction != storage.TransferDirectionDownload ||
		created[0].Kind != storage.TransferKindFile {
		t.Errorf("created = %+v; want download/file", created[0])
	}
	if created[0].TotalBytes != int64(len(want)) {
		t.Errorf("total_bytes = %d; want %d", created[0].TotalBytes, len(want))
	}
	if len(finals) != 1 || finals[0].Status != storage.TransferStatusDone {
		t.Fatalf("finals = %+v; want one done entry", finals)
	}
	if finals[0].Bytes != int64(len(want)) {
		t.Errorf("final bytes = %d; want %d", finals[0].Bytes, len(want))
	}
}

// TestFileV2_ArchiveStoresRealHostID is the matching pin for the
// archive download path: the file_transfers row must record the
// host UUID, not the agent id, so the global drawer + /transfers
// nav route can resolve back to the host's primary alias.
func TestFileV2_ArchiveStoresRealHostID(t *testing.T) {
	a := setupArchiveAgent(t, "agent-arch-host-id",
		func(_ *v2pb.FileScanRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileScanResponse{FileCount: 1, TotalBytes: 5})
		},
		func(_ *v2pb.FileArchiveRequest, stream io.ReadWriteCloser) {
			defer stream.Close()
			_ = link.WriteFrame(stream, &v2pb.FileArchiveResponse{})
			_ = link.WriteFrame(stream, &v2pb.FileChunk{Data: []byte("hello"), Eof: true})
		},
	)
	hostID := a.fixture.HostID(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp := a.authedPost(t, srv.URL, "/fs/archive", map[string]any{
		"paths":  []string{"/etc"},
		"format": "tar.gz",
	})
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)

	a.recorder.mu.Lock()
	created := append([]*storage.FileTransfer(nil), a.recorder.created...)
	a.recorder.mu.Unlock()
	if len(created) != 1 {
		t.Fatalf("created = %d; want 1", len(created))
	}
	if created[0].HostID != hostID {
		t.Errorf("host_id = %q; want %q", created[0].HostID, hostID)
	}
}

// TestFileV2_DownloadStoresRealHostID pins the F bug fix: the
// file_transfers.host_id column must hold the host UUID, not the
// agent_id. Before the fix the same column lied — it stored the
// agent identifier, which broke per-host filtering.
func TestFileV2_DownloadStoresRealHostID(t *testing.T) {
	want := []byte("contents")
	a := setupArchiveAgentWithRead(t, "agent-host-id", want)
	hostID := a.fixture.HostID(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet,
		srv.URL+a.fixture.URL("/fs/read?path=/x"), nil)
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)

	a.recorder.mu.Lock()
	created := append([]*storage.FileTransfer(nil), a.recorder.created...)
	a.recorder.mu.Unlock()
	if len(created) != 1 {
		t.Fatalf("created = %d; want 1", len(created))
	}
	if created[0].HostID != hostID || hostID == a.fixture.AgentID {
		t.Errorf("host_id = %q; want %q (the host UUID, not the agent id)",
			created[0].HostID, hostID)
	}
}

// setupArchiveAgentWithRead is a thin variant of setupArchiveAgent
// that wires a STREAM_TYPE_FILE_READ handler too, so the tracked
// /fs/read route has an agent to talk to. Returns the same
// archiveTestAgent the existing scan/archive tests use so it can
// share registerArchiveRoutes + recorder assertions.
func setupArchiveAgentWithRead(t *testing.T, agentID string, body []byte) *archiveTestAgent {
	t.Helper()
	fixture := newAgentRouteFixture(t, agentID)

	svc := core.NewAgentLinkService()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			return
		}
		serverCh <- s
	}()
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	peer := <-serverCh
	svc.Register(agentID, agentSess)

	go func() {
		for {
			hdr, stream, err := peer.Accept()
			if err != nil {
				return
			}
			switch hdr.Type {
			case v2pb.StreamType_STREAM_TYPE_FILE_READ:
				go func(s io.ReadWriteCloser) {
					defer s.Close()
					_ = link.WriteFrame(s, &v2pb.FileReadResponse{
						Size: int64(len(body)), Mode: 0o644,
					})
					_ = link.WriteFrame(s, &v2pb.FileChunk{Data: body, Eof: true})
				}(stream)
			default:
				_ = stream.Close()
			}
		}
	}()

	t.Cleanup(func() {
		agentSess.Close()
		peer.Close()
	})
	return &archiveTestAgent{
		svc:      svc,
		peer:     peer,
		fixture:  fixture,
		cancels:  NewTransferCancelRegistry(),
		recorder: &FakeTransferRecorder{},
	}
}

// A cancel that comes while the agent's stream opens is a cancel, not a
// failure.
func TestFileV2_CancelWhileOpening(t *testing.T) {
	a := setupArchiveAgent(t, "agent-cancel-open", nil, func(_ *v2pb.FileArchiveRequest, stream io.ReadWriteCloser) {
		_ = stream.Close()
	})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	ctx, cancel := context.WithCancel(context.Background())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	a.recorder.onCreate = cancel // the row is there, the stream is not
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()
	resp := a.authedPost(t, srv.URL, "/fs/archive", map[string]any{"paths": []string{"/d"}, "format": "tar"})
	_ = resp.Body.Close()
	if f := a.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusCanceled {
		t.Errorf("finals = %+v; want one canceled entry", f)
	}
}
