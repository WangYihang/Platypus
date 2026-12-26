package backup_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

func sampleEdition(tables ...string) *storage.EditionSchema {
	files := fstest.MapFS{}
	for i, table := range tables {
		files["migrations/00000"+string(rune('1'+i))+"_"+table+".sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE sample_" + table + " (id INTEGER PRIMARY KEY);")}
	}
	return &storage.EditionSchema{Name: "sample", Files: files}
}

func unzip(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 2048)
	if _, err := io.ReadFull(zr, head); err != nil {
		t.Fatal(err)
	}
	return head
}

// upgrade opens the database with the edition that is in use, as a start does.
func upgrade(t *testing.T, cfg *config.Options) {
	t.Helper()
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
}

// A backup of an edition goes back to that edition only. The refusal comes
// before anything of the server changes.
func TestRestoreOfAnEdition(t *testing.T) {
	t.Cleanup(func() { storage.UseEdition(nil); backup.RestoredEdition = nil })
	open := create(t, newServer(t, kekA, nil), backup.CreateOptions{Password: password})
	src := newServer(t, kekA, map[string]string{"cert.pem": "of the edition"})
	storage.UseEdition(sampleEdition("one", "two"))
	upgrade(t, src)
	data := create(t, src, backup.CreateOptions{Password: password})
	plain := unzip(t, create(t, src, backup.CreateOptions{}))

	storage.UseEdition(nil)
	dst := newServer(t, kekA, map[string]string{"cert.pem": "own"})
	before, mark := files(t, dst.DataDir), state(t, dst)
	err := restore(dst, true, data)
	if backup.ProblemOf(err) != backup.ProblemOtherEdition || !strings.Contains(err.Error(), "(sample)") {
		t.Errorf("the open edition: %v", err)
	}
	if !bytes.Contains(plain, []byte(`"format": 2`)) {
		t.Error("v2.7.0 would take the backup")
	}
	if _, err := backup.Create(t.Context(), src, backup.CreateOptions{}, &strings.Builder{}); !errors.Is(err, storage.ErrOtherEdition) {
		t.Errorf("the open edition makes a backup of the other: %v", err)
	}
	storage.UseEdition(sampleEdition("one"))
	if err := restore(dst, true, data); backup.ProblemOf(err) != backup.ProblemNewer {
		t.Errorf("an older build of the edition: %v", err)
	}
	storage.UseEdition(sampleEdition("one", "two", "three"))
	no := errors.New("no")
	var restored []string
	backup.RestoredEdition = func(ctx context.Context, db *storage.DB) error {
		name, schema, err := db.Edition(ctx)
		restored = append(restored, name)
		if schema != 2 || err != nil {
			t.Errorf("the hook gets schema %d, %v", schema, err)
		}
		return no
	}
	if err := restore(dst, true, data); !errors.Is(err, no) {
		t.Errorf("the hook fails: %v", err)
	}
	equal(t, files(t, dst.DataDir), before)
	if got := state(t, dst); got != mark {
		t.Errorf("the database changed: %q", got)
	}
	no = nil
	if err := restore(dst, true, data); err != nil {
		t.Fatal(err)
	}
	upgrade(t, dst)
	if err := restore(dst, true, open); err != nil {
		t.Errorf("a backup of the open edition: %v", err)
	}
	if want := []string{"sample", "sample"}; !slices.Equal(restored, want) {
		t.Errorf("the hook ran for %v, want %v", restored, want)
	}
}

// Nor does a backup get in that does not say of which edition it is.
func TestRestoreLooksIntoTheDatabase(t *testing.T) {
	t.Cleanup(func() { storage.UseEdition(nil) })
	src := newServer(t, kekA, nil)
	storage.UseEdition(sampleEdition("one"))
	upgrade(t, src)
	db, err := storage.OpenExisting(src.DatabaseDSN())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := errors.Join(db.CopySQLiteFile(t.Context(), path), db.Close()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	storage.UseEdition(nil)
	cfg := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	data := packed(t, `{"format":1,"schema":1,"database":true,"kek":"`+markOf(t, kekA)+`"}`, [2]string{"platypus.db", string(raw)})
	if err := restore(cfg, false, data); backup.ProblemOf(err) != backup.ProblemOtherEdition {
		t.Errorf("%v", err)
	}
	if left, _ := os.ReadDir(cfg.DataDir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
