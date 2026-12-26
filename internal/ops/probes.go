package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

// Probe status values in the JSON bodies.
const (
	StatusOK   = "ok"
	StatusFail = "fail"
	// StatusDegraded: not everything works, but the server is of more use than
	// no server, so it stays ready.
	StatusDegraded = "degraded"
)

// DefaultCheckTimeout bounds each readiness check.
const DefaultCheckTimeout = 2 * time.Second

// Check is one readiness check. Fn's error text is returned to the
// caller of /readyz, so it must not carry paths, addresses or
// secrets: say what is wrong, log the details.
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
}

// degraded is the error of a check that leaves the server ready.
type degraded struct{ error }

// Degraded makes err leave a server ready that passed the check before. One
// that never did has just started, and fails: it is of no use yet.
func Degraded(err error) error { return degraded{err} }

// CheckResult is one check's entry in the /readyz body.
type CheckResult struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Report is the /readyz body.
type Report struct {
	Status string                 `json:"status"`
	Checks map[string]CheckResult `json:"checks"`
}

// Probes runs the readiness checks. Safe for concurrent use.
type Probes struct {
	checks  []Check
	timeout time.Duration

	mu       sync.Mutex
	lastFail map[string]bool // logs only on transitions
	passed   map[string]bool // at least once
}

// NewProbes returns readiness probes over checks.
func NewProbes(checks ...Check) *Probes {
	return &Probes{checks: checks, timeout: DefaultCheckTimeout, lastFail: map[string]bool{}, passed: map[string]bool{}}
}

// Ready runs every check (each under its own timeout) and reports.
func (p *Probes) Ready(ctx context.Context) Report {
	rep := Report{Status: StatusOK, Checks: make(map[string]CheckResult, len(p.checks))}
	for _, c := range p.checks {
		res := p.run(ctx, c)
		rep.Checks[c.Name] = res
		if res.Status != StatusOK && rep.Status != StatusFail {
			rep.Status = res.Status
		}
	}
	return rep
}

// Run runs the check called name; one that there is not fails.
func (p *Probes) Run(ctx context.Context, name string) CheckResult {
	for _, c := range p.checks {
		if c.Name == name {
			return p.run(ctx, c)
		}
	}
	return CheckResult{Status: StatusFail, Error: "no such check"}
}

func (p *Probes) run(ctx context.Context, c Check) CheckResult {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	err := c.Fn(ctx)
	passedBefore := p.noteTransition(c.Name, err)
	if err == nil {
		return CheckResult{Status: StatusOK}
	}
	status := StatusFail
	if _, ok := errors.AsType[degraded](err); ok && passedBefore {
		status = StatusDegraded
	}
	return CheckResult{Status: status, Error: err.Error()}
}

// noteTransition reports whether the check passed at least once.
func (p *Probes) noteTransition(name string, err error) (passed bool) {
	p.mu.Lock()
	was := p.lastFail[name]
	p.lastFail[name] = err != nil
	p.passed[name] = p.passed[name] || err == nil
	passed = p.passed[name]
	p.mu.Unlock()
	switch {
	case err != nil && !was:
		log.L.Warn("readyz.check_failed", "check", name, "error", err.Error())
	case err == nil && was:
		log.L.Info("readyz.check_recovered", "check", name)
	}
	return passed
}

// ServeHTTP answers /readyz: 200 when no check fails, 503
// otherwise, with the per-check report as JSON either way.
func (p *Probes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rep := p.Ready(r.Context())
	code := http.StatusOK
	if rep.Status == StatusFail {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, rep)
}

// LivezHandler answers /livez (and /healthz): the process is up and
// serving HTTP. It checks nothing else, so a slow dependency never
// gets the process restarted.
func LivezHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": StatusOK})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Pinger is the database handle DBCheck needs (*sql.DB satisfies it).
type Pinger interface {
	PingContext(ctx context.Context) error
}

// DBCheck pings the database.
func DBCheck(db Pinger) Check {
	return Check{Name: "database", Fn: func(ctx context.Context) error {
		if err := db.PingContext(ctx); err != nil {
			log.L.Debug("readyz.database_ping_failed", "error", err.Error())
			return errors.New("database unreachable")
		}
		return nil
	}}
}

// SchemaVersioner reports the database's applied schema version.
type SchemaVersioner interface {
	SchemaVersion(ctx context.Context) (int64, error)
}

// ContractReader is optionally implemented by a SchemaVersioner: the
// oldest schema version a server must know to run on the database
// (its contract migrations, #438).
type ContractReader interface {
	SchemaRequires(ctx context.Context) (int64, error)
}

// MigrationsCheck requires the database to be at least at schema
// version want. A newer schema is fine during a rolling upgrade (the
// next release applied its additive migrations), unless one of its
// contract migrations needs a server newer than this one.
func MigrationsCheck(db SchemaVersioner, want int64) Check {
	return Check{Name: "migrations", Fn: func(ctx context.Context) error {
		got, err := db.SchemaVersion(ctx)
		if err != nil {
			log.L.Debug("readyz.schema_version_failed", "error", err.Error())
			return errors.New("schema version unreadable")
		}
		if got < want {
			return fmt.Errorf("schema at version %d, want %d", got, want)
		}
		if cr, ok := db.(ContractReader); ok && got > want {
			req, err := cr.SchemaRequires(ctx)
			if err != nil {
				log.L.Debug("readyz.schema_contracts_failed", "error", err.Error())
				return errors.New("schema contracts unreadable")
			}
			if req > want {
				return fmt.Errorf("schema needs a server that knows version %d, this one knows %d", req, want)
			}
		}
		return nil
	}}
}

// DataDirCheck requires dir to accept a new file. The probe creates
// and removes a small temp file; the result is cached for ttl so
// frequent probes cannot hammer the disk. A disk that gets full leaves the server
// ready.
func DataDirCheck(dir string, ttl time.Duration) Check {
	return Check{Name: "data_dir", Fn: Cached(ttl, func(context.Context) error {
		return probeWritable(dir)
	})}
}

func probeWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".readyz-*")
	if err != nil {
		log.L.Debug("readyz.data_dir_create_failed", "error", err.Error())
		return notWritable(err)
	}
	name := f.Name()
	_, werr := f.Write([]byte{'1'})
	cerr := f.Close()
	rerr := os.Remove(name)
	if err := errors.Join(werr, cerr, rerr); err != nil {
		log.L.Debug("readyz.data_dir_write_failed", "error", err.Error())
		return notWritable(err)
	}
	return nil
}

// DataDirFull is the error of DataDirCheck when there is no room.
const DataDirFull = "the disk of the data dir is full"

func notWritable(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return Degraded(errors.New(DataDirFull))
	}
	return errors.New("data dir not writable")
}

// Cached wraps fn so its result is reused for ttl. Concurrent callers
// during a refresh wait for it rather than running fn again.
func Cached(ttl time.Duration, fn func(context.Context) error) func(context.Context) error {
	var (
		mu   sync.Mutex
		at   time.Time
		last error
	)
	return func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		if !at.IsZero() && time.Since(at) < ttl {
			return last
		}
		last = fn(ctx)
		at = time.Now()
		return last
	}
}
