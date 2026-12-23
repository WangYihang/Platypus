package plugin

import "time"

// OpenDirStreams reports how many filesystem-order directory listings
// the plugin holds open; zero whenever no call is in flight.
func (r *Registry) OpenDirStreams(pluginID string) int {
	r.mu.RLock()
	l, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok || l.pool == nil {
		return 0
	}
	n := 0
	l.pool.forEach(func(pctx *pluginCtx) { n += pctx.dirStreams.openCount() })
	return n
}

// SetProcRootForTest makes pluginID's fs.read host calls read dir in
// place of /proc (see pluginCtx.procRoot). Call it before the plugin
// serves any call.
func (r *Registry) SetProcRootForTest(pluginID, dir string) {
	r.mu.RLock()
	l, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return
	}
	l.pctx.procRoot = dir
	l.pool.forEach(func(pctx *pluginCtx) { pctx.procRoot = dir })
}

// SetIdleUnloadForTest changes how long pluginID, and what is installed
// from now on, stays loaded without a call. Call it while pluginID
// serves none.
func (r *Registry) SetIdleUnloadForTest(pluginID string, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.options.IdleUnload = d
	if l, ok := r.plugins[pluginID]; ok {
		l.pool.mu.Lock()
		l.pool.idleAfter = d
		l.pool.idleClockLocked()
		l.pool.mu.Unlock()
	}
}

// CompiledForTest says whether pluginID's machine code is in memory.
func (r *Registry) CompiledForTest(pluginID string) bool {
	r.mu.RLock()
	l := r.plugins[pluginID]
	r.mu.RUnlock()
	l.compileMu.Lock()
	defer l.compileMu.Unlock()
	return l.compiled != nil
}
