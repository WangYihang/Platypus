package api

import (
	"sync"
	"time"
)

// The rate limit of the RPCs to agents, exec and fs/*: it bounds what a stolen
// session or token can do to the hosts of a project, and lets ordinary use and
// small loops through. It is by principal, so that a busy script does not slow
// down a person.

type rpcRateConfig struct {
	burst  int           // max tokens that can accumulate
	rate   time.Duration // duration per added token (10/s ⇒ 100ms)
	maxKey int           // memory cap; LRU-by-update beyond this
}

var defaultRPCRateConfig = rpcRateConfig{
	burst:  30,
	rate:   100 * time.Millisecond,
	maxKey: 4096,
}

type rpcThrottle struct {
	mu   sync.Mutex
	cfg  rpcRateConfig
	now  func() time.Time
	keys map[string]*rpcBucket
}

type rpcBucket struct {
	tokens    float64
	lastFill  time.Time
	updatedAt time.Time
}

// memberNameRateConfig limits adding project members by user name: 20 at
// once, then one a minute, enough to fill a team and too slow to guess
// names.
var memberNameRateConfig = rpcRateConfig{burst: 20, rate: time.Minute, maxKey: 4096}

// tunnelConnectRateConfig limits connecting tunnels from one address, right
// code or not: 60 at once, then one a second.
var tunnelConnectRateConfig = rpcRateConfig{burst: 60, rate: time.Second, maxKey: 4096}

// refusalRateConfig gives an address one record of each kind of refusal in 10
// minutes.
var refusalRateConfig = rpcRateConfig{burst: 1, rate: 10 * time.Minute, maxKey: 4096}

// setupRateConfig limits refused attempts to set the server up: 60 at once, far
// more than a person mistypes, then one in 10 seconds.
var setupRateConfig = rpcRateConfig{burst: 60, rate: 10 * time.Second, maxKey: 4096}

// displayRateConfig gives the link of a display 30 requests a minute, seven
// times what one display needs.
var displayRateConfig = rpcRateConfig{burst: 30, rate: 2 * time.Second, maxKey: 4096}

// wrongDisplayRateConfig limits wrong links of displays from one address: 60 at
// once, then one in 10 seconds.
var wrongDisplayRateConfig = rpcRateConfig{burst: 60, rate: 10 * time.Second, maxKey: 4096}

// addressThrottle is a throttle by address (addressBlock).
type addressThrottle struct{ t *rpcThrottle }

func (a addressThrottle) Allow(ip string) bool               { return a.t.Allow(addressBlock(ip)) }
func (a addressThrottle) RetryAfter(ip string) time.Duration { return a.t.RetryAfter(addressBlock(ip)) }

// FirstRefusal returns an operations.Deps.FirstRefusal with a memory of its own.
func FirstRefusal() func(kind, ip string) bool {
	t := newThrottle(refusalRateConfig)
	return func(kind, ip string) bool { return t.Allow(kind + " " + addressBlock(ip)) }
}

func newRPCThrottle() *rpcThrottle { return newThrottle(defaultRPCRateConfig) }

func newThrottle(cfg rpcRateConfig) *rpcThrottle {
	return &rpcThrottle{
		cfg:  cfg,
		now:  time.Now,
		keys: make(map[string]*rpcBucket),
	}
}

// Allow consumes one token from the bucket for `key`, refilling
// based on wall-clock since the last call. Returns false when the
// bucket is empty — the caller should respond with 429 and not
// invoke the underlying RPC.
func (rt *rpcThrottle) Allow(key string) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	now := rt.now()
	b, ok := rt.keys[key]
	if !ok {
		// Cap memory: best-effort LRU-by-update eviction.
		if len(rt.keys) >= rt.cfg.maxKey {
			var oldestK string
			var oldestT time.Time
			first := true
			for k, v := range rt.keys {
				if first || v.updatedAt.Before(oldestT) {
					oldestK, oldestT = k, v.updatedAt
					first = false
				}
			}
			delete(rt.keys, oldestK)
		}
		b = &rpcBucket{tokens: float64(rt.cfg.burst), lastFill: now}
		rt.keys[key] = b
	}
	// Refill since lastFill.
	elapsed := now.Sub(b.lastFill)
	if elapsed > 0 && rt.cfg.rate > 0 {
		add := float64(elapsed) / float64(rt.cfg.rate)
		b.tokens += add
		if b.tokens > float64(rt.cfg.burst) {
			b.tokens = float64(rt.cfg.burst)
		}
		b.lastFill = now
	}
	b.updatedAt = now

	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// RetryAfter is how long until key has a token again; 0 when it has one.
func (rt *rpcThrottle) RetryAfter(key string) time.Duration {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	b, ok := rt.keys[key]
	if !ok || b.tokens >= 1 {
		return 0
	}
	return max(0, time.Duration((1-b.tokens)*float64(rt.cfg.rate))-rt.now().Sub(b.lastFill))
}

// RPCThrottle is the shared throttle instance the operations draw on
// (operations.Deps.Limiter: one budget per user across REST and MCP).
// Lives on RBAC so every route group's operations share it.
func (r *RBAC) RPCThrottle() *rpcThrottle {
	if r.rpcThrottle == nil {
		r.rpcThrottle = newRPCThrottle()
	}
	return r.rpcThrottle
}
