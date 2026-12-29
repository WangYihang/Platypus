package recording

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/desktoprec"
	"github.com/WangYihang/Platypus/internal/llm"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// castFile is the ending of the recording of a terminal. That of a desktop is a
// folder: see desktop.go.
const castFile = ".cast"

// contentTypes are the media types stored with every object, by its ending.
var contentTypes = map[string]string{
	castFile:                  "application/x-asciicast",
	packedEnding:              "application/zstd",
	desktoprec.PicturesEnding: "application/octet-stream",
	desktoprec.InputEnding:    "application/x-ndjson",
}

// uploadTimeout bounds one upload of a finished cast to the store.
const uploadTimeout = 5 * time.Minute

// uploadRetries is how many more times a failed upload is retried in
// the background (with doubling delays from uploadRetryDelay) before
// the cast is left in the spool for the next start's RecoverSpool.
const uploadRetries = 4

var uploadRetryDelay = 2 * time.Second

// Manager records sessions: Begin returns a Session that takes the output, and
// Finish completes the file and its row in the database.
//
// A live session is a local file in the spool, uploaded when it ends, as S3
// cannot append. RecoverSpool uploads what a crash left there. When recordings
// are off, Begin returns a Session that does nothing.
type Manager struct {
	db       *storage.DB
	objects  objstore.Store
	prefix   string // object key prefix, e.g. "recordings/"
	spool    string // local directory live casts are written to
	disabled bool
	// policy is the admin switch and retention window; nil
	// records always and keeps recordings forever.
	policy Policy

	// llm is the summariser client. Always non-nil (llm.FromEnv never
	// returns nil) but Available() is false unless an API key is
	// configured, which is the default — see summarise.go.
	llm *llm.Client
	// sem caps concurrent LLM calls.
	sem chan struct{}
	// pending has these, the uploads, and the desktops that are recorded: Wait
	// drains them at shutdown.
	pending pending

	// toPack has the recordings that ended here, and packing is held by the
	// one that is packed: see pack.go.
	toPack  chan string
	packing sync.Mutex
}

// New constructs a Manager storing casts as files in dir (a Local
// object store over dir, spooling under dir/.spool). enabled=false
// bypasses both the file and DB writes.
func New(db *storage.DB, dir string, enabled bool) *Manager {
	var store objstore.Store
	if dir != "" {
		if l, err := objstore.NewLocal(dir); err == nil {
			store = l
		}
	}
	return NewWithStore(db, store, "", filepath.Join(dir, ".spool"), enabled && store != nil)
}

// NewWithStore constructs a Manager storing finished casts in store
// under prefix (e.g. "recordings/"), spooling live ones in spoolDir.
func NewWithStore(db *storage.DB, store objstore.Store, prefix, spoolDir string, enabled bool) *Manager {
	return &Manager{
		db:       db,
		objects:  store,
		prefix:   prefix,
		spool:    spoolDir,
		disabled: !enabled || db == nil || store == nil || spoolDir == "",
		llm:      llm.FromEnv(),
		sem:      make(chan struct{}, maxConcurrentSummaries),
		toPack:   make(chan string, packWaiting),
	}
}

// WithLLM replaces the summariser client (by default built from the
// PLATYPUS_LLM_* env vars). The server passes one built from its
// resolved configuration so --llm-api-key-file and the config file
// apply. A nil client is ignored.
func (m *Manager) WithLLM(c *llm.Client) *Manager {
	if c != nil {
		m.llm = c
	}
	return m
}

// Policy supplies the admin settings recordings follow. The
// settings registry implements it; it is consulted on every use, so an
// edit applies without a restart.
type Policy interface {
	// RecordingEnabled reports whether new sessions are recorded.
	RecordingEnabled() bool
	// RecordingRetentionDays is how long finished recordings are
	// kept; 0 or less keeps them forever.
	RecordingRetentionDays() int
}

// WithPolicy makes the manager follow p's switch and retention window.
func (m *Manager) WithPolicy(p Policy) *Manager {
	m.policy = p
	return m
}

