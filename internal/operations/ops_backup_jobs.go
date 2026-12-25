package operations

import (
	"context"
	"errors"
	"os"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Backups of the server from the web UI. They take a browser session of a full
// administrator (authz.BackUpServer), and the password of the account again
// before one is made and before it is downloaded.

// BackupJobRequest is about the one backup that is made or kept.
type BackupJobRequest struct{}

func (*BackupJobRequest) scope() Scope { return Scope{Global: true} }

// StartBackupRequest makes a new backup.
type StartBackupRequest struct {
	Proof
	// Password encrypts the backup. It is kept nowhere.
	Password   string
	Recordings bool
}

func (*StartBackupRequest) scope() Scope { return Scope{Global: true} }

// LinkBackupRequest asks for a link to the backup.
type LinkBackupRequest struct{ Proof }

func (*LinkBackupRequest) scope() Scope { return Scope{Global: true} }

// BackupDownloadRequest downloads over a link.
type BackupDownloadRequest struct{ Key string }

func (*BackupDownloadRequest) scope() Scope { return Scope{Global: true} }

// BackupJob is the state of the backups.
type BackupJob struct {
	// Supported is false with PostgreSQL.
	Supported bool
	// Job is nil when there is none.
	Job *backup.Job
}

// BackupLink is a link to download the backup.
type BackupLink struct{ Key string }

// BackupDownload is an open backup.
type BackupDownload struct {
	*os.File
	Job *backup.Job
	*hostAccess
	db   *storage.DB
	done func(from, to int64) int64
}

// Filename is what a browser saves it as.
func (d *BackupDownload) Filename() string {
	return "platypus-" + d.Job.At.UTC().Format("20060102-150405") + ".tar.gz.age"
}

// Finish closes the file, of which the bytes in [from, to) were sent. Only when
// the link has given out all of it does the server count itself as backed up.
func (d *BackupDownload) Finish(from, to int64) {
	_ = d.Close()
	if d.done(from, to) < d.Job.Bytes {
		return
	}
	if err := backup.Remember(context.Background(), d.db, d.Job.At, d.Job.Version, d.Job.Bytes); err != nil {
		log.L.Warn("backup_not_remembered", "error", err.Error())
	}
}

func (s *Service) registerServerBackups() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryAdmin, Action: action}
	}
	s.GetBackupJob = define(s, Spec{Name: "get_backup_job", Action: authz.BackUpServer, Reach: ReachRefused}, s.getBackupJob)
	s.StartBackup = define(s, Spec{
		Name: "start_backup", Action: authz.BackUpServer, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("backup.start"),
	}, s.startBackup)
	s.DeleteBackup = define(s, Spec{
		Name: "delete_backup", Action: authz.BackUpServer, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("backup.delete"),
	}, s.deleteBackup)
	s.LinkBackup = define(s, Spec{
		Name: "link_backup", Action: authz.BackUpServer, Reach: ReachRefused, SideEffect: Additive, Audit: audit("backup.link"),
	}, s.linkBackup)
	s.OpenBackupDownload = define(s, Spec{
		Name: "open_backup_download", Action: authz.BackUpServer, Reach: ReachRefused, Audit: audit("backup.download"),
	}, s.openBackupDownload)
}

func (s *Service) needBackups() (*ServerBackups, error) {
	if s.backups == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "backups are not set up here")
	}
	return s.backups, nil
}

func (s *Service) getBackupJob(context.Context, *Call, *BackupJobRequest) (*BackupJob, error) {
	b, err := s.needBackups()
	if err != nil {
		return nil, err
	}
	return &BackupJob{Supported: b.jobs.Supported(), Job: b.jobs.Current()}, nil
}

func (s *Service) startBackup(ctx context.Context, c *Call, req *StartBackupRequest) (*BackupJob, error) {
	b, err := s.needBackups()
	if err != nil {
		return nil, err
	}
	c.setMeta("recordings", req.Recordings)
	if err := backup.CheckNewPassword(req.Password); err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	if err := s.confirmIdentity(ctx, c, req.Proof); err != nil {
		return nil, err
	}
	job, err := b.jobs.Start(c.Caller.UserID, c.Caller.Username, backup.CreateOptions{Password: req.Password, Recordings: req.Recordings})
	if err != nil {
		return nil, serverBackupError(err)
	}
	c.setTarget("server_backup", job.ID, "")
	return &BackupJob{Supported: true, Job: job}, nil
}

// serverBackupError is the answer to an error of backup.Jobs.
func serverBackupError(err error) error {
	if _, ok := errors.AsType[*backup.NoSpaceError](err); ok {
		return Errorf(apierror.CodeNoSpace, "%s", err.Error())
	}
	switch {
	case errors.Is(err, backup.ErrJobRunning):
		return Errorf(apierror.CodeAlreadyRunning, "%s", err.Error())
	case errors.Is(err, backup.ErrNoJobFile):
		return Errorf(apierror.CodeNotFound, "%s", err.Error())
	case errors.Is(err, backup.ErrPostgres):
		return Errorf(apierror.CodeConflict, "the database is PostgreSQL: use pg_dump for it, and platypus-server backup --without-database for the rest")
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "backup", Err: err}
}

func (s *Service) deleteBackup(ctx context.Context, c *Call, _ *BackupJobRequest) (*Done, error) {
	b, err := s.needBackups()
	if err != nil {
		return nil, err
	}
	if job := b.jobs.Current(); job != nil {
		c.setTarget("server_backup", job.ID, "")
	}
	if err := b.jobs.Remove(ctx); err != nil {
		return nil, serverBackupError(err)
	}
	return &Done{}, nil
}

func (s *Service) linkBackup(ctx context.Context, c *Call, req *LinkBackupRequest) (*BackupLink, error) {
	b, err := s.needBackups()
	if err != nil {
		return nil, err
	}
	if err := s.confirmIdentity(ctx, c, req.Proof); err != nil {
		return nil, err
	}
	job := b.jobs.Current()
	if job == nil || job.State != backup.JobDone {
		return nil, serverBackupError(backup.ErrNoJobFile)
	}
	c.setTarget("server_backup", job.ID, "")
	return &BackupLink{Key: b.link(c.Caller, job.ID)}, nil
}

func (s *Service) openBackupDownload(_ context.Context, c *Call, req *BackupDownloadRequest) (*BackupDownload, error) {
	b, err := s.needBackups()
	if err != nil {
		return nil, err
	}
	jobID, moved, done, err := b.use(req.Key, c.Caller.IP)
	if err != nil {
		return nil, err
	}
	f, job, err := b.jobs.Open(jobID)
	if err != nil {
		done(0, 0)
		return nil, serverBackupError(err)
	}
	c.setTarget("server_backup", jobID, "")
	if !moved {
		c.skipAudit() // a browser may ask for many parts
	}
	caller, action, res := *c.Caller, c.Spec.Action, c.Resource
	access := &hostAccess{every: s.recheckEvery(), tunnels: s.tunnels, check: func(ctx context.Context) error {
		p, err := s.principalNow(ctx, &caller)
		if err != nil {
			return err
		}
		_, err = s.authz.Authorize(ctx, p, action, res)
		return err
	}}
	return &BackupDownload{File: f, Job: job, hostAccess: access, db: s.db, done: done}, nil
}
