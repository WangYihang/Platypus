package plugin

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Instance pool (#429).
//
// Each plugin is compiled once (extism.CompiledPlugin) and served by a
// small pool of wasm instances made from it, so a long call or stream
// (a folder archive, a large download, a sys-files scan) holds one
// instance while short calls (stat, list_dir) take another. extism
// instances are not goroutine-safe, so an instance runs one call at a
// time; the pool hands each call or stream its own.
//
// Size. A plugin gets up to defaultMaxInstances instances, one with
// streams up to MaxManifestInstances, or its manifest's
// resources.max_instances (1 = every call and stream on
// one instance, the behaviour before pooling, for plugins that keep
// global state in wasm memory). Both are then capped so
// instances × resources.max_memory_mb stays within poolMemoryBudgetMB:
// wazero's memory limit is per instance, so a plugin's linear memory
// never exceeds max(max_memory_mb, poolMemoryBudgetMB). Instances are
// created lazily, and a plugin nobody uses is unloaded (pool_idle.go).
//
// A stream holds its instance for as long as it lasts, a terminal for
// days. So streams together leave one instance for calls, if there are
// two or more.
//
// Per-instance state. Every instance has its own pluginCtx (see
// pluginCtx.forInstance) for the state a host function keeps for the
// call in flight: the active stream, the directory walk handles of
// host_fs_listdir_page (#413), the correlation id host_log stamps
// (#418), and the process / TCP handle tables. The rest is shared by
// the plugin's instances and safe for concurrent use: the log ring,
// the KV store (file per key, atomic rename), the browse snapshot
// store (#414), and the capability grant.
//
// Failure. An instance whose call fails is closed, not returned to
// the pool: a trap, a timeout (wazero closes the module when the call's
// context ends) or a guest error can leave wasm memory in a state the
// next call must not see. The next acquire makes a fresh instance.
//
// Close. Reload, upgrade and uninstall close the pool: new acquires
// fail, idle instances close at once, and close waits up to
// poolDrainTimeout (or its context) for busy instances to finish. Any
// still running then have their child processes and connections
// reaped and the runtime closed under them.
const (
	defaultMaxInstances = 4 // of a plugin without streams
	poolMemoryBudgetMB  = 512
	poolDrainTimeout    = 30 * time.Second
)

// errPoolClosed is returned by acquire once the plugin is being
// unloaded (reload, upgrade, uninstall).
var errPoolClosed = errors.New("plugin_unloading")

// PoolWaitBuckets are the upper bounds (seconds) of the pool wait
// histogram PoolStats reports.
var PoolWaitBuckets = []float64{.0001, .001, .01, .05, .1, .5, 1, 5, 30}

// poolSize is the instance cap for a manifest: max_instances (or the
// default), lowered to fit the memory budget, never below 1.
func poolSize(m *pluginbundle.Manifest) int {
	n := defaultMaxInstances
	if len(m.Streams) > 0 {
		n = pluginbundle.MaxManifestInstances
	}
	if m.Resources.MaxInstances > 0 {
		n = int(m.Resources.MaxInstances)
	}
	if mb := m.Resources.MaxMemoryMB; mb > 0 {
		n = min(n, int(poolMemoryBudgetMB/mb))
	}
	return max(n, 1)
}

// instance is one wasm instance of a plugin and its host-side state.
type instance struct {
	plugin *extism.Plugin
	pctx   *pluginCtx
	stream bool // serves a stream: release gives back its place
}

type instanceCtxKey struct{}

// call runs one wasm export on this instance. The context carries the
// instance's pluginCtx so the shared host functions find this
// instance's state (see pluginCtx.route).
func (i *instance) call(ctx context.Context, method string, input []byte) ([]byte, error) {
	ctx = context.WithValue(ctx, instanceCtxKey{}, i.pctx)
	return callWasm(ctx, i.pctx, func(ctx context.Context) ([]byte, error) {
		_, out, err := i.plugin.CallWithContext(ctx, method, input)
		return out, err
	})
}

// close reaps what the instance's calls left behind and frees it.
func (i *instance) close(ctx context.Context) {
	i.pctx.reapProcessHandles()
	i.pctx.reapNetHandles()
	if i.plugin != nil {
		_ = i.plugin.Close(ctx)
	}
}

// instancePool hands out a plugin's instances, one call at a time each.
type instancePool struct {
	max   int
	slots chan struct{} // one token per instance in use or being made
	done  chan struct{} // closed by close: acquires stop waiting
	// streams has one token per stream, in use or waiting for its slot.
	streams chan struct{}

	newInstance func(ctx context.Context) (*instance, error)
	onClose     func(ctx context.Context) // frees the compiled module

	mu        sync.Mutex
	idle      []*instance
	all       map[*instance]struct{} // idle and in use
	inUse     int
	closed    bool
	drained   chan struct{} // closed once closed and nothing is in use
	drainDone bool
	// See pool_idle.go. A pool without timers never unloads.
	instancesAfter, idleAfter time.Duration
	instancesTimer, idleTimer *time.Timer
	recent                    *recentPools

	waitCounts []uint64 // per PoolWaitBuckets bound, not cumulative
	waitCount  uint64
	waitSum    float64
}

func newInstancePool(size int, newInstance func(context.Context) (*instance, error), onClose func(context.Context)) *instancePool {
	return &instancePool{
		max:         size,
		slots:       make(chan struct{}, size),
		done:        make(chan struct{}),
		streams:     make(chan struct{}, max(size-1, 1)),
		newInstance: newInstance,
		onClose:     onClose,
		all:         map[*instance]struct{}{},
		drained:     make(chan struct{}),
		waitCounts:  make([]uint64, len(PoolWaitBuckets)+1),
	}
}

// acquire returns an instance for one call, making one when none is
// idle and the pool is below its cap, else waiting for one to be
// released (or ctx to end, or the pool to close). The caller must
// release it.
func (p *instancePool) acquire(ctx context.Context) (*instance, error) {
	return p.acquireSince(ctx, time.Now())
}

// acquireStream is acquire for a stream, which first waits for its place
// among the streams.
func (p *instancePool) acquireStream(ctx context.Context) (*instance, error) {
	start := time.Now()
	if err := p.wait(ctx, p.streams); err != nil {
		return nil, err
	}
	inst, err := p.acquireSince(ctx, start)
	if err != nil {
		<-p.streams
		return nil, err
	}
	inst.stream = true
	return inst, nil
}

// wait puts a token into places.
func (p *instancePool) wait(ctx context.Context, places chan struct{}) error {
	select {
	case places <- struct{}{}:
		return nil
	default:
	}
	select {
	case places <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for instance: %w", ctx.Err())
	case <-p.done:
		return errPoolClosed
	}
}

func (p *instancePool) acquireSince(ctx context.Context, start time.Time) (*instance, error) {
	p.recent.use(p)
	if err := p.wait(ctx, p.slots); err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.observeWaitLocked(time.Since(start))
	if p.closed {
		p.mu.Unlock()
		<-p.slots
		return nil, errPoolClosed
	}
	p.inUse++
	p.stopIdleClockLocked()
	if n := len(p.idle); n > 0 {
		inst := p.idle[n-1]
		p.idle = p.idle[:n-1]
		p.mu.Unlock()
		return inst, nil
	}
	p.mu.Unlock()

	inst, err := p.newInstance(context.WithoutCancel(ctx))
	p.mu.Lock()
	if err == nil && !p.closed {
		p.all[inst] = struct{}{}
		p.mu.Unlock()
		return inst, nil
	}
	if err == nil {
		err = errPoolClosed
	}
	p.inUse--
	p.checkDrainedLocked()
	p.mu.Unlock()
	<-p.slots
	if inst != nil {
		inst.close(context.Background())
	}
	return nil, err
}

// release returns inst to the pool. discard (the call failed), a closed
// pool or worn memory (pool_worn.go) closes it instead.
func (p *instancePool) release(inst *instance, discard bool) {
	if inst.stream {
		inst.stream = false
		defer func() { <-p.streams }()
	}
	p.mu.Lock()
	p.inUse--
	keep := !discard && !p.closed && (p.idleTimer == nil || !inst.worn())
	if keep {
		p.idle = append(p.idle, inst)
	} else {
		delete(p.all, inst)
	}
	p.checkDrainedLocked()
	p.mu.Unlock()
	<-p.slots
	if !keep {
		inst.close(context.Background())
	}
}

// do runs fn on an instance and releases it, discarding the instance
// when fn fails.
func (p *instancePool) do(ctx context.Context, fn func(*instance) error) error {
	return p.run(ctx, p.acquire, fn)
}

// doStream is do for a stream.
func (p *instancePool) doStream(ctx context.Context, fn func(*instance) error) error {
	return p.run(ctx, p.acquireStream, fn)
}

func (p *instancePool) run(ctx context.Context, acquire func(context.Context) (*instance, error), fn func(*instance) error) error {
	inst, err := acquire(ctx)
	if err != nil {
		return fmt.Errorf("instantiate: %w", err)
	}
	discard := true
	defer func() { p.release(inst, discard) }()
	err = fn(inst)
	discard = err != nil
	return err
}

func (p *instancePool) checkDrainedLocked() {
	p.idleClockLocked()
	if p.closed && p.inUse == 0 && !p.drainDone {
		p.drainDone = true
		close(p.drained)
	}
}

// close stops the pool: acquires fail from now on, idle instances are
// closed, and busy ones get until ctx ends or poolDrainTimeout to
// finish; whatever still runs is then reaped and the compiled runtime
// closed under it. Idempotent.
func (p *instancePool) close(ctx context.Context) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	close(p.done)
	idle := p.idle
	p.idle = nil
	for _, inst := range idle {
		delete(p.all, inst)
	}
	p.checkDrainedLocked()
	p.mu.Unlock()

	for _, inst := range idle {
		inst.close(ctx)
	}
	wait, cancel := context.WithTimeout(ctx, poolDrainTimeout)
	defer cancel()
	select {
	case <-p.drained:
	case <-wait.Done():
		p.mu.Lock()
		busy := make([]*instance, 0, len(p.all))
		for inst := range p.all {
			busy = append(busy, inst)
		}
		p.mu.Unlock()
		log.L.Warn("plugin.pool.drain_timeout", "busy_instances", len(busy))
		for _, inst := range busy {
			inst.pctx.reapProcessHandles()
			inst.pctx.reapNetHandles()
		}
	}
	if p.onClose != nil {
		p.onClose(context.WithoutCancel(ctx))
	}
}

