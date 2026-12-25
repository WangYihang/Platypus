package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// resumeEnv serves one file, whose agent stops after limit bytes and then
// breaks off, or waits if hang is set.
type resumeEnv struct {
	*archiveTestAgent
	t       *testing.T
	srv     *httptest.Server
	content []byte
	limit   int64
	hang    chan struct{}
}

func newResumeEnv(t *testing.T, h2 bool) *resumeEnv {
	t.Helper()
	e := &resumeEnv{t: t, content: bytes.Repeat([]byte("0123456789abcde"), 100_000), limit: 2 * readFrame}
	e.archiveTestAgent = readAgent(t, func(_ v2pb.StreamType, req *v2pb.FileReadRequest, s io.ReadWriteCloser) {
		_ = sendFile(s, req, e.content, e.limit)
		if e.hang != nil && req.Offset == 0 {
			<-e.hang
		}
	})
	e.mtime.Store(1_700_000_000_000_000_000)
	e.srv = tlsServer(t, h2, func(r *gin.Engine) {
		RegisterV2FileArchiveRoutes(r, FileArchiveDeps{
			Service: e.svc, RBAC: e.fixture.RBAC, Recorder: NewDBTransferRecorder(e.fixture.DB), Cancels: e.cancels,
		})
		RegisterV1TransferRoutes(r, TransferRoutesDeps{DB: e.fixture.DB, RBAC: e.fixture.RBAC, Cancels: e.cancels})
	})
	return e
}

func (e *resumeEnv) ask(ctx context.Context, path, id, rng string) *http.Response {
	e.t.Helper()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.srv.URL+e.fixture.URL("/fs/read?path="+path), nil)
	req.Header.Set("Authorization", "Bearer "+e.fixture.Token)
	if id != "" {
		req.Header.Set("X-Transfer-Id", id)
	}
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// broken is the ID of a download of /f that broke after limit bytes.
func (e *resumeEnv) broken() string {
	e.t.Helper()
	resp := e.ask(e.t.Context(), "/f", "", "")
	got, err := io.ReadAll(resp.Body)
	if err == nil || !bytes.Equal(got, e.content[:len(got)]) {
		e.t.Fatalf("%d bytes, %v", len(got), err)
	}
	id := resp.Header.Get("X-Transfer-Id")
	e.wait(id, storage.TransferStatusFailed)
	e.limit = 1 << 40
	return id
}

func (e *resumeEnv) wait(id, status string) *storage.FileTransfer {
	e.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		ft, err := e.fixture.DB.FileTransfers().Get(context.Background(), id)
		if err == nil && ft.Status == status {
			return ft
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("transfer = %+v, %v; want it %s", ft, err, status)
		}
	}
}

