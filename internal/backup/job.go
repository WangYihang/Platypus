package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// JobState is how far a Job is.
type JobState string

// Job states.
const (
	JobRunning JobState = "running"
	JobDone    JobState = "done"
	JobFailed  JobState = "failed"
	// JobInterrupted: the server stopped meanwhile.
	JobInterrupted JobState = "interrupted"
)

// KeepFor is how long the file of a Job stays on the server.
const KeepFor = 24 * time.Hour

const (
	// The name starts with workPrefix, so no backup has it inside.
	jobDirName   = workPrefix + "web"
	jobFileName  = "platypus.tar.gz.age"
	jobStateName = "job.json"
)

// Errors of Jobs.
var (
	ErrJobRunning = errors.New("a backup is being made already")
	ErrNoJobFile  = errors.New("there is no such backup on the server: it was deleted, or its 24 hours are over")
)

// Job is a backup that the running server makes or made. It is stored without
// the password, which only the goroutine that makes it has.
type Job struct {
	ID         string    `json:"id"`
	State      JobState  `json:"state"`
	UserID     string    `json:"user_id"`
	Username   string    `json:"username"`
	Recordings bool      `json:"recordings"`
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
	// Version, At and Bytes are of the file, once it is done.
	Version string    `json:"version,omitempty"`
	At      time.Time `json:"at"`
	Bytes   int64     `json:"bytes,omitempty"`
	// Err is why it failed.
	Err     string `json:"error,omitempty"`
	NoSpace bool   `json:"no_space,omitempty"`

	// Packed of Total bytes are in the file; 0 while the database is copied.
	Packed int64 `json:"-"`
	Total  int64 `json:"-"`
}

// ExpiresAt is when the server forgets the job and deletes its file.
func (j *Job) ExpiresAt() time.Time { return j.EndedAt.Add(KeepFor) }

// Jobs makes one backup at a time in the background and keeps the last one. It
// is only for SQLite, so there is one server and what it knows is in memory; a
// small file beside the backup is for after a restart.
type Jobs struct {
	cfg *config.Options
	db  *storage.DB
	dir string
	// OnEnd, if set, is told of a job that is done or failed.
	OnEnd func(Job)

	mu     sync.Mutex
	job    *Job // nil without one
	stop   context.CancelFunc
	ended  chan struct{} // closed when the job no longer runs
	expiry *time.Timer
	packed atomic.Int64
	now    func() time.Time
	create func(context.Context, *config.Options, CreateOptions, io.Writer) (*Manifest, error)
}

// NewJobs takes over what an earlier run of the server left.
func NewJobs(cfg *config.Options, db *storage.DB) *Jobs {
	j := &Jobs{cfg: cfg, db: db, dir: filepath.Join(cfg.DataDir, jobDirName), now: time.Now, create: Create}
	j.takeOver()
	return j
}

// Supported reports whether the server can make backups itself: with
// PostgreSQL pg_dump has to.
func (j *Jobs) Supported() bool { return storage.IsSQLite(j.cfg.DatabaseDSN()) }

func (j *Jobs) takeOver() {
	raw, err := os.ReadFile(filepath.Join(j.dir, jobStateName))
	var job Job
	if err != nil || json.Unmarshal(raw, &job) != nil {
		_ = os.RemoveAll(j.dir)
		return
	}
	j.job = &job
	switch job.State {
	case JobRunning:
		job.State, job.EndedAt = JobInterrupted, j.now().UTC()
		j.end(&job)
	case JobDone:
		if st, err := os.Stat(j.file()); err != nil || st.Size() != job.Bytes {
			j.forget()
			return
		}
	}
	j.expireLater()
}

func (j *Jobs) file() string { return filepath.Join(j.dir, jobFileName) }

// Current is the job that runs or is kept, or nil.
func (j *Jobs) Current() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.current()
}

func (j *Jobs) current() *Job {
	if j.job == nil {
		return nil
	}
	if j.job.State != JobRunning && !j.now().Before(j.job.ExpiresAt()) {
		j.forget()
		return nil
	}
	job := *j.job
	// The copy of the database has another size than its files.
	job.Packed = min(j.packed.Load(), job.Total)
	return &job
}

