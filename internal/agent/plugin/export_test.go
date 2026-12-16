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
