package authn

import (
	"context"
	"crypto/x509"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// CAPool caches parsed project-CA trust pools so an agent connect (or a
// mesh handshake) does constant parsing work regardless of how many
// projects exist.
//
// Each cached entry remembers the CA's cert PEM. A read re-fetches the
// one DB row (cheap, O(1)) and reuses the parsed *x509.CertPool when the
// PEM is unchanged; a CA created or rotated changes the PEM, so the next
// read reparses and refreshes the entry on its own. Explicit Invalidate
// is available for callers that want to drop an entry eagerly on write.
//
// Before #426 the agent link verified against a pool built from EVERY
// project CA, rebuilt (list projects + load + parse each) on every
// handshake. #426 moved the agent link to its own single project CA
// (Project); the all-projects pool (All) now only backs the mesh link
// handler. Both paths share this cache, so parses are proportional to
// CA writes, not to connects.
type CAPool struct {
	db *storage.DB

	mu        sync.RWMutex
	byProject map[string]caEntry
	// combined caches the all-projects pool (mesh path), rebuilt only
	// when the set of project CAs changes (sig mismatch).
	combined *combinedEntry

	// parses counts AppendCertsFromPEM invocations; tests assert it
	// stays flat across repeated connects.
	parses atomic.Int64
}

type caEntry struct {
	pem  string
	pool *x509.CertPool
}

type combinedEntry struct {
	sig  string
	pool *x509.CertPool
}

// NewCAPool builds a cache backed by db. db may be nil (All returns an
// empty pool, Project returns an error).
func NewCAPool(db *storage.DB) *CAPool {
	return &CAPool{db: db, byProject: map[string]caEntry{}}
}

// parse builds a one-CA pool from PEM, counting the parse.
func (p *CAPool) parse(pem string) (*x509.CertPool, bool) {
	p.parses.Add(1)
	pool := x509.NewCertPool()
	ok := pool.AppendCertsFromPEM([]byte(pem))
	return pool, ok
}

// Parses reports how many times a CA PEM has been parsed since the cache
// was built. Test-only accounting.
func (p *CAPool) Parses() int64 { return p.parses.Load() }

// Project returns the trust pool holding projectID's CA, reparsing only
// when the stored PEM changed since the last read. It passes through the
// storage error (e.g. ErrNotFound) when the project has no CA.
func (p *CAPool) Project(ctx context.Context, projectID string) (*x509.CertPool, error) {
	if p.db == nil {
		return nil, fmt.Errorf("project %s: no database", projectID)
	}
	ca, err := p.db.ProjectCA().Get(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if pool, ok := p.cached(projectID, ca.CertPEM); ok {
		return pool, nil
	}
	pool, ok := p.parse(ca.CertPEM)
	if !ok {
		return nil, fmt.Errorf("project %s: CA PEM does not parse", projectID)
	}
	p.store(projectID, ca.CertPEM, pool)
	return pool, nil
}

func (p *CAPool) cached(projectID, pem string) (*x509.CertPool, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	e, ok := p.byProject[projectID]
	if ok && e.pem == pem {
		return e.pool, true
	}
	return nil, false
}

func (p *CAPool) store(projectID, pem string, pool *x509.CertPool) {
	p.mu.Lock()
	p.byProject[projectID] = caEntry{pem: pem, pool: pool}
	p.mu.Unlock()
}

// Invalidate drops the cached entries for projectID so the next Project
// / All reparses. Safe to call on a CA create / rotate; the cache also
// self-refreshes (Project compares PEMs, All compares the set
// signature), so this is belt-and-suspenders.
func (p *CAPool) Invalidate(projectID string) {
	p.mu.Lock()
	delete(p.byProject, projectID)
	p.combined = nil
	p.mu.Unlock()
}

// All returns a pool trusting every project's CA. It caches the built
// pool and rebuilds (reparsing each CA) only when the set of project
// CAs changes, so repeated mesh handshakes parse nothing. Backs the
// mesh link handler, which admits a peer whose client cert chains to
// any project CA.
func (p *CAPool) All(ctx context.Context) *x509.CertPool {
	if p.db == nil {
		return x509.NewCertPool()
	}
	projects, err := p.db.Projects().List(ctx)
	if err != nil {
		log.Warn("agent link: list projects for CA pool: %v", err)
		return x509.NewCertPool()
	}
	type pemRow struct{ projID, pem string }
	var rows []pemRow
	var sig strings.Builder
	for _, proj := range projects {
		ca, err := p.db.ProjectCA().Get(ctx, proj.ID)
		if err != nil {
			// Normal for projects that haven't had a CA initialised
			// yet; only log at debug so startup isn't noisy.
			log.Debug("agent link: no CA for project %s: %v", proj.ID, err)
			continue
		}
		rows = append(rows, pemRow{proj.ID, ca.CertPEM})
		sig.WriteString(proj.ID)
		sig.WriteByte(0)
		sig.WriteString(ca.CertPEM)
		sig.WriteByte(0)
	}
	signature := sig.String()

	p.mu.RLock()
	cached := p.combined
	p.mu.RUnlock()
	if cached != nil && cached.sig == signature {
		return cached.pool
	}

	pool := x509.NewCertPool()
	for _, r := range rows {
		p.parses.Add(1)
		if !pool.AppendCertsFromPEM([]byte(r.pem)) {
			log.Warn("agent link: failed to parse CA PEM for project %s", r.projID)
		}
	}
	p.mu.Lock()
	p.combined = &combinedEntry{sig: signature, pool: pool}
	p.mu.Unlock()
	return pool
}

// CertPoolFunc returns the live project-CA pool. Passing a function
// rather than a *x509.CertPool lets the server swap pools at runtime
// when operators rotate a project CA without restarting the process.
// The mesh link handler takes one (ProjectPoolFn); the agent link
// verifies against the agent's own project CA (ProjectCAFunc).
type CertPoolFunc func() *x509.CertPool

// ProjectCAFunc returns the trust pool holding exactly one project's
// CA, or storage.ErrNotFound when the project has none.
type ProjectCAFunc func(ctx context.Context, projectID string) (*x509.CertPool, error)

// CertPoolFn adapts All to the mesh link handler's CertPoolFunc.
func (p *CAPool) CertPoolFn() CertPoolFunc {
	return func() *x509.CertPool { return p.All(context.Background()) }
}

// ProjectPoolFn adapts Project for one project to the mesh link
// handler's CertPoolFunc, so mesh peers chain to that project's CA
// only. It yields nil, which the handler refuses, when the CA cannot
// be loaded.
func (p *CAPool) ProjectPoolFn(projectID string) CertPoolFunc {
	return func() *x509.CertPool {
		pool, err := p.Project(context.Background(), projectID)
		if err != nil {
			return nil
		}
		return pool
	}
}

// ProjectCAFn adapts Project to the agent link handler's ProjectCAFunc.
func (p *CAPool) ProjectCAFn() ProjectCAFunc { return p.Project }

// ProjectsCAPool builds a CertPoolFunc over every project CA. Retained
// for the mesh link handler and existing callers; backed by a fresh
// cache. Production shares one cache via NewCAPool.
func ProjectsCAPool(db *storage.DB) CertPoolFunc {
	return NewCAPool(db).CertPoolFn()
}

// ProjectCA returns the ProjectCAFunc the agent link uses: the trust
// pool for one project's CA. Backed by a fresh cache so repeated
// connects of the same project reparse nothing. Production shares one
// cache via NewCAPool.
func ProjectCA(db *storage.DB) ProjectCAFunc {
	return NewCAPool(db).ProjectCAFn()
}
