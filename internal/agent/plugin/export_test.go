package plugin

// OpenDirStreams reports how many filesystem-order directory listings
// the plugin holds open; zero whenever no call is in flight.
func (r *Registry) OpenDirStreams(pluginID string) int {
	r.mu.RLock()
	l, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok || l.pctx == nil {
		return 0
	}
	return l.pctx.dirStreams.openCount()
}