// Start starts a backup for a user. The one that is kept makes room for it.
func (j *Jobs) Start(userID, username string, opts CreateOptions) (*Job, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	old := j.current()
	if old != nil && old.State == JobRunning {
		return nil, ErrJobRunning
	}
	cfg := *j.cfg
	var err error
	// The configuration does not have a key that this server made itself.
	if cfg.CAKEK, err = cryptobox.KEK(); err != nil {
		return nil, err
	}
	l := layoutOf(&cfg)
	if err := checkCreate(&cfg, l, opts); err != nil {
		return nil, err
	}
	total, err := j.space(l, opts, old)
	if err != nil {
		return nil, err
	}
	j.forget()
	if err := os.MkdirAll(j.dir, 0o700); err != nil {
		return nil, err
	}
	job := &Job{
		ID: uuid.NewString(), State: JobRunning, UserID: userID, Username: username, Recordings: opts.Recordings,
		StartedAt: j.now().UTC(), Total: total,
	}
	if err := j.save(job); err != nil {
		j.forget()
		return nil, err
	}
	var ctx context.Context
	ctx, j.stop = context.WithCancel(context.Background())
	j.job, j.ended = job, make(chan struct{})
	j.packed.Store(0)
	opts.WorkDir, opts.Progress = j.dir, func(n int64) { j.packed.Add(n) }
	go j.run(ctx, &cfg, opts, *job)
	out := *job
	return &out, nil
}

// space checks that the copy of the database and the packed file fit and leave
// something free, and returns how many bytes there are to pack.
func (j *Jobs) space(l layout, opts CreateOptions, old *Job) (total int64, err error) {
	var database int64
	for _, st := range l.databaseFiles() {
		database += st.Size()
	}
	if total, err = l.contentSize(opts); err != nil {
		return 0, err
	}
	total += database
	need := total + database + keepFree
	if old != nil {
		need -= old.Bytes
	}
	return total, freeFor(l.dataDir, uint64(max(need, 0))) //nolint:gosec // G115: not negative
}

func (j *Jobs) run(ctx context.Context, cfg *config.Options, opts CreateOptions, job Job) {
	m, size, err := j.write(ctx, cfg, opts)
	j.mu.Lock()
	defer j.mu.Unlock()
	defer close(j.ended)
	canceled := ctx.Err() != nil
	j.stop()
	if canceled {
		j.forget()
		return
	}
	job.EndedAt = j.now().UTC()
	if err == nil {
		job.State, job.Version, job.At, job.Bytes = JobDone, m.Version, m.At, size
	} else {
		job.State, job.Err, job.NoSpace = JobFailed, err.Error(), isNoSpace(err)
		log.L.Warn("backup_failed", "error", err.Error())
	}
	j.end(&job)
	j.expireLater()
	if j.OnEnd != nil {
		j.OnEnd(job)
	}
}

func (j *Jobs) write(ctx context.Context, cfg *config.Options, opts CreateOptions) (m *Manifest, size int64, err error) {
	err = WriteWhole(j.file(), func(w io.Writer) error {
		count := &Counter{W: w}
		m, err = j.create(ctx, cfg, opts, count)
		size = count.N
		return err
	})
	return m, size, err
}

// end stores what became of the job, and deletes the parts of one that has no
// file.
func (j *Jobs) end(job *Job) {
	j.job = job
	entries, _ := os.ReadDir(j.dir)
	for _, e := range entries {
		if e.Name() != jobStateName && (e.Name() != jobFileName || job.State != JobDone) {
			_ = os.RemoveAll(filepath.Join(j.dir, e.Name()))
		}
	}
	if err := j.save(job); err != nil {
		log.L.Warn("backup_job_not_saved", "error", err.Error())
	}
}

func (j *Jobs) save(job *Job) error {
	raw, err := json.Marshal(job)
	if err != nil {
		return err
	}
	return WriteWhole(filepath.Join(j.dir, jobStateName), func(w io.Writer) error {
		_, err := w.Write(raw)
		return err
	})
}

func (j *Jobs) forget() {
	j.job = nil
	if j.expiry != nil {
		j.expiry.Stop()
	}
	if err := os.RemoveAll(j.dir); err != nil {
		log.L.Warn("backup_not_deleted", "path", j.dir, "error", err.Error())
	}
}

// expireLater deletes the file in time also when nobody looks.
func (j *Jobs) expireLater() {
	j.expiry = time.AfterFunc(j.job.ExpiresAt().Sub(j.now()), func() { j.Current() })
}

// Remove stops the job that runs, or deletes the one that is kept.
func (j *Jobs) Remove(ctx context.Context) error {
	j.mu.Lock()
	job := j.current()
	if job == nil {
		j.mu.Unlock()
		return ErrNoJobFile
	}
	if job.State != JobRunning {
		j.forget()
		j.mu.Unlock()
		return nil
	}
	j.stop()
	ended := j.ended
	j.mu.Unlock()
	select {
	case <-ended:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Open opens the file of the job with this id.
func (j *Jobs) Open(id string) (*os.File, *Job, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	job := j.current()
	if job == nil || job.ID != id || job.State != JobDone {
		return nil, nil, ErrNoJobFile
	}
	f, err := os.Open(j.file())
	return f, job, err
}

// Remember tells the server when it was last backed up, for the warning in the
// web UI.
func Remember(ctx context.Context, db *storage.DB, at time.Time, version string, size int64) error {
	return db.SetState(ctx, storage.StateLastBackup, storage.LastBackup{At: at, Version: version, Bytes: size})
}
