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
	"github.com/klauspost/compress/zstd"
	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestMain hashes passwords at bcrypt's minimum cost (internal/user tests
// the real one), sets the log, removes the MinIO and PostgreSQL containers the S3 and
// multi-replica tests may have started, and fails when an answer was not as
// the API description says.
func TestMain(m *testing.M) {
	user.PasswordHashCost = bcrypt.MinCost
	setTestLog()
	answers := checkAnswers()
	code := m.Run()
	answers.report()
	if len(answers.faults) > 0 {
		code = 1
	}
	objstoretest.Cleanup()
	pgtest.Cleanup()
	os.Exit(code)
}

const (
	testCastShown = "{\"version\":2,\"width\":80,\"height\":24}\n[0.1, \"o\", \"hello\"]\n"
	testCast      = testCastShown + "[0.2, \"i\", \"typed\"]\n"
)

// recordingsServer serves the recording routes over a recording
// stored in store, plain or packed, and returns the server and an
// admin's session token.
func recordingsServer(t *testing.T, store objstore.Store, presign time.Duration, packed bool) (*httptest.Server, string) {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	admin := &user.User{ID: "u1", Username: "admin", PasswordHash: "h", Role: user.RoleAdmin}
	if err := db.Users().Create(ctx, admin); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"p1", "other"} {
		if err := db.Projects().Create(ctx, &storage.Project{ID: pid, Name: pid, Slug: pid, CreatedBy: "u1"}); err != nil {
			t.Fatal(err)
		}
	}
	// r1 has its cast in the store, gone's was removed.
	for _, id := range []string{"r1", "gone"} {
		if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
			ID: id, ProjectID: "p1", HostID: "h1", Cols: 80, Rows: 24, FilePath: id + ".cast",
			Status: storage.RecordingStatusCompleted, StartedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := objstore.PutBytes(ctx, store, "recordings/r1.cast", []byte(testCast), objstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	mgr := recording.NewWithStore(db, store, "recordings/", t.TempDir(), true)
	if packed {
		if err := mgr.Pack(ctx, "r1"); err != nil {
			t.Fatal(err)
		}
	}
	h := NewRecordingsHandler(mgr).WithPresignedDownloads(presign)
	gin.SetMode(gin.TestMode)
	e := gin.New()
	RegisterV1RecordingRoutes(e, h, NewRBAC(db, NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second))))
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	return srv, mintSessionForTest(t, db, admin)
}

// recordingURL is the route of project pid's recording id, plus sfx.
func recordingURL(srv *httptest.Server, pid, id, sfx string) string {
	return srv.URL + "/api/v1/projects/" + pid + "/recordings/" + id + sfx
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

func testRecordingDownloads(t *testing.T, store objstore.Store, packed bool) {
	srv, tok := recordingsServer(t, store, 0, packed)
	stored := "recordings/r1.cast"
	if packed {
		stored += ".zst"
	}
	auth := map[string]string{"Authorization": "Bearer " + tok}
	resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/cast"), auth)
	if resp.StatusCode != http.StatusOK || body != testCastShown {
		t.Fatalf("cast = %d %q", resp.StatusCode, body)
	}
	// A range is of the file without the input, so it is not given.
	if resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/cast"),
		map[string]string{"Authorization": "Bearer " + tok, "Range": "bytes=5-11"}); resp.StatusCode != http.StatusOK || body != testCastShown {
		t.Errorf("cast with a range = %d %q", resp.StatusCode, body)
	}
	if resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/cast_with_input"), auth); resp.StatusCode != http.StatusOK ||
		body != testCast || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("cast with input = %d %q, %q", resp.StatusCode, body, resp.Header.Get("Cache-Control"))
	}
	// The list says whether new sessions are recorded and for how
	// long recordings are kept.
	if resp, body := fetch(t, http.MethodGet, srv.URL+"/api/v1/projects/p1/recordings", auth); resp.StatusCode != http.StatusOK ||
		!strings.Contains(body, `"recording_enabled":true`) || !strings.Contains(body, `"retention_days":0`) {
		t.Errorf("list = %d %s", resp.StatusCode, body)
	}
	resp, body = fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/cast_with_input"),
		map[string]string{"Authorization": "Bearer " + tok, "Range": "bytes=5-11"})
	if resp.StatusCode != http.StatusPartialContent || body != testCast[5:12] ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("ranged download = %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Disposition"))
	}
	if resp, _ := fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/download_url"), auth); resp.StatusCode != http.StatusNotFound {
		t.Errorf("download_url with presigning off = %d, want 404", resp.StatusCode)
	}
	if resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "gone", "/cast"), auth); resp.StatusCode != http.StatusGone ||
		!isAnswer(resp.StatusCode, body, "recording file removed") {
		t.Errorf("removed cast = %d %s", resp.StatusCode, body)
	}
	// A recording is reached only through its own project.
	if resp, body := fetch(t, http.MethodGet, recordingURL(srv, "other", "r1", "/cast"), auth); resp.StatusCode != http.StatusNotFound ||
		!isAnswer(resp.StatusCode, body, "recording not found") {
		t.Errorf("cross-project cast = %d %s", resp.StatusCode, body)
	}
	if resp, _ := fetch(t, http.MethodDelete, recordingURL(srv, "other", "r1", ""), auth); resp.StatusCode != http.StatusNotFound {
		t.Errorf("cross-project delete = %d", resp.StatusCode)
	}
	if _, err := store.Stat(context.Background(), stored); err != nil {
		t.Fatalf("cross-project delete removed the cast: %v", err)
	}
	if resp, _ := fetch(t, http.MethodDelete, recordingURL(srv, "p1", "r1", ""), auth); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	if _, err := store.Stat(context.Background(), stored); err == nil {
		t.Error("delete left the cast in the store")
	}
}

