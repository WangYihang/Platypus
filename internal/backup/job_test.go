package backup_test

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// runningServer is a server with its database open, whose configuration does
// not have the key.
func runningServer(t *testing.T, files map[string]string) (*config.Options, *storage.DB) {
	t.Helper()
	cfg := newServer(t, kekA, files)
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	t.Setenv(cryptobox.EnvVar, kekA)
	cfg.CAKEK = ""
	return cfg, db
}

func newJobs(cfg *config.Options, db *storage.DB) (*backup.Jobs, chan backup.Job) {
	jobs, ended := backup.NewJobs(cfg, db), make(chan backup.Job, 1)
	jobs.OnEnd = func(j backup.Job) { ended <- j }
	return jobs, ended
}

func start(t *testing.T, jobs *backup.Jobs) *backup.Job {
	t.Helper()
	job, err := jobs.Start("u-1", "ada", backup.CreateOptions{Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func TestJobMakesABackupAndKeepsItForADay(t *testing.T) {
	cfg, db := runningServer(t, map[string]string{"releases/a": "old"})
	jobs, ended := newJobs(cfg, db)
	job := start(t, jobs)
	if got := <-ended; got.State != backup.JobDone || got.Bytes == 0 || got.ID != job.ID || got.Err != "" {
		t.Fatalf("%+v", got)
	}
	if now := jobs.Current(); now.Packed < 3 || now.Total < now.Packed {
		t.Errorf("packed %d of %d bytes", now.Packed, now.Total)
	}
	dir := filepath.Join(cfg.DataDir, ".backup-web")
	left := files(t, dir)
	if names := slices.Sorted(maps.Keys(left)); !slices.Equal(names, []string{"job.json", "platypus.tar.gz.age"}) {
		t.Errorf("left %v", names)
	}
	if strings.Contains(left["job.json"], password) {
		t.Error("the password is stored")
	}
	if st, err := os.Stat(filepath.Join(dir, "platypus.tar.gz.age")); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", st.Mode(), err)
	}

	// The server starts again meanwhile, and the file is still there.
	jobs, _ = newJobs(cfg, db)
	f, _, err := jobs.Open(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	dst := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	if err := restore(dst, false, data); err != nil {
		t.Fatal(err)
	}
	equal(t, files(t, dst.DataDir), map[string]string{"releases/a": "old"})

	jobs.SetNow(func() time.Time { return time.Now().Add(backup.KeepFor) })
	if _, _, err := jobs.Open(job.ID); !errors.Is(err, backup.ErrNoJobFile) {
		t.Errorf("after a day: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after a day: %v", err)
	}
}

// blocked makes backups that wait until their context ends, and tells when one
// has begun.
func blocked(jobs *backup.Jobs) chan struct{} {
	begun := make(chan struct{})
	jobs.SetCreate(func(ctx context.Context, _ *config.Options, opts backup.CreateOptions, w io.Writer) (*backup.Manifest, error) {
		_, _ = w.Write([]byte("half"))
		_ = os.WriteFile(filepath.Join(opts.WorkDir, "copy"), []byte("copy"), 0o600)
		close(begun)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	return begun
}

func TestOneJobAtATimeAndItCanBeStopped(t *testing.T) {
	cfg, db := runningServer(t, nil)
	jobs, ended := newJobs(cfg, db)
	begun := blocked(jobs)
	start(t, jobs)
	<-begun
	if _, err := jobs.Start("u-2", "bob", backup.CreateOptions{Password: password}); !errors.Is(err, backup.ErrJobRunning) {
		t.Errorf("a second one: %v", err)
	}
	if err := jobs.Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if job := jobs.Current(); job != nil || len(ended) != 0 {
		t.Errorf("still there: %+v", job)
	}
	if left, _ := os.ReadDir(filepath.Join(cfg.DataDir, ".backup-web")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestAJobThatTheServerDidNotFinish(t *testing.T) {
	cfg, db := runningServer(t, nil)
	jobs, _ := newJobs(cfg, db)
	begun := blocked(jobs)
	start(t, jobs)
	<-begun
	// What the next run of the server finds.
	next, _ := newJobs(cfg, db)
	if job := next.Current(); job == nil || job.State != backup.JobInterrupted || job.EndedAt.IsZero() {
		t.Errorf("%+v", job)
	}
	if left := slices.Collect(maps.Keys(files(t, filepath.Join(cfg.DataDir, ".backup-web")))); !slices.Equal(left, []string{"job.json"}) {
		t.Errorf("left %v", left)
	}
	_ = jobs.Remove(t.Context())
}

func TestAJobThatFails(t *testing.T) {
	cfg, db := runningServer(t, nil)
	jobs, ended := newJobs(cfg, db)
	jobs.SetCreate(func(context.Context, *config.Options, backup.CreateOptions, io.Writer) (*backup.Manifest, error) {
		return nil, &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}
	})
	start(t, jobs)
	if job := <-ended; job.State != backup.JobFailed || !job.NoSpace || job.Err == "" {
		t.Errorf("%+v", job)
	}
	if _, _, err := jobs.Open(jobs.Current().ID); !errors.Is(err, backup.ErrNoJobFile) {
		t.Errorf("open: %v", err)
	}
}

// A server that runs needs some room for itself.
func TestTheServerKeepsRoomOnItsDisk(t *testing.T) {
	cfg, db := runningServer(t, map[string]string{"releases/a": strings.Repeat("a", 1<<20)})
	jobs, ended := newJobs(cfg, db)
	backup.SetFree(t, 64<<20)
	if _, err := jobs.Start("u-1", "ada", backup.CreateOptions{Password: password}); backup.ProblemOf(err) != backup.ProblemNoSpace {
		t.Errorf("a backup: %v", err)
	}
	if _, err := backup.NewIncoming(cfg).Start(1); backup.ProblemOf(err) != backup.ProblemNoSpace {
		t.Errorf("an upload: %v", err)
	}
	backup.SetFree(t, 100<<20)
	start(t, jobs)
	<-ended
}

func TestStartRefuses(t *testing.T) {
	cfg, db := runningServer(t, nil)
	jobs, _ := newJobs(cfg, db)
	// Eleven characters, though more bytes.
	if _, err := jobs.Start("u-1", "ada", backup.CreateOptions{Password: "éééééééé123"}); err == nil || !strings.Contains(err.Error(), "12 characters") {
		t.Errorf("a short password: %v", err)
	}
	pg := *cfg
	pg.DatabaseURL = "postgres://db/x"
	jobs, _ = newJobs(&pg, db)
	if _, err := jobs.Start("u-1", "ada", backup.CreateOptions{Password: password}); !errors.Is(err, backup.ErrPostgres) || jobs.Supported() {
		t.Errorf("PostgreSQL: %v", err)
	}
}

// The database may lie in a folder of the data directory. It is in the backup
// once, as the copy.
func TestDatabaseInAFolderOfTheDataDirectory(t *testing.T) {
	cfg := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	path := filepath.Join(cfg.DataDir, "db", "server.sqlite")
	write(t, filepath.Join(cfg.DataDir, "db", "note"), "kept")
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	cfg.DatabaseURL = "sqlite://" + path
	dst := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	if err := restore(dst, false, create(t, cfg, backup.CreateOptions{Password: password})); err != nil {
		t.Fatal(err)
	}
	equal(t, files(t, dst.DataDir), map[string]string{"db/note": "kept"})
}

// A backup that fails keeps the good one of before, and does not look like one.
func TestWriteWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup")
	if err := os.WriteFile(path, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("broken")
	err := backup.WriteWhole(path, func(w io.Writer) error { _, _ = w.Write([]byte("half")); return broken })
	if got, _ := os.ReadFile(path); !errors.Is(err, broken) || string(got) != "before" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := os.Stat(path + ".part"); err == nil {
		t.Error("the half is still there")
	}
}
