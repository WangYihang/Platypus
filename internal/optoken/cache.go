package optoken

import (
	"container/list"
	"fmt"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// Verified is an authenticated token in the cache: the hash to compare the
// secret with, and the fields of its principal.
type Verified struct {
	TokenID  string
	Kind     Kind
	Hash     []byte // as stored — for cache-hit secret check
	Old      OldSecret
	UserID   string
	Username string // populated for user sessions; empty for token kinds that don't carry it
	Role     user.Role
	Scopes   []string
	// ScopesEnforced: a personal access token whose scopes bind on
	// every surface, not over MCP only (see storage.PAT).
	ScopesEnforced bool
	// AllProjects: a personal access token that works in every project of
	// its owner; else only in those of ProjectIDs.
	AllProjects bool
	ProjectIDs  []string
	// Addresses is where it may be used from; empty for anywhere.
	Addresses []string
	// MustSetUp: a user session whose owner must set up a second factor.
	MustSetUp bool
	// ProjectID is empty for user sessions; reserved for token kinds
	// that bind to a project.
	ProjectID string
	// ExpiresAt is the hard expiry; every kind carries it.
	ExpiresAt time.Time
	// IdleExpiresAt is the sliding-window expiry — populated for user
	// sessions; zero value for kinds without an idle window.
	IdleExpiresAt time.Time
}

// Limited says that the token works only in chosen projects.
func (v *Verified) Limited() bool { return v.Kind == KindPAT && !v.AllProjects }

// Mark is what is in front of its stored hash.
func (v *Verified) Mark() Mark {
	if v.Kind != KindPAT {
		return unmarked
	}
	return MarkFor(v.AllProjects, v.Addresses)
}

// Cache is a bounded LRU cache by token id, safe for concurrent use. Its TTL
// is short, as it bounds the harm of a missed Invalidate.
type Cache struct {
	mu    sync.Mutex
	cap   int
	ttl   time.Duration
	now   func() time.Time
	items map[string]*list.Element
	order *list.List // *cacheEntry; Front = most-recently-used
	gen   uint64     // counts the invalidations
}

type cacheEntry struct {
	id        string
	val       *Verified
	expiresAt time.Time
	from      map[string]struct{} // see FirstFrom
}

// NewCache returns a cache with the given capacity and per-entry TTL.
// Capacity ≤0 panics — that's a config bug, not a runtime condition.
func NewCache(capacity int, ttl time.Duration) *Cache {
	if capacity <= 0 {
		panic(fmt.Sprintf("optoken.NewCache: capacity must be > 0, got %d", capacity))
	}
	if ttl <= 0 {
		panic(fmt.Sprintf("optoken.NewCache: ttl must be > 0, got %v", ttl))
	}
	return &Cache{
		cap:   capacity,
		ttl:   ttl,
		now:   time.Now,
		items: make(map[string]*list.Element, capacity),
		order: list.New(),
	}
}

// WithClock injects a clock for deterministic TTL tests. Returns the
// receiver so it composes with NewCache. Production code never calls
// this — the default time.Now is what we want.
func (c *Cache) WithClock(now func() time.Time) *Cache {
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
	return c
}

// Get returns the cached Verified for id if present and not yet
// expired. A hit promotes the entry to most-recently-used. A
// TTL-expired entry is treated as a miss AND removed from the cache so
// Len() reflects only live entries.
func (c *Cache) Get(id string) (*Verified, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[id]
	if !ok {
		return nil, false
	}
	ent := el.Value.(*cacheEntry)
	if !c.now().Before(ent.expiresAt) {
		c.removeElement(el)
		return nil, false
	}
	c.order.MoveToFront(el)
	return ent.val, true
}

// Put inserts or replaces the entry for id with the given Verified.
// TTL is reset on each Put — a re-put behaves like a fresh insert. If
// the cache is at capacity, the least-recently-used entry is evicted.
func (c *Cache) Put(id string, v *Verified) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.put(id, v)
}

// put assumes the caller holds c.mu.
func (c *Cache) put(id string, v *Verified) {
	exp := c.now().Add(c.ttl)
	if el, ok := c.items[id]; ok {
		ent := el.Value.(*cacheEntry)
		ent.val = v
		ent.expiresAt = exp
		ent.from = nil
		c.order.MoveToFront(el)
		return
	}
	ent := &cacheEntry{id: id, val: v, expiresAt: exp}
	el := c.order.PushFront(ent)
	c.items[id] = el
	if c.order.Len() > c.cap {
		c.removeElement(c.order.Back())
	}
}

// FirstFrom says whether the entry of id has not been used from client yet, and
// notes that it is now.
func (c *Cache) FirstFrom(id, client string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[id]
	if !ok {
		return false
	}
	ent := el.Value.(*cacheEntry)
	if _, seen := ent.from[client]; seen {
		return false
	}
	if ent.from == nil {
		ent.from = map[string]struct{}{}
	}
	ent.from[client] = struct{}{}
	return true
}

// Generation is for PutSince: take it before reading the database.
func (c *Cache) Generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// PutSince is Put, unless anything was invalidated since gen: v may then be
// from before that change, and the next request reads it again.
func (c *Cache) PutSince(gen uint64, id string, v *Verified) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen == gen {
		c.put(id, v)
	}
}

// Invalidate drops the entry for id. Safe to call on missing keys.
// Synchronous — when this returns, no subsequent Get for id will hit.
func (c *Cache) Invalidate(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	if el, ok := c.items[id]; ok {
		c.removeElement(el)
	}
}

// InvalidateMatching drops every entry whose value match selects and
// returns how many it dropped. Synchronous like Invalidate. Used for
// revocations that name a user or a role rather than one token id
// (admin password reset, role change, user delete); O(n) in the
// cache size, which is fine for these rare admin writes.
func (c *Cache) InvalidateMatching(match func(*Verified) bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	n := 0
	for el := c.order.Front(); el != nil; {
		next := el.Next()
		if match(el.Value.(*cacheEntry).val) {
			c.removeElement(el)
			n++
		}
		el = next
	}
	return n
}

// InvalidateAll drops every entry. Used in tests and on signing-key
// rotation (every cached principal must be re-verified against the new
// state).
func (c *Cache) InvalidateAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.items = make(map[string]*list.Element, c.cap)
	c.order.Init()
}

// Len returns the number of live entries. Only meaningful for
// metrics / tests; not part of the verifier hot path.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// removeElement assumes the caller holds c.mu.
func (c *Cache) removeElement(el *list.Element) {
	ent := el.Value.(*cacheEntry)
	c.order.Remove(el)
	delete(c.items, ent.id)
}
