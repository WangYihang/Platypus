package plugin

import (
	"time"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
)

// SetReadRefusedObserver installs an observe-only callback that the look-only
// read check calls with each read it refuses (plugin, method, path, op class).
// Pass nil to clear it. Tests only.
func SetReadRefusedObserver(f func(plugin, method, path string, class lookonly.ReadClass)) {
	readRefused = f
}

// ProcAlwaysDeniedPath and ProcFDPath report whether a path is in the set the
// agent refuses to look at on a look-only host regardless of the table: the
// sensitive /proc entries, and /proc/<pid>/fd. Exposed so a test can tell an
// intended look refusal from a regression. Tests only.
func ProcAlwaysDeniedPath(p string) bool { return procAlwaysDenied.MatchString(p) }
func ProcFDPath(p string) bool           { return procFDPath.MatchString(p) }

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
