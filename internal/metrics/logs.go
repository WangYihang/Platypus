package metrics

import "github.com/prometheus/client_golang/prometheus"

// Log forwarding (#418). Labels are fixed sets: level, source and
// drop reason; no metric is labelled by host or plugin.
var (
	logIngestLines = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "log_ingest", Name: "lines_total",
		Help: "Forwarded agent and plugin log lines accepted by the server, by level (debug, info, warn, error) and source (agent, plugin).",
	}, []string{"level", "source"})
	logIngestBytes = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "log_ingest", Name: "bytes_total",
		Help: "Wire bytes of forwarded log lines accepted by the server.",
	})
	logIngestDropped = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "log_ingest", Name: "dropped_total",
		Help: "Forwarded log lines the server discarded, by reason: rate_limited (per-agent line or byte budget), below_level (under the project's forwarding level), batch_too_large.",
	}, []string{"reason"})
	logIngestTruncated = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "log_ingest", Name: "truncated_total",
		Help: "Forwarded log lines the server cut to its size bounds.",
	})
	agentLogsDropped = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "agent_logs", Name: "dropped_total",
		Help: "Log lines agents reported they could not forward, by reason: buffer_full, rate_limited. Summed over agents.",
	}, []string{"reason"})
	agentLogsTruncated = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "agent_logs", Name: "truncated_total",
		Help: "Log lines agents reported they cut to size before forwarding. Summed over agents.",
	})
	logForwardStreams = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "log_ingest", Name: "streams",
		Help: "Agents with an open log forwarding stream.",
	})
)

var (
	logLevels        = []string{"debug", "info", "warn", "error"}
	logSources       = []string{"agent", "plugin"}
	ingestDropReason = []string{"rate_limited", "below_level", "batch_too_large"}
	agentDropReason  = []string{"buffer_full", "rate_limited"}

	ingestDropChildren = preCreate(logIngestDropped, ingestDropReason)
	agentDropChildren  = preCreate(agentLogsDropped, agentDropReason)
	ingestLineChildren = preCreateLines()
)

func logCollectors() []prometheus.Collector {
	return []prometheus.Collector{
		logIngestLines, logIngestBytes, logIngestDropped, logIngestTruncated,
		agentLogsDropped, agentLogsTruncated, logForwardStreams,
	}
}

func preCreateLines() map[string]prometheus.Counter {
	out := map[string]prometheus.Counter{}
	for _, l := range logLevels {
		for _, s := range logSources {
			out[l+"/"+s] = logIngestLines.WithLabelValues(l, s)
		}
	}
	out[labelOther] = logIngestLines.WithLabelValues(labelOther, labelOther)
	return out
}

// LogIngested counts one accepted forwarded line of size bytes.
func LogIngested(level, source string, bytes int) {
	pick(ingestLineChildren, level+"/"+source).Inc()
	logIngestBytes.Add(float64(bytes))
}

// LogIngestDropped counts n lines the server discarded for reason.
func LogIngestDropped(reason string, n int) { pick(ingestDropChildren, reason).Add(float64(n)) }

// LogIngestTruncated counts one line the server cut to size.
func LogIngestTruncated() { logIngestTruncated.Inc() }

// AgentLogsDropped adds n agent-reported drops for reason.
func AgentLogsDropped(reason string, n uint64) { pick(agentDropChildren, reason).Add(float64(n)) }

// AgentLogsTruncated adds n agent-reported truncations.
func AgentLogsTruncated(n uint64) { agentLogsTruncated.Add(float64(n)) }

// LogForwardStream tracks open log streams (+1 on open, -1 on close).
func LogForwardStream(delta int) { logForwardStreams.Add(float64(delta)) }
