package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestLogMetricsBoundedLabels(t *testing.T) {
	LogIngested("warn", "plugin", 120)
	LogIngested("trace", "elsewhere", 10) // outside the fixed sets
	LogIngestDropped("rate_limited", 2)
	LogIngestDropped("made-up", 1)
	AgentLogsDropped("buffer_full", 4)
	AgentLogsTruncated(1)
	LogIngestTruncated()
	LogForwardStream(1)
	defer LogForwardStream(-1)

	reg := prometheus.NewRegistry()
	reg.MustRegister(logCollectors()...)
	fams := gather(t, reg)
	for _, name := range []string{
		"platypus_log_ingest_lines_total", "platypus_log_ingest_bytes_total", "platypus_log_ingest_dropped_total",
		"platypus_log_ingest_truncated_total", "platypus_agent_logs_dropped_total", "platypus_agent_logs_truncated_total",
		"platypus_log_ingest_streams",
	} {
		if fams[name] == nil {
			t.Errorf("family %s missing", name)
		}
	}
	levels := labelValues(fams["platypus_log_ingest_lines_total"], "level")
	if levels["trace"] || !levels[labelOther] || len(levels) != len(logLevels)+1 {
		t.Errorf("levels = %v", levels)
	}
	reasons := labelValues(fams["platypus_log_ingest_dropped_total"], "reason")
	if reasons["made-up"] || len(reasons) != len(ingestDropReason)+1 {
		t.Errorf("ingest drop reasons = %v", reasons)
	}
	if got := labelValues(fams["platypus_agent_logs_dropped_total"], "reason"); len(got) != len(agentDropReason)+1 {
		t.Errorf("agent drop reasons = %v", got)
	}
}
