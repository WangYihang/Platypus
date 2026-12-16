// Package agentmetrics is the platypus-agent's optional Prometheus
// surface: Go runtime and process metrics, link state, and plugin
// call counts, served on the agent's ops listener (--metrics-listen,
// off by default, loopback only unless --metrics-allow-remote).
//
// Labels are bounded: link states and attempt results are fixed sets,
// and plugin labels only ever carry ids of plugins installed on this
// agent and methods their manifest declares (a call the registry
// refuses as not installed / not declared is labelled other).
package agentmetrics

import (
	"context"
	"runtime"
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	pluginrt "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/ops"
)

const namespace = "platypus_agent"

const labelOther = "other"

// Metrics holds the agent's collectors and the registry serving them.
type Metrics struct {
	Registry *prometheus.Registry

	linkState    map[link.ClientState]prometheus.Gauge
	attempts     map[string]prometheus.Counter
	pluginCalls  *prometheus.CounterVec
	pluginTiming *prometheus.HistogramVec
}

// New builds the agent metrics on a fresh private registry.
func New(version string) *Metrics {
	m := &Metrics{Registry: ops.NewRegistry()}
	stateVec := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "link", Name: "state",
		Help: "1 for the agent's current link state (disconnected, connecting, connected), 0 for the others.",
	}, []string{"state"})
	attemptVec := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "link", Name: "attempts_total",
		Help: "Link attempts to the server by result: ok, pending, rejected, denied, error.",
	}, []string{"result"})
	m.pluginCalls = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "plugin", Name: "calls_total",
		Help: "Plugin calls served by this agent by plugin id, method and result (ok, error).",
	}, []string{"plugin", "method", "result"})
	m.pluginTiming = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace, Subsystem: "plugin", Name: "call_duration_seconds",
		Help:    "Plugin call latency on this agent by plugin id and method.",
		Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60},
	}, []string{"plugin", "method"})
	info := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace, Name: "build_info",
		Help: "Always 1; labels carry the agent build version and Go version.",
	}, []string{"version", "go_version"})
	info.WithLabelValues(version, runtime.Version()).Set(1)

	m.linkState = make(map[link.ClientState]prometheus.Gauge, len(link.ClientStates))
	for _, s := range link.ClientStates {
		m.linkState[s] = stateVec.WithLabelValues(string(s))
	}
	m.attempts = make(map[string]prometheus.Counter, len(link.AttemptResults))
	for _, r := range link.AttemptResults {
		m.attempts[r] = attemptVec.WithLabelValues(r)
	}
	m.SetLinkState(link.StateDisconnected)
	m.Registry.MustRegister(stateVec, attemptVec, m.pluginCalls, m.pluginTiming, info)
	return m
}

// SetLinkState makes s the current link state.
func (m *Metrics) SetLinkState(s link.ClientState) {
	for state, g := range m.linkState {
		if state == s {
			g.Set(1)
		} else {
			g.Set(0)
		}
	}
}

// LinkAttempt counts one link attempt by result.
func (m *Metrics) LinkAttempt(result string) {
	if c, ok := m.attempts[result]; ok {
		c.Inc()
	}
}

// LinkObserver hooks the metrics into the link package.
func (m *Metrics) LinkObserver() link.ClientObserver {
	return link.ClientObserver{State: m.SetLinkState, Attempt: m.LinkAttempt}
}

// Auditor wraps next so every plugin call is also counted.
func (m *Metrics) Auditor(next pluginrt.Auditor) pluginrt.Auditor {
	return func(rec pluginrt.AuditRecord) {
		m.ObservePluginCall(rec)
		if next != nil {
			next(rec)
		}
	}
}

// ObservePluginCall records one plugin call from its audit record.
func (m *Metrics) ObservePluginCall(rec pluginrt.AuditRecord) {
	plugin, method := rec.PluginID, rec.Method
	if refusedBeforeDispatch(rec.Error) {
		// The id / method were never matched against an installed
		// plugin: do not let a caller mint label values.
		plugin, method = labelOther, labelOther
	}
	result := "ok"
	if rec.Error != "" {
		result = "error"
	}
	m.pluginCalls.WithLabelValues(plugin, method, result).Inc()
	m.pluginTiming.WithLabelValues(plugin, method).Observe(float64(rec.ElapsedMS) / 1000)
}

// refusedBeforeDispatch reports registry refusals for a plugin id or
// method the agent does not have (see Registry.Invoke).
func refusedBeforeDispatch(errText string) bool {
	return strings.HasPrefix(errText, "plugin_not_installed") ||
		strings.HasPrefix(errText, "method_not_declared") ||
		errText == "plugin_disabled"
}

// Serve starts the ops listener on addr (empty = off) serving
// /metrics and /livez until ctx ends.
func (m *Metrics) Serve(ctx context.Context, addr string) error {
	ln, err := ops.Listen(addr)
	if err != nil || ln == nil {
		return err
	}
	go func() {
		if err := ops.Serve(ctx, ln, ops.NewMux(m.Registry, nil)); err != nil {
			log.L.Error("agent_ops_listener_failed", "error", err.Error())
		}
	}()
	log.L.Info("agent_ops_listener_ready", "listen", ln.Addr().String())
	return nil
}
