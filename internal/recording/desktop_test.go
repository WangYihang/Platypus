package recording

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/storage"
)

func read(t *testing.T, r io.ReadCloser, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	if err := errors.Join(err, r.Close()); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDesktopRecordingLocal(t *testing.T) {
	local, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testDesktopRecording(t, local)
}

func TestDesktopRecordingS3(t *testing.T) { testDesktopRecording(t, objstoretest.S3(t)) }

func testDesktopRecording(t *testing.T, objects objstore.Store) {
	ctx := context.Background()
	db := seedProject(t)
	spool := t.TempDir()
	store := &failingStore{Store: objects}
	m := NewWithStore(db, store, "recordings/", spool, true)
	begin := func() *DesktopSession {
		t.Helper()
		s, err := m.BeginDesktop(ctx, BeginInput{ProjectID: "p1", HostID: "h1", UserID: "u1", Shell: "vnc:5900", Cols: 800, Rows: 600})
		if err != nil {
			t.Fatal(err)
		}
		s.BeginUpdate([]byte("size"))
		s.Picture([]byte("picture"))
		s.EndUpdate(true)
		s.Pointer(1, 2, 1)
		s.Key(true, 'x', 0, "x")
		return s
	}
	s := begin()
	s.Finish("")
	m.Wait(ctx)

	rec, err := db.TerminalRecordings().Get(ctx, s.ID)
	if err != nil || rec.Status != storage.RecordingStatusCompleted || rec.Kind != storage.RecordingOfDesktop || rec.Cols != 800 {
		t.Fatalf("%+v, %v", rec, err)
	}
	pictures, err := m.OpenDesktop(ctx, rec)
	shown := read(t, pictures, err)
	if !strings.HasPrefix(shown, `{"version":1,"protocol":"rfb","width":800,"height":600}`+"\n") || !strings.Contains(shown, "PDRX") {
		t.Errorf("pictures: %q", shown)
	}
	input, err := m.OpenDesktopInput(ctx, rec)
	all := read(t, input, err)
	if !strings.Contains(all, `"down",120,"x"`) || rec.SizeBytes != int64(len(shown)+len(all)) {
		t.Errorf("input %q, size %d", all, rec.SizeBytes)
	}
	pointer, err := m.OpenDesktopPointer(ctx, rec)
	if got := read(t, pointer, err); !strings.Contains(got, `"buttons",1,2,1`) || strings.Contains(got, "down") {
		t.Errorf("pointer %q", got)
	}

	// The server stops at once; the parts go into the store at the next start.
	crashed := begin()
	atCrash := t.TempDir()
	if err := os.CopyFS(filepath.Join(atCrash, crashed.ID), os.DirFS(crashed.dir)); err != nil {
		t.Fatal(err)
	}
	store.down.Store(true)
	if _, err := crashed.Close(); err != nil {
		t.Fatal(err)
	}
	crashed.parts.Wait()
	store.down.Store(false)
	if _, err := NewWithStore(db, store, "recordings/", atCrash, true).RecoverSpool(); err != nil {
		t.Error(err)
	}
	crashedRow, err := db.TerminalRecordings().Get(ctx, crashed.ID)
	if err != nil {
		t.Fatal(err)
	}
	pictures, err = m.OpenDesktop(ctx, crashedRow)
	if got := read(t, pictures, err); !strings.Contains(got, "PDRX") || crashedRow.SizeBytes != int64(len(got)) {
		t.Errorf("recovered %q, size %d", got, crashedRow.SizeBytes)
	}
	if left := filesIn(t, atCrash); len(left) > 0 {
		t.Errorf("left in the spool: %v", left)
	}

	// What could not be uploaded at the end is there after the next start too.
	if n, err := NewWithStore(db, store, "recordings/", spool, true).RecoverSpool(); n != 2 || err != nil {
		t.Errorf("recovered %d files, %v", n, err)
	}
	for _, r := range []*storage.TerminalRecording{rec, crashedRow} {
		if err := m.DeleteFile(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if left := filesIn(t, spool); len(left) > 0 {
		t.Errorf("left in the spool: %v", left)
	}
	err = objects.List(ctx, "recordings/", func(info objstore.Info) error {
		t.Errorf("left in the store: %s", info.Key)
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

// The end of the input is not in the store: nobody is to take the rest for all of it.
func TestDesktopRecordingWithoutItsEnd(t *testing.T) {
	ctx := context.Background()
	db := seedProject(t)
	objects, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := NewWithStore(db, objects, "recordings/", t.TempDir(), true)
	s, err := m.BeginDesktop(ctx, BeginInput{ProjectID: "p1", HostID: "h1", UserID: "u1", Shell: "vnc:5900", Cols: 8, Rows: 6})
	if err != nil {
		t.Fatal(err)
	}
	for range 70 { // more than a part
		s.Paste([]byte(strings.Repeat("x", 64<<10)))
	}
	s.Key(true, 'z', 0, "z")
	s.Finish("")
	m.Wait(ctx)
	rec, err := db.TerminalRecordings().Get(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, must(m.OpenDesktopInput(ctx, rec)), nil); !strings.Contains(got, `"z"`) {
		t.Fatal("the key is missing already")
	}
	if err := objects.Delete(ctx, "recordings/"+s.ID+"/000002.input"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.OpenDesktopInput(ctx, rec); !errors.Is(err, objstore.ErrNotExist) {
		t.Errorf("given out without its end: %v", err)
	}
}

// Why the desktop ended does not hide that something is missing.
func TestDesktopRecordingSaysWhatIsMissing(t *testing.T) {
	ctx := context.Background()
	db := seedProject(t)
	m := New(db, t.TempDir(), true)
	s, err := m.BeginDesktop(ctx, BeginInput{ProjectID: "p1", HostID: "h1", UserID: "u1", Shell: "vnc:5900", Cols: 8, Rows: 6})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(s.dir, "index")); err != nil { // so that its end fails
		t.Fatal(err)
	}
	s.Finish("the desktop broke")
	m.Wait(ctx)
	rec, err := db.TerminalRecordings().Get(ctx, s.ID)
	if err != nil || !strings.Contains(rec.ErrorMessage, "the desktop broke; the end could not be written") {
		t.Errorf("%+v, %v", rec, err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestJoined(t *testing.T) {
	ctx := context.Background()
	store, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var parts []objstore.Info
	for i, text := range []string{"abc", "", "defg", "h"} {
		info, err := store.Put(ctx, "r/"+strconv.Itoa(i), strings.NewReader(text), int64(len(text)), objstore.PutOptions{})
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, info)
	}
	if err := iotest.TestReader(newJoined(ctx, store, parts), []byte("abcdefgh")); err != nil {
		t.Error(err)
	}
}

func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// The shutdown also waits for a desktop that is just closing, before its handler
// says that the recording ends.
func TestWaitForADesktopThatIsClosing(t *testing.T) {
	ctx := t.Context()
	db := seedProject(t)
	m := New(db, t.TempDir(), true)
	s, err := m.BeginDesktop(ctx, BeginInput{ProjectID: "p1", HostID: "h1", UserID: "u1", Shell: "vnc:5900", Cols: 8, Rows: 6})
	if err != nil {
		t.Fatal(err)
	}
	waited := make(chan struct{})
	go func() {
		m.Wait(ctx)
		close(waited)
	}()
	select {
	case <-waited:
		t.Fatal("not waited for")
	case <-time.After(50 * time.Millisecond):
	}
	s.Finish("")
	<-waited
	if rec, err := db.TerminalRecordings().Get(ctx, s.ID); err != nil || rec.Status != storage.RecordingStatusCompleted {
		t.Errorf("%+v, %v", rec, err)
	}
	if left, err := os.ReadDir(m.spool); err != nil || len(left) > 0 {
		t.Errorf("left in the spool: %v, %v", left, err)
	}
}

// Work may begin while the shutdown begins to wait, and one that failed to begin
// is not waited for.
func TestPendingWhileWaiting(t *testing.T) {
	var p pending
	for range 200 {
		var all sync.WaitGroup
		all.Go(func() { p.run(func() {}) })
		all.Go(func() { _ = p.wait(t.Context()) })
		all.Wait()
	}
	m := New(seedProject(t), t.TempDir(), true)
	if _, err := m.BeginDesktop(t.Context(), BeginInput{ProjectID: "no such project", Cols: 8, Rows: 6}); err == nil {
		t.Fatal("began")
	}
	m.Wait(t.Context())
}
