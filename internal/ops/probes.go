package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

// Probe status values in the JSON bodies.
const (
	StatusOK   = "ok"
	StatusFail = "fail"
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
}

// NewProbes returns readiness probes over checks.
func NewProbes(checks ...Check) *Probes {
	return &Probes{checks: checks, timeout: DefaultCheckTimeout, lastFail: map[string]bool{}}
}

// Ready runs every check (each under its own timeout) and reports.
func (p *Probes) Ready(ctx context.Context) Report {
	rep := Report{Status: StatusOK, Checks: make(map[string]CheckResult, len(p.checks))}
	for _, c := range p.checks {
		cctx, cancel := context.WithTimeout(ctx, p.timeout)
		err := c.Fn(cctx)
		cancel()
		p.noteTransition(c.Name, err)
		if err != nil {
			rep.Status = StatusFail
			rep.Checks[c.Name] = CheckResult{Status: StatusFail, Error: err.Error()}
			continue
		}
		rep.Checks[c.Name] = CheckResult{Status: StatusOK}
	}
	return rep
}

func (p *Probes) noteTransition(name string, err error) {
	p.mu.Lock()
	was := p.lastFail[name]
	p.lastFail[name] = err != nil
	p.mu.Unlock()
	switch {
	case err != nil && !was:
		log.L.Warn("readyz.check_failed", "check", name, "error", err.Error())
	case err == nil && was:
		log.L.Info("readyz.check_recovered", "check", name)
	}
}

// ServeHTTP answers /readyz: 200 when every check passes, 503
// otherwise, with the per-check report as JSON either way.
func (p *Probes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rep := p.Ready(r.Context())
	code := http.StatusOK
	if rep.Status != StatusOK {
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
// frequent probes cannot hammer the disk.
func DataDirCheck(dir string, ttl time.Duration) Check {
	return Check{Name: "data_dir", Fn: Cached(ttl, func(context.Context) error {
		return probeWritable(dir)
	})}
}

func probeWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".readyz-*")
	if err != nil {
		log.L.Debug("readyz.data_dir_create_failed", "error", err.Error())
		return errors.New("data dir not writable")
	}
	name := f.Name()
	_, werr := f.Write([]byte{'1'})
	cerr := f.Close()
	rerr := os.Remove(name)
	if err := errors.Join(werr, cerr, rerr); err != nil {
		log.L.Debug("readyz.data_dir_write_failed", "error", err.Error())
		return errors.New("data dir not writable")
	}
	return nil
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
