package backup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// IncomingState is how far an Incoming backup is.
type IncomingState string

// States of an Incoming backup.
const (
	IncomingUploading IncomingState = "uploading"
	IncomingChecking  IncomingState = "checking"
	// IncomingReady: it can be restored.
	IncomingReady IncomingState = "ready"
	// IncomingRestoring: the server stops, restores and starts again.
	IncomingRestoring IncomingState = "restoring"
	IncomingFailed    IncomingState = "failed"
)

// PartSize is how much of the file comes in one request; the last part is
// smaller.
const PartSize = 8 << 20

const (
	incomingDirName    = workPrefix + "restore"
	incomingFileName   = "upload"
	incomingResultName = "result.json"

	// incomingIdle ends an upload that nobody goes on with.
	incomingIdle = time.Hour
)

// databaseTime ends the work on a database that has something without an end in
// it. Building all of a real one of 3 GB anew took a minute. Only tests change it.
var databaseTime = time.Hour

// Errors of Incoming.
var (
	ErrRestoring  = errors.New("a backup is being restored")
	ErrNoIncoming = errors.New("this upload has ended: another one took its place, or nobody went on with it")
	ErrNotReady   = errors.New("the backup is not ready for this")
)

// PositionError means that a part does not start where the last one ended.
type PositionError struct{ Received int64 }

func (e *PositionError) Error() string {
	return fmt.Sprintf("the next part starts at %d", e.Received)
}

// IncomingStatus is what the page shows of an Incoming backup.
type IncomingStatus struct {
	State          IncomingState
	Size, Received int64
	// About is known once the password was right, also of a refused backup.
	About *Manifest
	// Hosts and Users are known once it is ready.
	Hosts, Users int
	// Problem and Err say why it failed; a wrong password can be given again.
	Problem Problem
	Err     string
}

// Incoming is a backup that a new server gets from the web UI and restores.
// There is one at a time, and whoever has its key goes on with it. It is only
// for SQLite, so there is one server and this is in memory.
type Incoming struct {
	cfg *config.Options
	dir string

	mu        sync.Mutex
	cur       *incoming
	restoring bool
	confirmed chan struct{}
	done      *Restored
	now       func() time.Time
}

type incoming struct {
	IncomingStatus
	key      [sha256.Size]byte
	password string // until the file is unpacked
	prepared *Prepared
	usedAt   time.Time
	ctx      context.Context
	stop     context.CancelFunc
	busy     sync.WaitGroup // what still uses the files
}

// incomingResult is what a restore tells the server that starts after it.
type incomingResult struct {
	Key     [sha256.Size]byte `json:"key"`
	Err     string            `json:"error,omitempty"`
	Problem Problem           `json:"problem,omitempty"`
	Version string            `json:"version"`
	At      time.Time         `json:"at"`
}

// NewIncoming takes over how a restore just before this start ended.
func NewIncoming(cfg *config.Options) *Incoming {
	in := &Incoming{cfg: cfg, dir: filepath.Join(cfg.DataDir, incomingDirName), confirmed: make(chan struct{}), now: time.Now}
	raw, err := os.ReadFile(filepath.Join(in.dir, incomingResultName))
	_ = os.RemoveAll(in.dir)
	var res incomingResult
	if err != nil || json.Unmarshal(raw, &res) != nil {
		return in
	}
	if res.Err != "" {
		in.cur = in.newOne(0, res.Key)
		in.cur.State, in.cur.Problem, in.cur.Err = IncomingFailed, res.Problem, res.Err
		return in
	}
	in.done = &Restored{Manifest: Manifest{Version: res.Version, At: res.At}}
	return in
}

// JustRestored is what the server restored right before it started, or nil.
func (in *Incoming) JustRestored() *Restored { return in.done }

// Supported reports whether the server can restore by itself: with PostgreSQL
// pg_restore has to.
func (in *Incoming) Supported() bool { return storage.IsSQLite(in.cfg.DatabaseDSN()) }

// Restoring reports whether the server is about to be replaced.
func (in *Incoming) Restoring() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.restoring
}

// Confirmed is closed when the server has to stop and call Finish.
func (in *Incoming) Confirmed() <-chan struct{} { return in.confirmed }

func (in *Incoming) newOne(size int64, key [sha256.Size]byte) *incoming {
	u := &incoming{IncomingStatus: IncomingStatus{State: IncomingUploading, Size: size}, key: key, usedAt: in.now()}
	u.ctx, u.stop = context.WithCancel(context.Background())
	return u
}