func (e *resumeEnv) cancel(id string) int {
	e.t.Helper()
	req, _ := http.NewRequestWithContext(e.t.Context(), http.MethodPost,
		e.srv.URL+"/api/v1/projects/"+e.fixture.ProjectID+"/transfers/"+id+"/cancel", nil)
	req.Header.Set("Authorization", "Bearer "+e.fixture.Token)
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestDownloadGoesOn(t *testing.T) {
	e := newResumeEnv(t, true)
	id := e.broken()
	resp := e.ask(t.Context(), "/f", id, "bytes=300000-")
	got, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusPartialContent || !bytes.Equal(got, e.content[300000:]) {
		t.Fatalf("%s: %d bytes, %v", resp.Status, len(got), err)
	}
	if h := resp.Header; h.Get("X-Transfer-Id") != id || h.Get("Content-Range") != "bytes 300000-1499999/1500000" {
		t.Errorf("headers = %v", h)
	}
	ft := e.wait(id, storage.TransferStatusDone)
	if ft.BytesTransferred != int64(len(e.content)) || ft.ErrorMessage != "" || ft.FinishedAt == nil {
		t.Errorf("transfer = %+v", ft)
	}
	if rows, _, err := e.fixture.DB.FileTransfers().List(t.Context(), storage.AllHosts(), storage.FileTransferFilter{}); err != nil || len(rows) != 1 {
		t.Errorf("%d transfers, %v; want one", len(rows), err)
	}
	// The end may be lost although the server sent all of it.
	if again := e.ask(t.Context(), "/f", id, "bytes=1499990-"); again.StatusCode != http.StatusPartialContent {
		t.Errorf("once more: %s", again.Status)
	}
}

func TestDownloadDoesNotGoOn(t *testing.T) {
	for name, c := range map[string]struct {
		change    func(*resumeEnv, string)
		path, rng string
		want      int
		code      string // where the web UI acts on it
	}{
		"another date":    {change: func(e *resumeEnv, _ string) { e.mtime.Add(1e9) }, want: 409, code: "changed_meanwhile"},
		"another size":    {change: func(e *resumeEnv, _ string) { e.content = e.content[1:] }, want: 409, code: "changed_meanwhile"},
		"canceled":        {change: func(e *resumeEnv, id string) { e.cancel(id) }, want: 409, code: "conflict"},
		"another file":    {path: "/g", want: 404},
		"of another user": {change: (*resumeEnv).giveAway, want: 404},
		"an upload": {change: func(e *resumeEnv, id string) {
			e.exec("UPDATE file_transfers SET direction = 'upload' WHERE id = ?", id)
		}, want: 404},
		"from beyond its end": {rng: "bytes=1500000-", want: 416},
		"only a part":         {rng: "bytes=0-9", want: 400},
		"no range":            {rng: "none", want: 400},
	} {
		t.Run(name, func(t *testing.T) {
			e := newResumeEnv(t, true)
			id := e.broken()
			if c.change != nil {
				c.change(e, id)
			}
			path, rng := "/f", "bytes=300000-"
			if c.path != "" {
				path = c.path
			}
			if c.rng != "" {
				rng = c.rng
			}
			resp := e.ask(t.Context(), path, id, rng)
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != c.want || !strings.Contains(string(body), c.code) {
				t.Errorf("%s %s, want %d %s", resp.Status, body, c.want, c.code)
			}
		})
	}
}

func (e *resumeEnv) giveAway(id string) {
	other := seedUserForAPITest(e.t, e.fixture.DB, "somebody", user.RoleAdmin)
	e.exec("UPDATE file_transfers SET user_id = ? WHERE id = ?", other.ID, id)
}

func (e *resumeEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.fixture.DB.ExecContext(e.t.Context(), query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// A client whose connection broke comes back before the server knows of it,
// also when the server waits for that client to read.
func TestDownloadEndsTheEarlierRequest(t *testing.T) {
	for name, h2 := range map[string]bool{"http1": false, "http2": true} {
		t.Run(name, func(t *testing.T) {
			e := newResumeEnv(t, h2)
			e.content, e.limit = make([]byte, 40<<20), 1<<40
			first := e.ask(t.Context(), "/f", "", "") // and does not read it
			id := first.Header.Get("X-Transfer-Id")
			resp := e.ask(t.Context(), "/f", id, "bytes=100-")
			if n, err := io.Copy(io.Discard, resp.Body); err != nil || n != int64(len(e.content))-100 {
				t.Errorf("%s: %d bytes, %v", resp.Status, n, err)
			}
			e.wait(id, storage.TransferStatusDone)
		})
	}
}

// Somebody cancels a download in the list: its client may not go on with it.
func TestDownloadCanceledInTheList(t *testing.T) {
	e := newResumeEnv(t, true)
	e.hang = make(chan struct{})
	t.Cleanup(func() { close(e.hang) })
	resp := e.ask(t.Context(), "/f", "", "")
	id := resp.Header.Get("X-Transfer-Id")
	if status := e.cancel(id); status != http.StatusAccepted {
		t.Fatalf("cancel: %d", status)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Error("a clean end")
	}
	e.wait(id, storage.TransferStatusCanceled)
	if again := e.ask(t.Context(), "/f", id, "bytes=0-"); again.StatusCode != http.StatusConflict {
		t.Errorf("went on: %s", again.Status)
	}
}

// A server that stopped in the middle leaves the row running.
func TestDownloadGoesOnAfterARestart(t *testing.T) {
	e := newResumeEnv(t, true)
	id := e.broken()
	e.exec("UPDATE file_transfers SET status = 'running' WHERE id = ?", id)
	if resp := e.ask(t.Context(), "/f", id, "bytes=5-"); resp.StatusCode != http.StatusPartialContent {
		t.Errorf("%s", resp.Status)
	}
}
