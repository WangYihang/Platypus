package agentmetrics

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/WangYihang/Platypus/internal/agent/logship"
)

// ObserveLogShipper exports the log forwarder's counters (#418):
// lines sent, lines dropped by reason (buffer_full, rate_limited),
// lines truncated, and what is buffered now.
func (m *Metrics) ObserveLogShipper(stats func() logship.Stats) {
	m.Registry.MustRegister(&logShipCollector{stats: stats})
}

var (
	logSentDesc = prometheus.NewDesc(namespace+"_log_forward_sent_total",
		"Log lines this agent wrote to its log forwarding stream.", nil, nil)
	logDroppedDesc = prometheus.NewDesc(namespace+"_log_forward_dropped_total",
		"Log lines this agent could not forward, by reason: buffer_full (evicted from the bounded buffer), rate_limited.", []string{"reason"}, nil)
	logTruncatedDesc = prometheus.NewDesc(namespace+"_log_forward_truncated_total",
		"Log lines this agent cut to the size bounds before forwarding.", nil, nil)
	logBufferedDesc = prometheus.NewDesc(namespace+"_log_forward_buffered_lines",
		"Log lines waiting in this agent's forwarding buffer.", nil, nil)
	logBufferedBytesDesc = prometheus.NewDesc(namespace+"_log_forward_buffered_bytes",
		"Wire bytes of the log lines waiting in this agent's forwarding buffer.", nil, nil)
)

type logShipCollector struct {
	stats func() logship.Stats
}

func (c *logShipCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{logSentDesc, logDroppedDesc, logTruncatedDesc, logBufferedDesc, logBufferedBytesDesc} {
		ch <- d
	}
}

func (c *logShipCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.stats()
	ch <- prometheus.MustNewConstMetric(logSentDesc, prometheus.CounterValue, float64(s.Sent))
	ch <- prometheus.MustNewConstMetric(logDroppedDesc, prometheus.CounterValue, float64(s.DroppedBufferFull), "buffer_full")
	ch <- prometheus.MustNewConstMetric(logDroppedDesc, prometheus.CounterValue, float64(s.DroppedRateLimited), "rate_limited")
	ch <- prometheus.MustNewConstMetric(logTruncatedDesc, prometheus.CounterValue, float64(s.Truncated))
	ch <- prometheus.MustNewConstMetric(logBufferedDesc, prometheus.GaugeValue, float64(s.Buffered))
	ch <- prometheus.MustNewConstMetric(logBufferedBytesDesc, prometheus.GaugeValue, float64(s.BufferedBytes))
}
