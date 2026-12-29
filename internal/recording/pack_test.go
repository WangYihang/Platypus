package recording

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/storage"
)

// longCast is a cast of a bit more than two frames, and what it shows.
func longCast() (whole, shown []byte) {
	const header = "{\"version\":2,\"width\":80,\"height\":24}\n"
	whole, shown = []byte(header), []byte(header)
	for i := 0; len(whole) < 2*frameSize+1000; i++ {
		out := fmt.Sprintf("[%d.5, \"o\", \"line %x of a build\\r\\n\"]\n", i, rand.Uint64())
		whole, shown = append(whole, out...), append(shown, out...)
		if i%9 == 0 {
			whole = append(whole, fmt.Sprintf("[%d.6, \"i\", \"typed %d\"]\n", i, i)...)
		}
	}
	return whole, shown
}

// packStore stops at a step of packing, as a server that crashes.
type packStore struct {
	objstore.Store
	put, del error
	damage   bool
}

func (s *packStore) Put(ctx context.Context, key string, r io.Reader, size int64, o objstore.PutOptions) (objstore.Info, error) {
	if s.put != nil {
		return objstore.Info{}, s.put
	}
	return s.Store.Put(ctx, key, r, size, o)
}

func (s *packStore) Get(ctx context.Context, key string, rng *objstore.Range) (io.ReadCloser, objstore.Info, error) {
	r, info, err := s.Store.Get(ctx, key, rng)
	if err == nil && s.damage && isPacked(key) && rng.Offset == 0 {
		b, _ := io.ReadAll(r)
		b[len(b)/2] ^= 1
		r = io.NopCloser(bytes.NewReader(b))
	}
	return r, info, err
}

func (s *packStore) Delete(ctx context.Context, key string) error {
	if s.del != nil {
		return s.del
	}
	return s.Store.Delete(ctx, key)
}

// packing is a store with one recording that ended.
type packing struct {
	*testing.T
	store        *packStore
	m            *Manager
	db           *storage.DB
	whole, shown []byte
}

func newPacking(t *testing.T, store objstore.Store) *packing {
	p := &packing{T: t, store: &packStore{Store: store}, db: seedProjectDB(t)}
	p.whole, p.shown = longCast()
	p.m = NewWithStore(p.db, p.store, "recordings/", t.TempDir(), true)
	p.add("r1", storage.RecordingStatusCompleted, time.Now().Add(-2*time.Hour))
	return p
}

func (p *packing) add(id, status string, ended time.Time) {
	p.Helper()
	if err := objstore.PutBytes(p.Context(), p.store.Store, "recordings/"+id+castFile, p.whole, objstore.PutOptions{}); err != nil {
		p.Fatal(err)
	}
	repo := p.db.TerminalRecordings()
	if err := repo.Create(p.Context(), &storage.TerminalRecording{
		ID: id, ProjectID: "p1", HostID: "h1", FilePath: id + castFile, Status: storage.RecordingStatusRecording, StartedAt: ended,
	}); err != nil {
		p.Fatal(err)
	}
	if status != storage.RecordingStatusRecording {
		if err := repo.Finish(p.Context(), id, status, int64(len(p.whole)), 1, 1, "", ended); err != nil {
			p.Fatal(err)
		}
	}
}

func (p *packing) files() (plain, packed int64) {
	size := func(key string) int64 {
		info, err := p.store.Stat(p.Context(), key)
		if err != nil {
			return -1
		}
		return info.Size
	}
	return size("recordings/r1.cast"), size("recordings/r1.cast.zst")
}

// reads checks that all readers get what they got before the packing.
func (p *packing) reads() {
	p.Helper()
	ctx := p.Context()
	rec, err := p.db.TerminalRecordings().Get(ctx, "r1")
	if err != nil {
		p.Fatal(err)
	}
	shown, err := p.m.Open(ctx, rec)
	if err != nil {
		p.Fatal(err)
	}
	defer func() { _ = shown.Close() }()
	if got, err := io.ReadAll(shown); err != nil || !bytes.Equal(got, p.shown) {
		p.Errorf("without the input: %d bytes, %v; want %d", len(got), err, len(p.shown))
	}
	whole, _, err := p.m.OpenWithInput(ctx, rec)
	if err != nil {
		p.Fatal(err)
	}
	defer func() { _ = whole.Close() }()
	if got, err := io.ReadAll(whole); err != nil || !bytes.Equal(got, p.whole) {
		p.Errorf("with the input: %d bytes, %v; want %d", len(got), err, len(p.whole))
	}
}

