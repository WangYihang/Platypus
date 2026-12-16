package metrics

import (
	"context"
	"regexp"
	"sync"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Agent RPC results.
const (
	RPCOK             = "ok"
	RPCAppError       = "app_error"
	RPCTransportError = "transport_error"
	RPCAgentOffline   = "agent_offline"
)

// rpcPluginCall is the rpc_method label of generic plugin calls.
const rpcPluginCall = "plugin_call"

// ObserveAgentRPC records one server-to-agent RPC. rpcMethod is the
// typed RPC name (log.RPCMethodName); pc is the plugin call when the
// RPC is one, else nil. Offline calls are counted but not timed.
func ObserveAgentRPC(rpcMethod string, pc *v2pb.PluginCallRequest, result string, elapsed time.Duration) {
	if pc != nil {
		rpcMethod = rpcPluginCall
	}
	rpcCalls.WithLabelValues(rpcMethod, result).Inc()
	if result != RPCAgentOffline {
		rpcDuration.WithLabelValues(rpcMethod).Observe(elapsed.Seconds())
	}
	if pc == nil {
		return
	}
	plugin, method := plugins.labels(pc.GetPluginId(), pc.GetMethod())
	pluginCalls.WithLabelValues(plugin, method, result).Inc()
	if result != RPCAgentOffline {
		pluginDuration.WithLabelValues(plugin, method).Observe(elapsed.Seconds())
	}
}

// Plugin label bounds: plugins must be in the installed catalogue
// (SetPluginCatalogue), at most maxPlugins of them get their own
// label, and each keeps at most maxMethodsPerPlugin method labels;
// everything beyond is "other".
const (
	maxPlugins          = 256
	maxMethodsPerPlugin = 32
	maxUnknownCached    = 1024
	unknownPluginTTL    = time.Minute
	catalogueLookupTime = 2 * time.Second
)

// pluginIDPattern is the shape of a plugin id or export name. Values
// outside it are never used as labels.
var pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// PluginCatalogue reports whether pluginID is in the server's
// installed catalogue (system bundle or marketplace index).
type PluginCatalogue func(ctx context.Context, pluginID string) bool

type pluginLabeler struct {
	mu        sync.Mutex
	catalogue PluginCatalogue
	known     map[string]map[string]struct{} // plugin id -> admitted methods
	unknown   map[string]time.Time           // plugin id -> when the catalogue said no
}

var plugins = newPluginLabeler(nil)

func newPluginLabeler(c PluginCatalogue) *pluginLabeler {
	return &pluginLabeler{catalogue: c, known: map[string]map[string]struct{}{}, unknown: map[string]time.Time{}}
}

// SetPluginCatalogue installs the catalogue lookup that admits plugin
// ids as labels. Without one every plugin is labelled other.
func SetPluginCatalogue(c PluginCatalogue) {
	fresh := newPluginLabeler(c)
	plugins.mu.Lock()
	plugins.catalogue, plugins.known, plugins.unknown = fresh.catalogue, fresh.known, fresh.unknown
	plugins.mu.Unlock()
}

// labels maps a (plugin id, method) pair to bounded label values.
func (l *pluginLabeler) labels(pluginID, method string) (string, string) {
	if !pluginIDPattern.MatchString(pluginID) || !l.admit(pluginID) {
		return labelOther, labelOther
	}
	if !pluginIDPattern.MatchString(method) {
		return pluginID, labelOther
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	methods := l.known[pluginID]
	if _, ok := methods[method]; ok {
		return pluginID, method
	}
	if methods == nil || len(methods) >= maxMethodsPerPlugin {
		return pluginID, labelOther
	}
	methods[method] = struct{}{}
	return pluginID, method
}

// admit reports whether pluginID gets its own label. Known ids are
// cached for good; refusals are re-checked after unknownPluginTTL.
// The catalogue is consulted outside the lock.
func (l *pluginLabeler) admit(pluginID string) bool {
	l.mu.Lock()
	_, isKnown := l.known[pluginID]
	refusedAt, refused := l.unknown[pluginID]
	cat := l.catalogue
	full := len(l.known) >= maxPlugins
	l.mu.Unlock()
	switch {
	case isKnown:
		return true
	case cat == nil, full, refused && time.Since(refusedAt) < unknownPluginTTL:
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), catalogueLookupTime)
	ok := cat(ctx, pluginID)
	cancel()
	l.record(pluginID, ok)
	return ok
}

func (l *pluginLabeler) record(pluginID string, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !ok {
		if len(l.unknown) >= maxUnknownCached {
			l.unknown = map[string]time.Time{}
		}
		l.unknown[pluginID] = time.Now()
		return
	}
	delete(l.unknown, pluginID)
	if _, dup := l.known[pluginID]; !dup && len(l.known) < maxPlugins {
		l.known[pluginID] = map[string]struct{}{}
	}
}
