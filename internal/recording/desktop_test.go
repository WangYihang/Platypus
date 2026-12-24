package recording

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/objstore"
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

func TestDesktopRecording(t *testing.T) {
	ctx := context.Background()
	db := seedProject(t)
	dir, spool := t.TempDir(), t.TempDir()
	store, err := objstore.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewWithStore(db, store, "recordings/", spool, true)
	begin := func(m *Manager) *DesktopSession {
		t.Helper()
		s, err := m.BeginDesktop(ctx, BeginInput{ProjectID: "p1", HostID: "h1", UserID: "u1", Shell: "vnc:5900", Cols: 800, Rows: 600})
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(s.Picture(true, []byte("picture")), s.Pointer(1, 2, 1), s.Key(true, 'x', "x")); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := begin(m)
	s.Finish("")
	m.Wait(ctx)

	rec, err := db.TerminalRecordings().Get(ctx, s.ID)
	if err != nil || rec.Status != storage.RecordingStatusCompleted || rec.Kind != storage.RecordingOfDesktop || rec.Cols != 800 {
		t.Fatalf("%+v, %v", rec, err)
	}
	pictures, info, err := m.OpenDesktop(ctx, rec)
	if got := read(t, pictures, err); !strings.HasPrefix(got, `{"version":1,"protocol":"rfb","width":800,"height":600}`+"\n") {
		t.Errorf("pictures: %q", got)
	}
	input, err := m.OpenDesktopInput(ctx, rec)
	all := read(t, input, err)
	if !strings.Contains(all, `"down",120,"x"`) || rec.SizeBytes != info.Size+int64(len(all)) {
		t.Errorf("input %q, size %d", all, rec.SizeBytes)
	}
	pointer, err := m.OpenDesktopPointer(ctx, rec)
	if got := read(t, pointer, err); !strings.Contains(got, `"buttons",1,2,1`) || strings.Contains(got, "down") {
		t.Errorf("pointer %q", got)
	}

	// What a crash left goes into the store at the next start.
	crashed := begin(m)
	if _, err := crashed.Close(); err != nil {
		t.Fatal(err)
	}
	cut, err := os.ReadFile(crashed.pictures)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(crashed.pictures, cut[:len(cut)-1], 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := NewWithStore(db, store, "recordings/", spool, true).RecoverSpool(); n != 2 || err != nil {
		t.Errorf("recovered %d files, %v", n, err)
	}
	crashedRow, err := db.TerminalRecordings().Get(ctx, crashed.ID)
	if err != nil {
		t.Fatal(err)
	}
	pictures, _, err = m.OpenDesktop(ctx, crashedRow)
	if got := read(t, pictures, err); !strings.Contains(got, "PDRX") {
		t.Errorf("recovered without an index: %q", got)
	}

	for _, r := range []*storage.TerminalRecording{rec, crashedRow} {
		if err := m.DeleteFile(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if left := filesIn(t, dir); len(left) > 0 {
		t.Errorf("left after the recordings were deleted: %v", left)
	}
	if left := filesIn(t, spool); len(left) > 0 {
		t.Errorf("left in the spool: %v", left)
	}

	off := NewWithStore(db, store, "recordings/", spool, false)
	if _, err := off.BeginDesktop(ctx, BeginInput{ProjectID: "p1", HostID: "h1"}); !errors.Is(err, ErrOff) {
		t.Errorf("recording is off: %v", err)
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
