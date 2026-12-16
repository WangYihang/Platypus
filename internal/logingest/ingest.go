package logingest

import (
	"context"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/metrics"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// ingest applies one batch: the agent's drop report, then each record.
func (h *Hub) ingest(ctx context.Context, st *agentState, level logfwd.Level, b *v2pb.LogBatch) {
	reportDrops(st.reported, b.GetDropped())
	if b.GetDropped() != nil {
		st.reported = b.GetDropped()
	}
	recs := b.GetRecords()
	if extra := len(recs) - h.opts.MaxBatchRecords; extra > 0 {
		metrics.LogIngestDropped("batch_too_large", extra)
		recs = recs[:h.opts.MaxBatchRecords]
	}
	for _, rec := range recs {
		h.ingestOne(ctx, st, level, rec)
	}
}

func (h *Hub) ingestOne(ctx context.Context, st *agentState, level logfwd.Level, rec *v2pb.LogRecord) {
	if !level.Allows(logfwd.SlogLevel(rec.GetLevel())) {
		metrics.LogIngestDropped("below_level", 1)
		return
	}
	if logfwd.Bound(rec) {
		metrics.LogIngestTruncated()
	}
	normalizeSource(rec)
	size := proto.Size(rec)
	if !st.lines.Allow(1) || !st.bytes.Allow(float64(size)) {
		metrics.LogIngestDropped("rate_limited", 1)
		return
	}
	metrics.LogIngested(logfwd.LevelName(rec.GetLevel()), sourceName(rec.GetSource()), size)
	h.mu.Lock()
	labels := st.labels
	h.mu.Unlock()
	h.emit(ctx, labels, rec)
	st.window.add(entryFrom(rec))
}

// normalizeSource makes source and plugin id agree: a plugin line
// without a plugin id is labelled plugin "unknown", and an agent line
// carries no plugin id.
func normalizeSource(rec *v2pb.LogRecord) {
	if rec.GetSource() != v2pb.LogSource_LOG_SOURCE_PLUGIN {
		rec.Source = v2pb.LogSource_LOG_SOURCE_AGENT
		rec.PluginId = ""
		return
	}
	if rec.GetPluginId() == "" {
		rec.PluginId = "unknown"
	}
}

func sourceName(s v2pb.LogSource) string {
	if s == v2pb.LogSource_LOG_SOURCE_PLUGIN {
		return "plugin"
	}
	return "agent"
}

// reportDrops adds the growth of an agent's cumulative drop counters
// to the server metrics. A counter that went down means the agent
// restarted, so its whole value is new.
func reportDrops(prev, cur *v2pb.LogDropCounts) {
	if cur == nil {
		return
	}
	metrics.AgentLogsDropped("buffer_full", growth(prev.GetBufferFull(), cur.GetBufferFull()))
	metrics.AgentLogsDropped("rate_limited", growth(prev.GetRateLimited(), cur.GetRateLimited()))
	metrics.AgentLogsTruncated(growth(prev.GetTruncated(), cur.GetTruncated()))
}

func growth(prev, cur uint64) uint64 {
	if cur < prev {
		return cur
	}
	return cur - prev
}

func entryFrom(rec *v2pb.LogRecord) Entry {
	return Entry{
		Time:    time.Unix(0, rec.GetUnixNano()).UTC(),
		Level:   logfwd.LevelName(rec.GetLevel()),
		Source:  sourceName(rec.GetSource()),
		Plugin:  rec.GetPluginId(),
		Message: rec.GetMessage(),
		Attrs:   rec.GetAttrs(),
	}
}
