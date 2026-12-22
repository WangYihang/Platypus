package plugin

import (
	"context"
	"runtime/debug"
	"time"
)

// Unloading (#562).
//
// A loaded plugin holds about 1 MB of machine code, and 2 MB for each
// instance, or up to max_memory_mb: the memory of an instance never
// shrinks. So one that nobody used for idleInstancesAfter gives up its
// instances, which take less than 1 ms to make, and after idleUnloadAfter
// the machine code too: the next call compiles it again, about 0.1 s. The
// clock runs only while no call or stream is in flight, however long that
// one takes.
//
// A plugin stays loaded when it could lose something: when it asks for
// one instance (resources.max_instances: 1, the way to keep state in
// wasm memory), and while an instance still has a child process or a
// connection open.
const (
	idleInstancesAfter = 15 * time.Second
	idleUnloadAfter    = 5 * time.Minute
)

// unloadWhenIdle makes the pool unload after d without a call, and give
// up its instances before that.
func (p *instancePool) unloadWhenIdle(d time.Duration) {
	p.idleAfter = d
	p.instancesTimer = time.AfterFunc(time.Hour, func() { p.freeIdle(false) })
	p.instancesTimer.Stop()
	p.instancesAfter = min(idleInstancesAfter, d)
	// The first call sets the time; until then there is nothing to unload.
	p.idleTimer = time.AfterFunc(time.Hour, func() {
		if p.unload() {
			// An idle agent makes no garbage, so Go would not collect
			// and return this for minutes.
			debug.FreeOSMemory()
		}
	})
	p.idleTimer.Stop()
}

// idleClockLocked starts the clock when the last call ended, and stops
// it for good when the pool closed.
func (p *instancePool) idleClockLocked() {
	switch {
	case p.idleTimer == nil:
	case p.closed:
		p.stopIdleClockLocked()
	case p.inUse == 0:
		p.instancesTimer.Reset(p.instancesAfter)
		p.idleTimer.Reset(p.idleAfter)
	}
}

func (p *instancePool) stopIdleClockLocked() {
	if p.idleTimer != nil {
		p.instancesTimer.Stop()
		p.idleTimer.Stop()
	}
}

// unload frees the instances and the compiled module.
func (p *instancePool) unload() bool { return p.freeIdle(true) }

// freeIdle frees the instances, and with code the compiled module too,
// unless a call is in flight, and says whether it did. It takes every slot first: a call
// that begins meanwhile waits for the end of this, then makes a new
// instance.
func (p *instancePool) freeIdle(code bool) bool {
	if p.idleTimer == nil {
		return false
	}
	taken := p.takeAllSlots()
	defer func() {
		for range taken {
			<-p.slots
		}
	}()
	p.mu.Lock()
	if taken < p.max || p.closed || p.holdsHandlesLocked() {
		if code {
			p.idleClockLocked()
		}
		p.mu.Unlock()
		return false
	}
	idle := p.idle
	p.idle = nil
	for _, inst := range idle {
		delete(p.all, inst)
	}
	p.mu.Unlock()
	for _, inst := range idle {
		inst.close(context.Background())
	}
	if code && p.onClose != nil {
		p.onClose(context.Background())
	}
	return true
}

// takeAllSlots takes the free slots, without waiting for the others.
func (p *instancePool) takeAllSlots() (taken int) {
	for taken < p.max {
		select {
		case p.slots <- struct{}{}:
			taken++
		default:
			return taken
		}
	}
	return taken
}

func (p *instancePool) holdsHandlesLocked() bool {
	for _, inst := range p.idle {
		if inst.pctx.holdsHandles() {
			return true
		}
	}
	return false
}

// holdsHandles says whether a call left a process or connection open
// for a later one.
func (pctx *pluginCtx) holdsHandles() bool {
	pctx.processMu.Lock()
	n := len(pctx.processHandles)
	pctx.processMu.Unlock()
	pctx.netMu.Lock()
	defer pctx.netMu.Unlock()
	return n+len(pctx.netHandles) > 0
}
