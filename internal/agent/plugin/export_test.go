package plugin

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
