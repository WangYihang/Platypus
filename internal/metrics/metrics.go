// Package metrics holds the platypus-server Prometheus metrics.
//
// The metric vectors are package-level so hot paths (HTTP middleware,
// agent RPCs, resumable segments) record without any wiring; they are
// exposed only through a registry built by Register, never through
// the client library's global default registry.
//
// Label cardinality is bounded by construction: HTTP routes are gin
// route templates, methods/results/reasons come from fixed sets, and
// plugin ids / methods pass through a capped labeler. No metric is
// labelled by host, agent id or request path. docs/observability.md
// lists every family.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/WangYihang/Platypus/internal/objstore"
)

const namespace = "platypus"

// Label value used when a value falls outside the bounded set.
const labelOther = "other"

// Latency buckets for calls that cross to an agent (RPCs, plugin
// calls): a few ms on a LAN up to minutes for long plugin work.
var agentCallBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120}

var (
	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "http", Name: "requests_total",
		Help: "HTTP requests served by the public listener, by gin route template, method and status code.",
	}, []string{"route", "method", "code"})
	httpDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace, Subsystem: "http", Name: "request_duration_seconds",
		Help:    "HTTP request latency by gin route template and method. Protocol upgrades (WebSocket) are not observed.",
		Buckets: prometheus.DefBuckets,
	}, []string{"route", "method"})
	httpInFlight = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "http", Name: "requests_in_flight",
		Help: "HTTP requests currently being served, including open WebSocket connections.",
	})

	agentConnects = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "agent_link", Name: "connects_total",
		Help: "Agent link attempts by outcome: ok, pending, rejected, denied, error, handshake_failed.",
	}, []string{"result"})
	agentDisconnects = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "agent_link", Name: "disconnects_total",
		Help: "Established agent links that ended, by reason: peer_closed, server_closed, error.",
	}, []string{"reason"})
	agentDisplaced = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "agent_link", Name: "displaced_total",
		Help: "Agent links replaced by a newer link from the same agent.",
	})

	rpcCalls = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "agent_rpc", Name: "calls_total",
		Help: "Server-to-agent RPCs by RPC method and result: ok, app_error, transport_error, agent_offline.",
	}, []string{"rpc_method", "result"})
	rpcDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace, Subsystem: "agent_rpc", Name: "duration_seconds",
		Help:    "Server-to-agent RPC latency by RPC method (agent_offline calls excluded).",
		Buckets: agentCallBuckets,
	}, []string{"rpc_method"})

	pluginCalls = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "plugin", Name: "calls_total",
		Help: "Plugin calls dispatched to agents by plugin id, method and result. Plugins outside the installed catalogue are labelled other.",
	}, []string{"plugin", "method", "result"})
	pluginDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace, Subsystem: "plugin", Name: "call_duration_seconds",
		Help:    "Plugin call latency by plugin id and method (agent_offline calls excluded).",
		Buckets: agentCallBuckets,
	}, []string{"plugin", "method"})

	resumableSegments = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "resumable", Name: "segments_total",
		Help: "Resumable job segments run, by outcome: ok, agent_offline, plugin_error, transient_error, refused.",
	}, []string{"outcome"})
	resumableFailed = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "resumable", Name: "jobs_failed_total",
		Help: "Resumable jobs the runner moved to the failed state.",
	})

	dbQueryDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace, Subsystem: "db", Name: "query_duration_seconds",
		Help:    "Latency of the server's own probe and metrics queries against SQLite, by query.",
		Buckets: []float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5},
	}, []string{"query"})
)

// staticCollectors are the package-level families every server
// registry carries. A collector may be registered with several
// registries, so tests can build fresh ones.
func staticCollectors() []prometheus.Collector {
	return append([]prometheus.Collector{
		httpRequests, httpDuration, httpInFlight,
		agentConnects, agentDisconnects, agentDisplaced,
		rpcCalls, rpcDuration, pluginCalls, pluginDuration,
		resumableSegments, resumableFailed, dbQueryDuration,
	}, append(append(append(logCollectors(), clusterCollectors()...), inventoryCollectors()...), objstore.Collectors()...)...)
}

// Fixed label sets, pre-created at init so the hot path never builds
// a child and the series exist (at zero) from the first scrape.
var (
	connectResults    = []string{"ok", "pending", "rejected", "denied", "error", "handshake_failed"}
	disconnectReasons = []string{"peer_closed", "server_closed", "error"}
	segmentOutcomes   = []string{"ok", "agent_offline", "plugin_error", "transient_error", "refused"}

	connectChildren    = preCreate(agentConnects, connectResults)
	disconnectChildren = preCreate(agentDisconnects, disconnectReasons)
	segmentChildren    = preCreate(resumableSegments, segmentOutcomes)
)

func preCreate(vec *prometheus.CounterVec, values []string) map[string]prometheus.Counter {
	out := make(map[string]prometheus.Counter, len(values)+1)
	for _, v := range values {
		out[v] = vec.WithLabelValues(v)
	}
	out[labelOther] = vec.WithLabelValues(labelOther)
	return out
}

func pick(children map[string]prometheus.Counter, v string) prometheus.Counter {
	if c, ok := children[v]; ok {
		return c
	}
	return children[labelOther]
}

// AgentConnect counts one agent link attempt. result is the welcome
// status (ok, pending, rejected, denied, error) or handshake_failed.
func AgentConnect(result string) { pick(connectChildren, result).Inc() }

// AgentDisconnect counts one established link ending. reason is one
// of peer_closed, server_closed, error.
func AgentDisconnect(reason string) { pick(disconnectChildren, reason).Inc() }

// AgentDisplaced counts a link replaced by a newer one.
func AgentDisplaced() { agentDisplaced.Inc() }

// ResumableSegment counts one segment by outcome and, when the
// segment left the job failed, one failed job.
func ResumableSegment(outcome string, jobFailed bool) {
	pick(segmentChildren, outcome).Inc()
	if jobFailed {
		resumableFailed.Inc()
	}
}