func testPacking(t *testing.T, store objstore.Store) {
	p := newPacking(t, store)
	if err := p.m.Pack(t.Context(), "r1"); err != nil {
		t.Fatal(err)
	}
	p.reads()
	rec, _ := p.db.TerminalRecordings().Get(t.Context(), "r1")
	plain, packed := p.files()
	if plain >= 0 || packed < 0 || rec.SizeBytes != packed || packed > int64(len(p.whole))/2 {
		t.Errorf("plain %d, packed %d, the row says %d", plain, packed, rec.SizeBytes)
	}
	if err := p.m.DeleteFile(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	if _, packed := p.files(); packed >= 0 {
		t.Error("the packed file is still there")
	}
}

func TestPackedRecordingLocal(t *testing.T) { testPacking(t, localStore(t)) }
func TestPackedRecordingS3(t *testing.T)    { testPacking(t, objstoretest.S3(t)) }

func localStore(t *testing.T) objstore.Store {
	t.Helper()
	l, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Wherever packing stops, the recording can be played, and is packed the next time.
func TestPackingThatStops(t *testing.T) {
	for name, stop := range map[string]func(*packing) func(){
		"before the packed file is stored": func(p *packing) func() {
			p.store.put = errors.New("disk full")
			return func() { p.store.put = nil }
		},
		"when it reads back something else": func(p *packing) func() {
			p.store.damage = true
			return func() { p.store.damage = false }
		},
		"before the plain file is deleted": func(p *packing) func() {
			p.store.del = errors.New("stopped")
			return func() { p.store.del = nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPacking(t, localStore(t))
			goOn := stop(p)
			if err := p.m.Pack(t.Context(), "r1"); err == nil {
				t.Fatal("packed")
			}
			if plain, _ := p.files(); plain != int64(len(p.whole)) {
				t.Fatalf("the plain file has %d bytes", plain)
			}
			p.reads()
			goOn()
			if err := p.m.Pack(t.Context(), "r1"); err != nil {
				t.Fatal(err)
			}
			if plain, packed := p.files(); plain >= 0 || packed < 0 {
				t.Errorf("then: plain %d, packed %d", plain, packed)
			}
			p.reads()
		})
	}
	t.Run("before the row has the new name", func(t *testing.T) {
		p := newPacking(t, localStore(t))
		if _, err := p.m.storePacked(t.Context(), "recordings/r1.cast"); err != nil {
			t.Fatal(err)
		}
		if err := p.store.Delete(t.Context(), "recordings/r1.cast"); err != nil {
			t.Fatal(err)
		}
		p.reads()
		if err := p.m.Pack(t.Context(), "r1"); err != nil {
			t.Fatal(err)
		}
		_, packed := p.files()
		if rec, _ := p.db.TerminalRecordings().Get(t.Context(), "r1"); rec.FilePath != "r1.cast.zst" || rec.SizeBytes != packed {
			t.Errorf("row: %s, %d bytes; packed %d", rec.FilePath, rec.SizeBytes, packed)
		}
		p.reads()
	})
}

// deletedMeanwhile deletes the recording while it is packed.
type deletedMeanwhile struct {
	objstore.Store
	delete func()
}

func (d *deletedMeanwhile) Put(ctx context.Context, key string, r io.Reader, size int64, o objstore.PutOptions) (objstore.Info, error) {
	d.delete()
	return d.Store.Put(ctx, key, r, size, o)
}

func TestPackingARecordingThatIsDeleted(t *testing.T) {
	p := newPacking(t, localStore(t))
	p.store.Store = &deletedMeanwhile{p.store.Store, func() {
		rec, _ := p.db.TerminalRecordings().Get(t.Context(), "r1")
		if err := errors.Join(p.db.TerminalRecordings().Delete(t.Context(), "r1"), p.m.DeleteFile(t.Context(), rec)); err != nil {
			t.Error(err)
		}
	}}
	if err := p.m.Pack(t.Context(), "r1"); err != nil {
		t.Fatal(err)
	}
	if plain, packed := p.files(); plain >= 0 || packed >= 0 {
		t.Errorf("left: plain %d, packed %d", plain, packed)
	}
}

func TestPackOldRecordings(t *testing.T) {
	p := newPacking(t, localStore(t))
	p.add("fresh", storage.RecordingStatusCompleted, time.Now())
	p.add("open", storage.RecordingStatusRecording, time.Now().Add(-3*time.Hour))
	p.add("lost", storage.RecordingStatusFailed, time.Now().Add(-3*time.Hour))
	if err := p.store.Delete(t.Context(), "recordings/lost.cast"); err != nil {
		t.Fatal(err)
	}
	if err := p.m.packOld(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.reads()
	for id, want := range map[string]string{"r1": "r1.cast.zst", "fresh": "fresh.cast", "open": "open.cast", "lost": "lost.cast"} {
		if rec, _ := p.db.TerminalRecordings().Get(t.Context(), id); rec.FilePath != want {
			t.Errorf("%s is %s, want %s", id, rec.FilePath, want)
		}
	}
}

// What ends, and what a crash left in the spool, is packed soon.
func TestRecordingsWaitToBePacked(t *testing.T) {
	ctx, spool := t.Context(), t.TempDir()
	m := NewWithStore(seedProject(t), localStore(t), "recordings/", spool, true)
	sess, err := m.Begin(ctx, BeginInput{ProjectID: "p1", HostID: "h1"})
	if err != nil {
		t.Fatal(err)
	}
	sess.WriteOutput([]byte("x"))
	sess.Finish(ctx, "")
	if len(m.toPack) != 1 || <-m.toPack != sess.ID() {
		t.Error("the one that ended does not wait")
	}
	if err := os.WriteFile(filepath.Join(spool, sess.ID()+castFile), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RecoverSpool(); err != nil || len(m.toPack) != 1 {
		t.Errorf("after a crash %d wait, %v", len(m.toPack), err)
	}
}

func TestUnpackedFileFromAnyPlace(t *testing.T) {
	cast, _ := longCast()
	store := localStore(t)
	var packed bytes.Buffer
	if err := writePacked(&packed, bytes.NewReader(cast)); err != nil {
		t.Fatal(err)
	}
	info, err := store.Put(t.Context(), "a.cast.zst", &packed, -1, objstore.PutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	file, err := openUnpacked(t.Context(), store, info)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	for _, at := range []int{frameSize, 2*frameSize + 7, frameSize - 3, 0, len(cast) - 1, len(cast)} {
		if _, err := file.Seek(int64(at), io.SeekStart); err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(io.LimitReader(file, 100))
		if want := cast[at:min(at+100, len(cast))]; err != nil || !bytes.Equal(got, want) {
			t.Errorf("at %d: %q, %v; want %q", at, got, err, want)
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := iotest.TestReader(file, cast); err != nil {
		t.Errorf("%.300s", err)
	}
}