// Start begins an upload of size bytes and returns its key. It takes the place
// of the one before.
func (in *Incoming) Start(size int64) (key string, err error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if !in.Supported() {
		return "", ErrPostgres
	}
	if size <= 0 {
		return "", refuse(ProblemNotABackup, "the file is empty")
	}
	for in.cur != nil && !in.restoring { // drop lets others in meanwhile
		in.drop()
	}
	if in.restoring {
		return "", ErrRestoring
	}
	// The file, and what comes out of it, which is at least as large.
	if err := freeFor(in.cfg.DataDir, 2*uint64(size)+keepFree); err != nil {
		return "", err
	}
	if err := os.MkdirAll(in.dir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(in.file(), nil, 0o600); err != nil {
		return "", err
	}
	key = rand.Text()
	u := in.newOne(size, sha256.Sum256([]byte(key)))
	in.cur = u
	in.dropWhenIdle(u)
	return key, nil
}

func (in *Incoming) file() string { return filepath.Join(in.dir, incomingFileName) }

func (in *Incoming) dropWhenIdle(u *incoming) {
	time.AfterFunc(incomingIdle, func() {
		in.mu.Lock()
		defer in.mu.Unlock()
		if in.cur != u || in.restoring {
			return
		}
		if u.State != IncomingChecking && in.now().Sub(u.usedAt) >= incomingIdle {
			in.drop()
			return
		}
		in.dropWhenIdle(u)
	})
}

// drop ends the upload and deletes its files. What is still running gives up
// at once, as its context has ended.
func (in *Incoming) drop() {
	if u := in.cur; u != nil {
		u.stop()
		in.cur = nil
		in.mu.Unlock()
		u.busy.Wait()
		in.mu.Lock()
	}
	if in.cur == nil {
		_ = os.RemoveAll(in.dir)
	}
}

// find returns the upload with this key.
func (in *Incoming) find(key string) (*incoming, error) {
	// The hash is compared, so the time tells nothing about the key.
	if in.cur == nil || in.cur.key != sha256.Sum256([]byte(key)) {
		return nil, ErrNoIncoming
	}
	in.cur.usedAt = in.now()
	return in.cur, nil
}

// Status is that of the upload with this key.
func (in *Incoming) Status(key string) (*IncomingStatus, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	u, err := in.find(key)
	if err != nil {
		return nil, err
	}
	st := u.IncomingStatus
	return &st, nil
}

// Write adds a part. One that was sent twice gets a PositionError, which says
// where to go on.
func (in *Incoming) Write(key string, offset int64, part []byte) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	u, err := in.find(key)
	switch {
	case err != nil:
		return err
	case u.State != IncomingUploading:
		return ErrNotReady
	case offset != u.Received, len(part) == 0, int64(len(part)) != min(PartSize, u.Size-u.Received):
		return &PositionError{Received: u.Received}
	}
	f, err := os.OpenFile(in.file(), os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteAt(part, offset)
	if err := errors.Join(err, f.Close()); err != nil {
		in.fail(u, err)
		return nil
	}
	u.Received += int64(len(part))
	in.checkIfWhole(u)
	return nil
}

// Unlock tries the password on the first part, and so tells before the rest is
// sent whether this server can restore the backup.
func (in *Incoming) Unlock(key, password string) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	u, err := in.find(key)
	if err != nil {
		return err
	}
	if u.State != IncomingUploading || u.About != nil || u.Received < min(PartSize, u.Size) {
		return ErrNotReady
	}
	// Under the lock: each try takes a lot of memory.
	about, err := in.look(password)
	u.About = about
	if err != nil {
		in.fail(u, err)
		return nil
	}
	u.password, u.Problem, u.Err = password, "", ""
	in.checkIfWhole(u)
	return nil
}

// look returns what the backup is of also when this server cannot use it.
func (in *Incoming) look(password string) (*Manifest, error) {
	cfg, err := in.config()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(in.file())
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := newReader(f, func() (string, error) { return password, nil })
	if err != nil {
		return nil, err
	}
	_, err = checkManifest(cfg, layoutOf(cfg), b.about, true)
	return &b.about, err
}

// config is that of the server, with the key that it may have made itself.
func (in *Incoming) config() (*config.Options, error) {
	cfg := *in.cfg
	var err error
	cfg.CAKEK, err = cryptobox.KEK()
	return &cfg, err
}

// fail notes why. Only a password can be given again.
func (in *Incoming) fail(u *incoming, err error) {
	u.Problem, u.Err = ProblemOf(err), err.Error()
	if u.Problem == ProblemPassword {
		return
	}
	u.State, u.password = IncomingFailed, ""
	_ = os.RemoveAll(in.dir)
	log.L.Warn("restore_refused", "problem", string(u.Problem), "error", u.Err)
}

