package backup_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// backupOf is a backup of a server with one account.
func backupOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	src := newServer(t, kekA, files)
	db, err := storage.OpenExisting(src.DatabaseDSN())
	if err != nil {
		t.Fatal(err)
	}
	err = db.Users().Create(t.Context(), &user.User{ID: "u-1", Username: "ada", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now()})
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	return create(t, src, backup.CreateOptions{Password: password})
}

// freshServer is a new server that runs and made its key itself.
func freshServer(t *testing.T) (*config.Options, *storage.DB) {
	t.Helper()
	cfg := &config.Options{DataDir: t.TempDir(), CAKEKGenerate: true, CAKEKFile: filepath.Join(t.TempDir(), "ca.kek")}
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	t.Setenv(cryptobox.EnvVar, "")
	cryptobox.FilePath = cfg.CAKEKFile
	t.Cleanup(func() { cryptobox.FilePath = "" })
	if err := errors.Join(cryptobox.Check(), db.SetState(t.Context(), "mark", "new")); err != nil {
		t.Fatal(err)
	}
	return cfg, db
}

func upload(t *testing.T, in *backup.Incoming, data []byte) string {
	t.Helper()
	key, err := in.Start(int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Write(key, 0, data); err != nil {
		t.Fatal(err)
	}
	return key
}

func status(t *testing.T, in *backup.Incoming, key string) *backup.IncomingStatus {
	t.Helper()
	st, err := in.Status(key)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// checked waits for the check of the whole file.
func checked(t *testing.T, in *backup.Incoming, key string) *backup.IncomingStatus {
	t.Helper()
	in.WaitChecked()
	return status(t, in, key)
}

func empty(t *testing.T, cfg *config.Options) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(cfg.DataDir, ".backup-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestIncomingReplacesANewServer(t *testing.T) {
	data := backupOf(t, map[string]string{"cert.pem": "cert", "releases/a": "old"})
	cfg, db := freshServer(t)
	in := backup.NewIncoming(cfg)
	key := upload(t, in, data)
	if err := in.Confirm(key); !errors.Is(err, backup.ErrNotReady) {
		t.Errorf("confirmed before the check: %v", err)
	}
	if err := in.Unlock(key, "not the password"); err != nil {
		t.Fatal(err)
	}
	if st := status(t, in, key); st.Problem != backup.ProblemPassword || st.State != backup.IncomingUploading {
		t.Fatalf("%+v", st)
	}
	if err := in.Unlock(key, password); err != nil {
		t.Fatal(err)
	}
	st := checked(t, in, key)
	if st.State != backup.IncomingReady || st.About == nil || st.Users != 1 || st.Hosts != 0 || st.Problem != "" {
		t.Fatalf("%+v", st)
	}
	if state(t, cfg) != "new" {
		t.Fatal("something changed before the confirmation")
	}
	if err := in.Confirm(key); err != nil {
		t.Fatal(err)
	}
	<-in.Confirmed()
	if _, err := in.Start(1); !errors.Is(err, backup.ErrRestoring) {
		t.Errorf("another upload: %v", err)
	}
	if err := errors.Join(db.Close(), in.Finish(context.Background(), nil)); err != nil {
		t.Fatal(err)
	}

	if got := state(t, cfg); got != "from a" {
		t.Errorf("the database is %q", got)
	}
	if kek, _ := os.ReadFile(cfg.CAKEKFile); string(kek) != kekA+"\n" {
		t.Errorf("ca.kek is %q", kek)
	}
	in = backup.NewIncoming(cfg)
	if done := in.JustRestored(); done == nil || !done.At.Equal(st.About.At) {
		t.Errorf("the next start says %+v", done)
	}
	empty(t, cfg)
	if backup.NewIncoming(cfg).JustRestored() != nil {
		t.Error("a later start says it again")
	}
}

// The server runs on with its own data, and the page is told why.
func TestIncomingThatCannotReplaceTheServer(t *testing.T) {
	data := backupOf(t, map[string]string{"releases/a": "old"})
	cfg, db := freshServer(t)
	in := backup.NewIncoming(cfg)
	key := upload(t, in, data)
	if err := in.Unlock(key, password); err != nil {
		t.Fatal(err)
	}
	checked(t, in, key)
	if err := in.Confirm(key); err != nil {
		t.Fatal(err)
	}
	// The database is still open, as if the server had not stopped.
	if err := in.Finish(context.Background(), nil); err == nil {
		t.Fatal("restored under a running server")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := state(t, cfg); got != "new" {
		t.Errorf("the database is %q", got)
	}
	in = backup.NewIncoming(cfg)
	if st := status(t, in, key); st.State != backup.IncomingFailed || !strings.Contains(st.Err, "running") {
		t.Errorf("%+v", st)
	}
	if in.JustRestored() != nil {
		t.Error("says that it was restored")
	}
	empty(t, cfg)
}

func TestIncomingGoesOnAfterABreak(t *testing.T) {
	cfg, _ := freshServer(t)
	in := backup.NewIncoming(cfg)
	const size = backup.PartSize + 10
	key, err := in.Start(size)
	if err != nil {
		t.Fatal(err)
	}
	part := bytes.Repeat([]byte{1}, backup.PartSize)
	for _, wrong := range []struct {
		offset int64
		part   []byte
	}{{0, part[:5]}, {5, part}, {0, nil}} {
		if at, moved := errors.AsType[*backup.PositionError](in.Write(key, wrong.offset, wrong.part)); !moved || at.Received != 0 {
			t.Errorf("%d bytes at %d: %+v", len(wrong.part), wrong.offset, at)
		}
	}
	if err := in.Write(key, 0, part); err != nil {
		t.Fatal(err)
	}
	// The answer was lost, so the client sends it again.
	if at, moved := errors.AsType[*backup.PositionError](in.Write(key, 0, part)); !moved || at.Received != backup.PartSize {
		t.Errorf("%+v", at)
	}
	if err := in.Write(key, backup.PartSize, part); err == nil {
		t.Error("took more than the size")
	}

	// Another upload ends this one.
	if _, err := in.Start(5); err != nil {
		t.Fatal(err)
	}
	if err := in.Write(key, backup.PartSize, part[:10]); !errors.Is(err, backup.ErrNoIncoming) {
		t.Errorf("%v", err)
	}
	in.Discard()
	empty(t, cfg)
}

// A large file on a slow line.
func TestIncomingTakesMoreThanADay(t *testing.T) {
	data := backupOf(t, nil)
	cfg, _ := freshServer(t)
	in := backup.NewIncoming(cfg)
	key := upload(t, in, data)
	yesterday := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(filepath.Join(cfg.DataDir, ".backup-restore"), yesterday, yesterday); err != nil {
		t.Fatal(err)
	}
	if err := in.Unlock(key, password); err != nil {
		t.Fatal(err)
	}
	if st := checked(t, in, key); st.State != backup.IncomingReady {
		t.Errorf("%+v", st)
	}
}

func TestIncomingRefuses(t *testing.T) {
	good := backupOf(t, nil)
	flipped := bytes.Clone(good)
	flipped[len(flipped)-40] ^= 1
	older := newServer(t, kekA, nil) // nobody can sign in
	for name, c := range map[string]struct {
		data []byte
		kek  string // of the new server, which it cannot replace
		want backup.Problem
	}{
		"text":        {[]byte("hello, this is no backup at all"), "", backup.ProblemNotABackup},
		"cut off":     {good[:len(good)-200], "", backup.ProblemDamaged},
		"changed":     {flipped, "", backup.ProblemDamaged},
		"no accounts": {create(t, older, backup.CreateOptions{Password: password}), "", backup.ProblemEmpty},
		"other key":   {good, kekB, backup.ProblemOtherKey},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _ := freshServer(t)
			if c.kek != "" {
				t.Setenv(cryptobox.EnvVar, c.kek)
			}
			in := backup.NewIncoming(cfg)
			key := upload(t, in, c.data)
			if err := in.Unlock(key, password); err != nil {
				t.Fatal(err)
			}
			if st := checked(t, in, key); st.State != backup.IncomingFailed || st.Problem != c.want || st.Err == "" {
				t.Errorf("%+v", st)
			}
			empty(t, cfg)
			if state(t, cfg) != "new" {
				t.Error("the server changed")
			}
		})
	}
	cfg, _ := freshServer(t)
	if _, err := backup.NewIncoming(cfg).Start(1 << 60); backup.ProblemOf(err) != backup.ProblemNoSpace {
		t.Errorf("an exabyte: %v", err)
	}
}

func TestIncomingEndsAMigrationWithoutAnEnd(t *testing.T) {
	src := newServer(t, kekA, nil)
	db, err := storage.OpenExisting(src.DatabaseDSN())
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		DROP TABLE server_state;
		DELETE FROM schema_migrations WHERE version = (SELECT MAX(version) FROM schema_migrations);
		CREATE TRIGGER endless BEFORE INSERT ON schema_migrations BEGIN
			SELECT (WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n) SELECT COUNT(*) FROM n);
		END`)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	data := create(t, src, backup.CreateOptions{Password: password})
	defer backup.SetDatabaseTime(backup.SetDatabaseTime(50 * time.Millisecond))
	cfg, _ := freshServer(t)
	in := backup.NewIncoming(cfg)
	key := upload(t, in, data)
	if err := in.Unlock(key, password); err != nil {
		t.Fatal(err)
	}
	if st := checked(t, in, key); st.Problem != backup.ProblemDamaged || !strings.Contains(st.Err, "within") {
		t.Errorf("%+v", st)
	}
	empty(t, cfg)
}

// A small file can hold very much.
func TestUnpackNeverFillsTheDisk(t *testing.T) {
	data := create(t, newServer(t, kekA, map[string]string{"zeros": strings.Repeat("0", 4<<20)}), backup.CreateOptions{Password: password})
	dir := t.TempDir()
	if err := backup.UnpackInto(bytes.NewReader(data), ask, dir, 3<<20); backup.ProblemOf(err) != backup.ProblemNoSpace {
		t.Errorf("%v", err)
	}
	if st, err := os.Stat(filepath.Join(dir, "files", "zeros")); err == nil {
		t.Errorf("wrote %d bytes", st.Size())
	}
}