// Enabled reports whether a session begun now would be recorded: the
// manager can persist and recording is not turned off.
func (m *Manager) Enabled() bool {
	return !m.disabled && (m.policy == nil || m.policy.RecordingEnabled())
}

// RetentionDays is how many days finished recordings are kept; 0 keeps
// them forever.
func (m *Manager) RetentionDays() int {
	if m.policy == nil {
		return 0
	}
	return max(m.policy.RecordingRetentionDays(), 0)
}

// BeginInput captures the input parameters for a new recording.
// ProjectID, HostID, and StartedAt are required when recording is
// enabled. UserID, AgentID, Shell, Cols, Rows are best-effort.
type BeginInput struct {
	ProjectID string
	HostID    string
	AgentID   string
	UserID    string
	Username  string
	HostUser  string // as whom the shell runs, "" for the agent's own user
	Shell     string
	Title     string
	Cols      uint32
	Rows      uint32
	StartedAt time.Time
}

// Begin opens a new recording session. When the manager is disabled
// or recording is turned off it returns a no-op Session; otherwise it
// allocates an ID, opens the cast file, and inserts a row. Errors creating the file or row
// are returned verbatim — callers can choose to abort the shell or
// continue without persistence.
func (m *Manager) Begin(ctx context.Context, in BeginInput) (*Session, error) {
	if !m.Enabled() {
		return &Session{disabled: true}, nil
	}
	in.Cols, in.Rows = safeDim(in.Cols, 80), safeDim(in.Rows, 24)

	id, err := newID()
	if err != nil {
		return nil, err
	}
	relPath := id + castFile
	absPath := filepath.Join(m.spool, relPath)

	if in.StartedAt.IsZero() {
		in.StartedAt = time.Now().UTC()
	}

	w, err := NewWriter(absPath, Header{
		Version:   2,
		Width:     int(in.Cols),
		Height:    int(in.Rows),
		Timestamp: in.StartedAt.Unix(),
		Title:     in.Title,
		Command:   in.Shell,
		Typist:    in.Username,
	})
	if err != nil {
		return nil, err
	}

	if err := m.createRow(ctx, id, storage.RecordingOfTerminal, relPath, in); err != nil {
		_ = w.Close()
		_ = os.Remove(absPath)
		return nil, err
	}

	return &Session{
		manager: m,
		writer:  w,
		id:      id,
		absPath: absPath,
	}, nil
}

func (m *Manager) createRow(ctx context.Context, id, kind, file string, in BeginInput) error {
	return m.db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID:        id,
		Kind:      kind,
		ProjectID: in.ProjectID,
		HostID:    in.HostID,
		AgentID:   in.AgentID,
		UserID:    in.UserID,
		HostUser:  in.HostUser,
		Cols:      int(in.Cols),
		Rows:      int(in.Rows),
		Shell:     in.Shell,
		Title:     in.Title,
		FilePath:  file,
		Status:    storage.RecordingStatusRecording,
		StartedAt: in.StartedAt,
	})
}

// Session is the recording of one shell. Its methods may be called from
// several goroutines, and do nothing after Finish.
type Session struct {
	manager *Manager
	writer  *Writer
	id      string
	absPath string
	// disabled tags a no-op session (manager turned off). All
	// methods short-circuit.
	disabled bool

	mu       sync.Mutex
	finished bool
}

// ID returns the recording id (also the .cast filename stem). Empty
// for disabled sessions.
func (s *Session) ID() string {
	if s == nil || s.disabled {
		return ""
	}
	return s.id
}

// WriteOutput records bytes the agent emitted on stdout/stderr.
func (s *Session) WriteOutput(data []byte) {
	if s == nil || s.disabled || s.writer == nil {
		return
	}
	_ = s.writer.WriteOutput(data)
}

// WriteInput records what somebody typed.
func (s *Session) WriteInput(name string, data []byte) {
	if s == nil || s.disabled || s.writer == nil {
		return
	}
	_ = s.writer.WriteInput(name, data)
}

