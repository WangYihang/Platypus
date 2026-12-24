package recording

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestMain(m *testing.M) { objstoretest.Main(m) }

func seedProject(t *testing.T) *storage.DB {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.Users().Create(ctx, &user.User{ID: "u1", Username: "admin", PasswordHash: "hash", Role: user.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p1", Name: "P", Slug: "p", CreatedBy: "u1"}); err != nil {
		t.Fatal(err)
	}
	return db
}

// testStoreLifecycle records a session against store and checks the
// cast lands at recordings/<id>.cast, plays back, and is deleted.
func testStoreLifecycle(t *testing.T, store objstore.Store) {
	ctx := context.Background()
	db := seedProject(t)
	spool := t.TempDir()
	m := NewWithStore(db, store, "recordings/", spool, true)
	sess, err := m.Begin(ctx, BeginInput{ProjectID: "p1", HostID: "h1", UserID: "u1", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	sess.WriteOutput([]byte("hello\r\n"))
	sess.Finish(ctx, "")

	if _, err := os.Stat(sess.SpoolPath()); !os.IsNotExist(err) {
		t.Errorf("spool file left behind: %v", err)
	}
	rec, err := db.TerminalRecordings().Get(ctx, sess.ID())
	if err != nil || rec.Status != storage.RecordingStatusCompleted {
		t.Fatalf("row = %+v, %v", rec, err)
	}
	info, err := store.Stat(ctx, "recordings/"+sess.ID()+".cast")
	if err != nil || info.Size != rec.SizeBytes {
		t.Fatalf("stored cast = %+v, %v; row size %d", info, err, rec.SizeBytes)
	}
	r, err := m.Open(ctx, rec)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if !strings.Contains(string(b), `"o", "hello\r\n"`) {
		t.Fatalf("cast = %q", b)
	}
	if err := m.DeleteFile(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Stat(ctx, "recordings/"+sess.ID()+".cast"); !errors.Is(err, objstore.ErrNotExist) {
		t.Fatalf("cast not deleted: %v", err)
	}
}

func TestRecordingLocalStore(t *testing.T) {
	l, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testStoreLifecycle(t, l)
}

func TestRecordingS3Store(t *testing.T) { testStoreLifecycle(t, objstoretest.S3(t)) }

// failingStore refuses puts while it is down.
type failingStore struct {
	objstore.Store
	down atomic.Bool
}

func (f *failingStore) Put(ctx context.Context, key string, r io.Reader, size int64, o objstore.PutOptions) (objstore.Info, error) {
	if f.down.Load() {
		return objstore.Info{}, errors.New("store down")
	}
	return f.Store.Put(ctx, key, r, size, o)
}

// A failed upload keeps the cast in the spool, retries in the
// background, and RecoverSpool picks up whatever a restart left.
func TestRecordingUploadRetryAndRecover(t *testing.T) {
	old := uploadRetryDelay
	uploadRetryDelay = 10 * time.Millisecond
	t.Cleanup(func() { uploadRetryDelay = old })

	ctx := context.Background()
	db := seedProject(t)
	l, _ := objstore.NewLocal(t.TempDir())
	fs := &failingStore{Store: l}
	fs.down.Store(true)
	spool := t.TempDir()
	m := NewWithStore(db, fs, "recordings/", spool, true)
	sess, err := m.Begin(ctx, BeginInput{ProjectID: "p1", HostID: "h1", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	sess.WriteOutput([]byte("x"))
	sess.Finish(ctx, "")
	if _, err := os.Stat(sess.SpoolPath()); err != nil {
		t.Fatalf("spool file gone after a failed upload: %v", err)
	}
	fs.down.Store(false)
	m.Wait(t.Context())
	if _, err := l.Stat(ctx, "recordings/"+sess.ID()+".cast"); err != nil {
		t.Fatalf("retry did not upload: %v", err)
	}

	// A cast left by a crash.
	if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID: "deadbeef", ProjectID: "p1", HostID: "h1", FilePath: "deadbeef.cast", Status: storage.RecordingStatusFailed, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spool, "deadbeef.cast"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(spool, "notes.txt"), []byte("ignored"), 0o600)
	n, err := m.RecoverSpool()
	if err != nil || n != 1 {
		t.Fatalf("RecoverSpool = %d, %v", n, err)
	}
	if _, err := l.Stat(ctx, "recordings/deadbeef.cast"); err != nil {
		t.Fatalf("recovered cast missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(spool, "deadbeef.cast")); !os.IsNotExist(err) {
		t.Error("recovered cast still spooled")
	}
}

// A terminal that is open when its project is deleted leaves no cast.
func TestRecordingOfADeletedProject(t *testing.T) {
	ctx, db, dir, spool := t.Context(), seedProject(t), t.TempDir(), t.TempDir()
	store, err := objstore.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := NewWithStore(db, store, "recordings/", spool, true).Begin(ctx, BeginInput{ProjectID: "p1", HostID: "h1", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	sess.WriteOutput([]byte("x"))
	if _, err := db.Projects().Delete(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	sess.Finish(ctx, "")
	left, _ := filepath.Glob(filepath.Join(dir, "recordings", "*"))
	spooled, _ := filepath.Glob(filepath.Join(spool, "*"))
	if len(left)+len(spooled) != 0 {
		t.Errorf("left: %v %v", left, spooled)
	}
}

func TestRecordingKeyFromLegacyAbsolutePath(t *testing.T) {
	m := NewWithStore(nil, nil, "recordings/", "", false)
	key, err := m.Key(&storage.TerminalRecording{FilePath: "/var/lib/platypus/recordings/abc.cast"})
	if err != nil || key != "recordings/abc.cast" {
		t.Fatalf("key = %q, %v", key, err)
	}
	if _, err := m.Key(&storage.TerminalRecording{FilePath: "../.."}); err == nil {
		t.Error("escaping file path accepted")
	}
}