func (in *Incoming) checkIfWhole(u *incoming) {
	if u.Received < u.Size || u.About == nil {
		return
	}
	u.State = IncomingChecking
	password := u.password
	u.password = ""
	u.busy.Go(func() {
		p, hosts, users, err := in.check(u.ctx, password)
		in.mu.Lock()
		defer in.mu.Unlock()
		switch {
		case in.cur != u: // dropped meanwhile
			if p != nil {
				p.Discard()
			}
		case err != nil:
			in.fail(u, err)
		default:
			_ = os.Remove(in.file())
			u.State, u.prepared, u.Hosts, u.Users = IncomingReady, p, hosts, users
		}
	})
}

// check unpacks the whole file and opens its database.
func (in *Incoming) check(ctx context.Context, password string) (p *Prepared, hosts, users int, err error) {
	cfg, err := in.config()
	if err != nil {
		return nil, 0, 0, err
	}
	f, err := os.Open(in.file())
	if err != nil {
		return nil, 0, 0, err
	}
	defer func() { _ = f.Close() }()
	opts := RestoreOptions{Password: func() (string, error) { return password, nil }, Replace: true, WorkDir: in.dir, Running: true}
	p, err = Prepare(ctx, cfg, opts, f)
	if err != nil {
		return nil, 0, 0, err
	}
	err = inDatabaseTime(ctx, func(ctx context.Context) error {
		hosts, users, err = p.tryDatabase(ctx)
		return err
	})
	if err == nil && users == 0 {
		err = refuse(ProblemEmpty, "the backup is of a server without accounts")
	}
	if err != nil {
		p.Discard()
		return nil, 0, 0, err
	}
	return p, hosts, users, nil
}

func inDatabaseTime(ctx context.Context, work func(context.Context) error) error {
	ctx, stop := context.WithTimeout(ctx, databaseTime)
	defer stop()
	err := work(ctx)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return refuse(ProblemDamaged, "the database of the backup could not be opened within %s", databaseTime)
	}
	return err
}

// tryDatabase brings the unpacked database to this version, as the start of the
// server would: what fails there fails here, before anything is replaced.
func (p *Prepared) tryDatabase(ctx context.Context) (hosts, users int, err error) {
	kek := p.cfg.CAKEK
	if p.writeKEK {
		raw, err := os.ReadFile(filepath.Join(p.work, filepath.FromSlash(keysPrefix), kekName))
		if err != nil {
			return 0, 0, fmt.Errorf("%w (%v)", ErrDamaged, err)
		}
		kek = strings.TrimSpace(string(raw))
	}
	db, err := storage.OpenContext(ctx, filepath.Join(p.work, databaseName))
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		err = errors.Join(err, db.Close())
		if st, statErr := os.Stat(filepath.Join(p.work, databaseName+"-wal")); err == nil && statErr == nil && st.Size() > 0 {
			err = errors.New("the database of the backup was not closed cleanly") // only the file itself is restored
		}
	}()
	if err := checkKeyOpens(ctx, db, kek); err != nil {
		return 0, 0, fmt.Errorf("%w (%v)", ErrDamaged, err)
	}
	if users, err = db.Users().Count(ctx); err != nil {
		return 0, 0, err
	}
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts WHERE archived_at IS NULL`).Scan(&hosts)
	return hosts, users, err
}

// Confirm has the server restore the backup.
func (in *Incoming) Confirm(key string) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	u, err := in.find(key)
	if err != nil {
		return err
	}
	if u.State != IncomingReady {
		return ErrNotReady
	}
	u.State, in.restoring = IncomingRestoring, true
	close(in.confirmed)
	return nil
}

// Cancel ends the upload with this key.
func (in *Incoming) Cancel(key string) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.restoring {
		return ErrRestoring
	}
	if _, err := in.find(key); err != nil {
		return err
	}
	in.drop()
	return nil
}

// Discard ends any upload: the server got its first account.
func (in *Incoming) Discard() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if !in.restoring {
		in.drop()
	}
}

// Finish restores the confirmed backup. The server has stopped and closed its
// database; refused is why it must not be replaced after all. The next start
// tells the page how it went.
func (in *Incoming) Finish(ctx context.Context, refused error) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	u := in.cur
	err := refused
	var done *Restored
	if err == nil {
		done, err = u.prepared.Apply(ctx)
	}
	res := incomingResult{Key: u.key, Version: u.About.Version, At: u.About.At}
	if err != nil {
		res.Err, res.Problem = err.Error(), ProblemOf(err)
	} else {
		log.L.Info("backup_restored", "version", res.Version, "made_at", res.At, "old_data", done.Aside)
	}
	u.prepared.Discard()
	raw, jsonErr := json.Marshal(res)
	return errors.Join(err, jsonErr, WriteWhole(filepath.Join(in.dir, incomingResultName), func(w io.Writer) error {
		_, err := w.Write(raw)
		return err
	}))
}
