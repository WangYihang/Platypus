package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// A download that runs ends when its session does, and a link when nobody
// used it for a while, but not under a download.
func TestBackupDownloadEnds(t *testing.T) {
	backup.WorkFactor = 1
	t.Setenv(cryptobox.EnvVar, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	cfg := &config.Options{DataDir: t.TempDir()}
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := newFixtureOn(t, db)
	jobs := backup.NewJobs(cfg, db)
	b := NewServerBackups(jobs)
	ended := make(chan backup.Job, 1)
	jobs.OnEnd = func(j backup.Job) { ended <- j }
	now := time.Now()
	b.now = func() time.Time { return now }
	signedOut := make(chan struct{})
	f.svc = New(Deps{DB: db, Backups: b, AccessRecheck: time.Millisecond, Refresh: func(_ context.Context, p *authz.Principal, _ string) (*authz.Principal, error) {
		select {
		case <-signedOut:
			return nil, &authz.Denied{Kind: authz.ErrUnauthenticated, Msg: "signed out"}
		default:
			return p, nil
		}
	}})
	admin := f.callers["global-admin"]
	job, err := jobs.Start(admin.UserID, admin.Username, backup.CreateOptions{Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-ended; got.State != backup.JobDone {
		t.Fatalf("%+v", got)
	}
	key := b.link(admin, job.ID)
	d, err := f.svc.OpenBackupDownload.Do(t.Context(), admin, &BackupDownloadRequest{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if _, err := b.linkCaller(key); err != nil {
		t.Errorf("the link ended under its download: %v", err)
	}
	ctx, stop := d.WatchAccess(t.Context())
	defer stop()
	close(signedOut)
	<-ctx.Done()
	if !AccessEnded(ctx) {
		t.Errorf("%v", context.Cause(ctx))
	}
	d.Finish(0, 0)
	if _, err := b.linkCaller(key); err != nil {
		t.Errorf("no time to go on with it: %v", err)
	}
	now = now.Add(backupLinkIdle)
	if _, err := b.linkCaller(key); err == nil {
		t.Error("the link still works")
	}
}