// WriteResize records a pty resize event.
func (s *Session) WriteResize(cols, rows uint32) {
	if s == nil || s.disabled || s.writer == nil {
		return
	}
	_ = s.writer.WriteResize(cols, rows)
}

// Finish closes the cast file and stamps the DB row. errMsg is the
// terminal failure reason (empty string for clean exits). Idempotent.
func (s *Session) Finish(ctx context.Context, errMsg string) {
	if s == nil || s.disabled {
		return
	}
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return
	}
	s.finished = true
	s.mu.Unlock()

	_, _, dur := s.writer.Stats()
	if err := s.writer.Close(); err != nil {
		log.L.Error("recording_failed", "id", s.id, "error", err.Error())
	}
	bytes, frames, _ := s.writer.Stats()
	if errMsg == "" {
		errMsg = s.writer.Missing()
	}

	// Re-stat the file in case a partial write left bytes behind we
	// didn't account for (mismatched buffering, etc.).
	if fi, err := os.Stat(s.absPath); err == nil {
		bytes = fi.Size()
	}

	// A clean session that captured nothing, a terminal opened and closed, is
	// nothing to play. A failed one without output stays: it shows that
	// something went wrong early.
	if errMsg == "" && frames == 0 {
		_ = os.Remove(s.absPath)
		_ = s.manager.db.TerminalRecordings().Delete(ctx, s.id)
		return
	}

	// Upload before stamping the row, so a finished row's cast is in
	// the store by the time anyone can ask for it. Deliberately not on
	// ctx: the terminal handler's context may already be gone.
	uploaded := s.manager.upload(s.id, s.absPath) == nil

	status := storage.RecordingStatusCompleted
	if errMsg != "" {
		status = storage.RecordingStatusFailed
	}
	endedAt := time.Now().UTC()
	_ = s.manager.db.TerminalRecordings().Finish(
		ctx, s.id, status, bytes, dur.Milliseconds(), frames, errMsg, endedAt,
	)

	// Only completed sessions get summarised. A failed one is usually
	// truncated mid-command, so the model would be describing an
	// accident rather than what the operator did. Returns immediately;
	// the work runs on its own context (see Manager.summarise).
	summarise := status == storage.RecordingStatusCompleted
	if !uploaded {
		s.manager.retryUpload(s.id, s.absPath, summarise)
		return
	}
	s.manager.packLater(s.id)
	if summarise {
		s.manager.summarise(s.id)
	}
}

// upload moves a finished spool file into the store and removes it. The file
// of a recording that was deleted meanwhile goes to neither.
func (m *Manager) upload(id, spoolPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), uploadTimeout)
	defer cancel()
	f, err := os.Open(spoolPath) //nolint:gosec // G304: <spool>/<random id> and one of our endings
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	name, err := filepath.Rel(m.spool, spoolPath)
	if err != nil {
		return err
	}
	key := m.prefix + filepath.ToSlash(name)
	if _, err := m.objects.Put(ctx, key, f, st.Size(), objstore.PutOptions{ContentType: contentTypes[filepath.Ext(name)]}); err != nil {
		log.L.Warn("recording_upload_failed", "id", id, "error", err.Error())
		return err
	}
	// Without a row its project was deleted while the session was open.
	if _, err := m.db.TerminalRecordings().Get(ctx, id); errors.Is(err, storage.ErrNotFound) {
		if err := m.objects.Delete(ctx, key); err != nil {
			return err
		}
	}
	_ = os.Remove(spoolPath)
	return nil
}

// retryUpload keeps trying a failed upload in the background. The
// cast stays in the spool until it succeeds; RecoverSpool picks up
// whatever is left at the next start.
func (m *Manager) retryUpload(id, spoolPath string, summarise bool) {
	m.pending.run(func() {
		delay := uploadRetryDelay
		for range uploadRetries {
			time.Sleep(delay)
			delay *= 2
			if m.upload(id, spoolPath) == nil {
				m.packLater(id)
				if summarise {
					m.summarise(id)
				}
				return
			}
		}
		log.L.Error("recording_upload_gave_up", "id", id, "spool", spoolPath,
			"hint", "the cast stays in the spool and is uploaded at the next server start")
	})
}

