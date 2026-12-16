package api

import (
	"context"
	"sync"
	"time"
)

// latestVersionTTL is how long the upgrade summary reuses the agent
// version read from the release manifest. The summary is polled by
// every open Fleet page; a manifest read can be an object-store or
// network round trip. A newly published release shows within this.
const latestVersionTTL = 30 * time.Second

// versionCache remembers one string for ttl. Concurrent callers on a
// miss wait for a single fetch instead of each reading the manifest.
type versionCache struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	value   string
	fetched time.Time
	valid   bool
}

func newVersionCache(ttl time.Duration) *versionCache {
	return &versionCache{ttl: ttl, now: time.Now}
}

// get returns the cached value, calling fetch when it is missing or
// older than ttl.
func (c *versionCache) get(ctx context.Context, fetch func(context.Context) string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.valid && c.now().Sub(c.fetched) < c.ttl {
		return c.value
	}
	c.value, c.fetched, c.valid = fetch(ctx), c.now(), true
	return c.value
}
