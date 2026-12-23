package api

import (
	"sync"
	"time"
)

// L3: a token-bucket rate limiter for the high-impact agent RPC
// surface (/api/v1/projects/:pid/agents/:agent_id/exec, /fs/*).
// Without it, a compromised session or future scoped token can drive an unlimited
// rate of shell commands / file writes against every host in the
// project — DoS by design. The default bucket (30 burst, 10/s
// refill) lets normal interactive usage and small loops through
// while capping sustained churn.
//
// Keying is per-principal so a noisy CI script on its own token can't
// starve a human admin sharing the project. Per-(principal, agent)
// would be tighter but creates a 2D map; one-dimensional keying
// matches the practical attack model (a single compromised
// credential).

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