// RecoverSpool uploads casts a previous run left in the spool (the
// server stopped mid-session or could not reach the store). Their rows
// were already closed by MarkAbandoned or Finish. Returns how many
// casts were uploaded.
func (m *Manager) RecoverSpool() (int, error) {
	if m.disabled {
		return 0, nil
	}
	entries, err := os.ReadDir(m.spool)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, e := range entries {
		if objstore.CheckKey(e.Name()) != nil {
			continue
		}
		if e.IsDir() {
			files, err := m.recoverDesktop(e.Name())
			n += files
			errs = append(errs, err)
			continue
		}
		id, isCast := strings.CutSuffix(e.Name(), castFile)
		if !isCast || !e.Type().IsRegular() {
			continue
		}
		if err := m.upload(id, filepath.Join(m.spool, e.Name())); err != nil {
			errs = append(errs, err)
			continue
		}
		m.packLater(id)
		n++
	}
	return n, errors.Join(errs...)
}

// SpoolPath returns the local file the live session is written to.
// Empty for disabled sessions.
func (s *Session) SpoolPath() string {
	if s == nil || s.disabled {
		return ""
	}
	return s.absPath
}

// Key returns the object key of a recording's cast. Rows store the
// file name (<id>.cast, or <id>.cast.zst once it is packed); older rows may hold an absolute path under
// the old recordings directory, of which only the name is kept.
func (m *Manager) Key(rec *storage.TerminalRecording) (string, error) {
	if rec == nil || rec.FilePath == "" {
		return "", fmt.Errorf("recording has no cast file: %w", objstore.ErrNotExist)
	}
	name := path.Base(filepath.ToSlash(rec.FilePath))
	key := m.prefix + name
	if err := objstore.CheckKey(key); err != nil {
		return "", err
	}
	return key, nil
}

// DeleteFile removes the files of a recording from the store. A missing
// one is not an error — the row may be stamped without ever having
// been uploaded (Begin failure path).
func (m *Manager) DeleteFile(ctx context.Context, rec *storage.TerminalRecording) error {
	key, err := m.Key(rec)
	if errors.Is(err, objstore.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasSuffix(rec.FilePath, "/") {
		// Both, as it may be packed just now, or have been when it was copied to a bucket.
		plain := strings.TrimSuffix(key, packedEnding)
		return errors.Join(m.objects.Delete(ctx, plain), m.objects.Delete(ctx, plain+packedEnding))
	}
	files, err := m.filesOf(ctx, rec)
	for _, file := range files {
		err = errors.Join(err, m.objects.Delete(ctx, file.Key))
	}
	return err
}

// DeleteFiles removes the files of recordings whose rows are gone, a few at a
// time, and returns how many it could not remove; the log names them. After
// many failures it does not try the rest.
func (m *Manager) DeleteFiles(ctx context.Context, recs []*storage.TerminalRecording) int {
	const parallel, enough = 8, 20
	var left atomic.Int64
	var wg sync.WaitGroup
	next := make(chan *storage.TerminalRecording)
	for range min(parallel, len(recs)) {
		wg.Go(func() {
			for rec := range next {
				err := errNotTried
				if left.Load() < enough {
					err = m.DeleteFile(ctx, rec)
				}
				if err != nil {
					left.Add(1)
					log.L.Warn("recording_file_unlink_failed", "id", rec.ID, "error", err.Error())
				}
			}
		})
	}
	for _, rec := range recs {
		next <- rec
	}
	close(next)
	wg.Wait()
	return int(left.Load())
}

var errNotTried = errors.New("not tried, as too many others failed")

// newID returns a 16-byte hex string. URL- and filename-safe; matches
// the shape of other Platypus IDs.
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func safeDim(v, fallback uint32) uint32 {
	if v == 0 {
		return fallback
	}
	return v
}
