package operations

import (
	"context"
	"crypto/rand"
	"maps"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/storage"
)

// backupLinkIdle ends a download link that nobody used for so long: enough to
// go on with a download that broke off.
const backupLinkIdle = 5 * time.Minute

// ServerBackups are the backups made from the web UI and the links to download
// them. A browser saves a large file only from an address, where it sends no
// session; so the address has a random key that stands for the session.
type ServerBackups struct {
	jobs *backup.Jobs

	mu    sync.Mutex
	links map[string]*backupLink
	now   func() time.Time
}

type backupLink struct {
	caller Caller
	jobID  string
	usedAt time.Time
	open   int    // downloads that run
	ip     string // of the last download
	// sent is how much of the start of the file went out, over all downloads.
	sent int64
}

// NewServerBackups wraps jobs, and has the activity log tell how each ended.
func NewServerBackups(jobs *backup.Jobs) *ServerBackups {
	jobs.OnEnd = recordBackupEnd
	return &ServerBackups{jobs: jobs, links: map[string]*backupLink{}, now: time.Now}
}

func recordBackupEnd(j backup.Job) {
	took := j.EndedAt.Sub(j.StartedAt).Milliseconds()
	in := activity.Input{
		ActorType: storage.ActorTypeUser, ActorUser: j.UserID, Category: storage.CategoryAdmin, Action: "backup.done",
		TargetType: "server_backup", TargetID: j.ID, Outcome: storage.OutcomeSuccess, DurationMs: &took,
		Meta: map[string]any{"bytes": j.Bytes, "recordings": j.Recordings}, At: j.EndedAt,
	}
	if j.State != backup.JobDone {
		in.Action, in.Outcome, in.Error = "backup.failed", storage.OutcomeError, j.Err
	}
	activity.RecordWithContext(context.Background(), in)
}

// link makes a link for caller to the file of a job.
func (b *ServerBackups) link(caller *Caller, jobID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune()
	key := rand.Text()
	b.links[key] = &backupLink{caller: *caller, jobID: jobID, usedAt: b.now()}
	return key
}

func (b *ServerBackups) prune() {
	maps.DeleteFunc(b.links, func(_ string, l *backupLink) bool {
		return l.open == 0 && b.now().Sub(l.usedAt) >= backupLinkIdle
	})
}

// use counts a download on a link from an address, which is another than the one
// before when moved. The caller calls done with what it sent, and is told how
// much of the start of the file went out so far.
func (b *ServerBackups) use(key, ip string) (jobID string, moved bool, done func(from, to int64) int64, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune()
	l := b.links[key]
	if l == nil {
		return "", false, nil, errNoBackupLink()
	}
	l.open++
	moved, l.ip = l.ip != ip, ip
	return l.jobID, moved, func(from, to int64) int64 {
		b.mu.Lock()
		defer b.mu.Unlock()
		l.open--
		l.usedAt = b.now()
		if from <= l.sent {
			l.sent = max(l.sent, to)
		}
		return l.sent
	}, nil
}

func (b *ServerBackups) linkCaller(key string) (*Caller, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune()
	l := b.links[key]
	if l == nil {
		return nil, errNoBackupLink()
	}
	caller := l.caller
	return &caller, nil
}

func errNoBackupLink() error {
	return Errorf(apierror.CodeNotFound, "this link to a backup is no longer valid: make a new one on the page of the server")
}

// BackupLinkCaller is who a download link stands for, as they are now. from has
// the address of the request.
func (s *Service) BackupLinkCaller(ctx context.Context, key string, from *Caller) (*Caller, error) {
	if s.backups == nil {
		return nil, errNoBackupLink()
	}
	caller, err := s.backups.linkCaller(key)
	if err != nil {
		return nil, err
	}
	p, err := s.principalNow(ctx, caller)
	if err != nil {
		return nil, fromAuthz(err)
	}
	return &Caller{Principal: *p, Origin: from.Origin, IP: from.IP, UserAgent: from.UserAgent, RequestID: from.RequestID}, nil
}
