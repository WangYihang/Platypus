package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestMain removes the MinIO and PostgreSQL containers the S3 and
// multi-replica tests may have started.
func TestMain(m *testing.M) {
	code := m.Run()
	objstoretest.Cleanup()
	pgtest.Cleanup()
	os.Exit(code)
}

const testCast = "{\"version\":2,\"width\":80,\"height\":24}\n[0.1, \"o\", \"hello\"]\n"

// recordingsServer serves the recording routes (without RBAC) over a
// recording stored in store.
func recordingsServer(t *testing.T, store objstore.Store, presign time.Duration) *httptest.Server {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.Users().Create(ctx, &user.User{ID: "u1", Username: "admin", PasswordHash: "h", Role: user.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p1", Name: "P", Slug: "p", CreatedBy: "u1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID: "r1", ProjectID: "p1", HostID: "h1", Cols: 80, Rows: 24, FilePath: "r1.cast",
		Status: storage.RecordingStatusCompleted, StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := objstore.PutBytes(ctx, store, "recordings/r1.cast", []byte(testCast), objstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	mgr := recording.NewWithStore(db, store, "recordings/", t.TempDir(), true)
	h := NewRecordingsHandler(db, mgr).WithPresignedDownloads(presign)
	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.GET("/p/:pid/r/:id/cast", h.Download)
	e.GET("/p/:pid/r/:id/download_url", h.DownloadURL)
	e.DELETE("/p/:pid/r/:id", h.Delete)
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	return srv
}

func fetch(t *testing.T, method, url string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, string(b)
}

func testRecordingDownloads(t *testing.T, store objstore.Store) {
	srv := recordingsServer(t, store, 0)
	resp, body := fetch(t, http.MethodGet, srv.URL+"/p/p1/r/r1/cast", nil)
	if resp.StatusCode != http.StatusOK || body != testCast {
		t.Fatalf("cast = %d %q", resp.StatusCode, body)
	}
	resp, body = fetch(t, http.MethodGet, srv.URL+"/p/p1/r/r1/cast?download=1", map[string]string{"Range": "bytes=5-11"})
	if resp.StatusCode != http.StatusPartialContent || body != testCast[5:12] ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("ranged download = %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Disposition"))
	}
	if resp, _ := fetch(t, http.MethodGet, srv.URL+"/p/p1/r/r1/download_url", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("download_url with presigning off = %d, want 404", resp.StatusCode)
	}
	if resp, _ := fetch(t, http.MethodGet, srv.URL+"/p/other/r/r1/cast", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("cross-project cast = %d", resp.StatusCode)
	}
	if resp, _ := fetch(t, http.MethodDelete, srv.URL+"/p/p1/r/r1", nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	if _, err := store.Stat(context.Background(), "recordings/r1.cast"); err == nil {
		t.Error("delete left the cast in the store")
	}
}

func TestRecordingDownloadsLocal(t *testing.T) {
	l, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testRecordingDownloads(t, objstore.Instrument(l))
}

func TestRecordingDownloadsS3(t *testing.T) {
	testRecordingDownloads(t, objstore.Instrument(objstoretest.S3(t)))
}

func TestRecordingPresignedDownloadURL(t *testing.T) {
	srv := recordingsServer(t, objstore.Instrument(objstoretest.S3(t)), 5*time.Minute)
	resp, body := fetch(t, http.MethodGet, srv.URL+"/p/p1/r/r1/download_url", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download_url = %d %s", resp.StatusCode, body)
	}
	var out downloadURLResponse
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.URL == "" {
		t.Fatalf("body %q: %v", body, err)
	}
	// The URL works without any server credentials.
	resp, cast := fetch(t, http.MethodGet, out.URL, nil)
	if resp.StatusCode != http.StatusOK || cast != testCast ||
		!strings.Contains(resp.Header.Get("Content-Disposition"), "recording-r1.cast") {
		t.Fatalf("presigned GET = %d %q %q", resp.StatusCode, cast, resp.Header.Get("Content-Disposition"))
	}
}
