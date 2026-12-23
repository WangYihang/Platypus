package authn

import (
	"context"
	"crypto/x509"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/WangYihang/Platypus/internal/storage"
)

// CAPool caches parsed project-CA trust pools so an agent connect does constant parsing work regardless of how many
// projects exist.
//
// Each cached entry remembers the CA's cert PEM. A read re-fetches the
// one DB row (cheap, O(1)) and reuses the parsed *x509.CertPool when the
// PEM is unchanged; a CA created or rotated changes the PEM, so the next
// read reparses and refreshes the entry on its own. Explicit Invalidate
// is available for callers that want to drop an entry eagerly on write.
//
// So parses are proportional to CA writes, not to connects.
type CAPool struct {
	db *storage.DB

	mu        sync.RWMutex
	byProject map[string]caEntry

	// parses counts AppendCertsFromPEM invocations; tests assert it
	// stays flat across repeated connects.
	parses atomic.Int64
}

type caEntry struct {
	pem  string
	pool *x509.CertPool
}

// NewCAPool builds a cache backed by db. db may be nil (Project then
// returns an error).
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

// Invalidate drops the cached entry for projectID so the next Project
// reparses. Safe to call on a CA create / rotate; Project compares PEMs
// too, so this is belt-and-suspenders.
func (p *CAPool) Invalidate(projectID string) {
	p.mu.Lock()
	delete(p.byProject, projectID)
	p.mu.Unlock()
}

// ProjectCAFunc returns the trust pool holding exactly one project's
// CA, or storage.ErrNotFound when the project has none.
type ProjectCAFunc func(ctx context.Context, projectID string) (*x509.CertPool, error)

// ProjectCAFn adapts Project to the agent link handler's ProjectCAFunc.
func (p *CAPool) ProjectCAFn() ProjectCAFunc { return p.Project }

// ProjectCA returns the ProjectCAFunc the agent link uses: the trust
// pool for one project's CA. Backed by a fresh cache so repeated
// connects of the same project reparse nothing. Production shares one
// cache via NewCAPool.
func ProjectCA(db *storage.DB) ProjectCAFunc {
	return NewCAPool(db).ProjectCAFn()
}