func TestRecordingDownloadsLocal(t *testing.T) {
	for _, packed := range []bool{false, true} {
		l, err := objstore.NewLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		testRecordingDownloads(t, objstore.Instrument(l), packed)
	}
}

func TestRecordingDownloadsS3(t *testing.T) {
	testRecordingDownloads(t, objstore.Instrument(objstoretest.S3(t)), false)
	testRecordingDownloads(t, objstore.Instrument(objstoretest.S3(t)), true)
}

func TestRecordingPresignedDownloadURL(t *testing.T) {
	srv, tok := recordingsServer(t, objstore.Instrument(objstoretest.S3(t)), 5*time.Minute, false)
	resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/download_url"), map[string]string{"Authorization": "Bearer " + tok})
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

// The link to a packed recording gives the cast too, to who unpacks it.
func TestRecordingPresignedDownloadURLOfAPackedFile(t *testing.T) {
	srv, tok := recordingsServer(t, objstore.Instrument(objstoretest.S3(t)), 5*time.Minute, true)
	ask := func(accepts string) (int, downloadURLResponse) {
		resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/download_url"),
			map[string]string{"Authorization": "Bearer " + tok, "Accept-Encoding": accepts})
		var out downloadURLResponse
		_ = json.Unmarshal([]byte(body), &out)
		return resp.StatusCode, out
	}
	if status, _ := ask("gzip"); status != http.StatusNotFound {
		t.Errorf("without zstd = %d, want 404", status)
	}
	status, out := ask("gzip, deflate, br, zstd")
	if status != http.StatusOK {
		t.Fatalf("with zstd = %d", status)
	}
	resp, packed := fetch(t, http.MethodGet, out.URL, nil)
	unpack, err := zstd.NewReader(strings.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	defer unpack.Close()
	if cast, err := io.ReadAll(unpack); err != nil || string(cast) != testCast || resp.Header.Get("Content-Encoding") != "zstd" ||
		!strings.Contains(resp.Header.Get("Content-Disposition"), "recording-r1.cast\"") {
		t.Errorf("presigned GET = %q, %v, %v", cast, err, resp.Header)
	}
}

// presigningLocal is a local store that says it can presign.
type presigningLocal struct{ *objstore.Local }

func (presigningLocal) PresignGet(_ context.Context, key string, _ time.Duration, _ objstore.SentAs) (string, error) {
	return "https://bucket.example.com/" + key, nil
}

func TestRecordingDownloadURLOfRemovedFile(t *testing.T) {
	l, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv, tok := recordingsServer(t, presigningLocal{l}, 5*time.Minute, false)
	auth := map[string]string{"Authorization": "Bearer " + tok}
	if resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "r1", "/download_url"), auth); resp.StatusCode != http.StatusOK {
		t.Errorf("download_url = %d %s", resp.StatusCode, body)
	}
	if resp, body := fetch(t, http.MethodGet, recordingURL(srv, "p1", "gone", "/download_url"), auth); resp.StatusCode != http.StatusGone ||
		!isAnswer(resp.StatusCode, body, "recording file removed") {
		t.Errorf("download_url of a removed file = %d %s, want 410", resp.StatusCode, body)
	}
}