// forEach calls fn with every live instance's pluginCtx.
func (p *instancePool) forEach(fn func(*pluginCtx)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for inst := range p.all {
		fn(inst.pctx)
	}
}

func (p *instancePool) observeWaitLocked(d time.Duration) {
	s := d.Seconds()
	i := 0
	for i < len(PoolWaitBuckets) && s > PoolWaitBuckets[i] {
		i++
	}
	p.waitCounts[i]++
	p.waitCount++
	p.waitSum += s
}

// PoolStats is one plugin's instance pool, for metrics.
type PoolStats struct {
	PluginID string
	// Max is the instance cap; Instances the live ones (idle or in
	// use); InUse those serving a call or stream.
	Max, Instances, InUse int
	// WaitBuckets are cumulative counts per PoolWaitBuckets bound;
	// WaitCount and WaitSum cover every acquire.
	WaitBuckets []uint64
	WaitCount   uint64
	WaitSum     float64
}

func (p *instancePool) stats(pluginID string) PoolStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := PoolStats{
		PluginID:    pluginID,
		Max:         p.max,
		Instances:   len(p.all),
		InUse:       p.inUse,
		WaitBuckets: make([]uint64, len(PoolWaitBuckets)),
		WaitCount:   p.waitCount,
		WaitSum:     p.waitSum,
	}
	var cum uint64
	for i := range PoolWaitBuckets {
		cum += p.waitCounts[i]
		st.WaitBuckets[i] = cum
	}
	return st
}

// PoolStats reports every loaded plugin's instance pool.
func (r *Registry) PoolStats() []PoolStats {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]PoolStats, 0, len(r.plugins))
	for _, l := range r.plugins {
		if l.pool != nil {
			out = append(out, l.pool.stats(l.id))
		}
	}
	return out
}
