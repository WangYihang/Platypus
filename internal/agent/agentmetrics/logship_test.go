package agentmetrics

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/logship"
)

func TestLogShipperMetrics(t *testing.T) {
	m := New("9.9.9")
	m.ObserveLogShipper(func() logship.Stats {
		return logship.Stats{Sent: 7, DroppedBufferFull: 2, DroppedRateLimited: 5, Truncated: 1, Buffered: 3, BufferedBytes: 300}
	})
	dropped := labelsOf(family(t, m, "platypus_agent_log_forward_dropped_total"), "reason")
	if dropped["buffer_full"] != 2 || dropped["rate_limited"] != 5 || len(dropped) != 2 {
		t.Errorf("dropped = %v", dropped)
	}
	for name, want := range map[string]float64{
		"platypus_agent_log_forward_sent_total":      7,
		"platypus_agent_log_forward_truncated_total": 1,
		"platypus_agent_log_forward_buffered_lines":  3,
		"platypus_agent_log_forward_buffered_bytes":  300,
	} {
		mf := family(t, m, name)
		if mf == nil {
			t.Errorf("%s missing", name)
			continue
		}
		mv := mf.GetMetric()[0]
		if got := mv.GetCounter().GetValue() + mv.GetGauge().GetValue(); got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
}
