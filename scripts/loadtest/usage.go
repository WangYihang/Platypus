package main

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/logship"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	// usageDays is how long the server keeps a row for each minute (its
	// default, internal/settings); those for each hour it keeps for ever.
	usageDays = 7
	// busyShare of the minutes name the services that used most.
	busyShare = 0.05
)

// usageAt is how busy a host is in the minute or hour that begins at.
func usageAt(r *rand.Rand, at time.Time) storage.HostUsage {
	u := storage.HostUsage{At: at, Disks: map[string]float64{"/": 30 + r.Float64()*50, "/boot": 21.4, "/var/lib/docker": 20 + r.Float64()*60}}
	for kind, most := range map[storage.UsageKind]float64{
		storage.UsageCPU: 40, storage.UsageMemory: 80, storage.UsageSwap: 10, storage.UsageLoad: 4, storage.UsageReceive: 4e6, storage.UsageTransmit: 4e6,
		storage.UsageCPUPressure: 10, storage.UsageMemoryPressure: 2, storage.UsageIOPressure: 10,
	} {
		avg := r.Float64() * most
		u.Values[kind] = &storage.UsageValue{Avg: avg, Max: avg * (1 + r.Float64())}
	}
	return u
}

// busyServices are the three that used most of a busy host.
func busyServices(r *rand.Rand) []storage.ServiceUsage {
	if r.Float64() >= busyShare {
		return nil
	}
	return []storage.ServiceUsage{
		{Name: "postgresql.service", CPU: r.Float64() * 60, Memory: 21.5}, {Name: "nginx.service", CPU: r.Float64() * 20, Memory: 1.2},
		{Name: token(r, 12), Container: true, CPU: r.Float64() * 20, Memory: 8.4},
	}
}

// usage writes the rows of t from from until to: those of all hosts for one
// time after the other, as a server does.
func (g *history) usage(ctx context.Context, t storage.UsageTable, from, to time.Time) error {
	r := host(0).rand("usage " + from.Format(time.RFC3339))
	var rows []storage.UsageRow
	for at := from.Truncate(t.Step); at.Before(to); at = at.Add(t.Step) {
		for _, h := range g.hosts {
			u := usageAt(r, at)
			if t == storage.UsageMinutes {
				u.Services = busyServices(r)
			}
			rows = append(rows, storage.UsageRow{HostID: h.ID, HostUsage: u})
		}
		if len(rows) >= 5000 {
			if err := g.db.HostUsage().Insert(ctx, t, rows); err != nil {
				return err
			}
			rows = rows[:0]
		}
	}
	return g.db.HostUsage().Insert(ctx, t, rows)
}

func (g *history) usageHours(ctx context.Context, from, to time.Time) error {
	return g.usage(ctx, storage.UsageHours, from, to)
}

func (g *history) usageMinutes(ctx context.Context) error {
	g.log("data: usage in each minute of %d days", g.minuteDays)
	return g.usage(ctx, storage.UsageMinutes, g.now.Add(-time.Duration(g.minuteDays)*day), g.now)
}

// sendUsage tells the server how busy h is, as often as it wants to know,
// until the link ends. The agents do not all measure at the same moment.
func (h host) sendUsage(ctx context.Context, sess *link.Session) error {
	stream, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_HOST_METRICS, nil, "host-metrics")
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	var control v2pb.HostMetricsControl
	if err := link.ReadFrame(stream, &control); err != nil {
		return err
	}
	every := time.Duration(control.GetIntervalSeconds()) * time.Second
	if every <= 0 {
		return nil
	}
	r := h.rand("usage")
	for wait := rand.N(every); pause(ctx, wait); wait = every { //nolint:gosec // G404: only spreads the load
		if err := link.WriteFrame(stream, usageSample(r)); err != nil {
			return err
		}
	}
	return nil
}

func usageSample(r *rand.Rand) *v2pb.HostMetricsSample {
	u := usageAt(r, time.Time{})
	value := func(k storage.UsageKind) *v2pb.UsageValue {
		return &v2pb.UsageValue{Avg: float32(u.Values[k].Avg), Max: float32(u.Values[k].Max)}
	}
	s := &v2pb.HostMetricsSample{
		CpuPercent: value(storage.UsageCPU), MemoryPercent: value(storage.UsageMemory), SwapPercent: value(storage.UsageSwap), Load1: value(storage.UsageLoad),
		ReceiveRate: value(storage.UsageReceive), TransmitRate: value(storage.UsageTransmit),
		CpuPressure: value(storage.UsageCPUPressure), MemoryPressure: value(storage.UsageMemoryPressure), IoPressure: value(storage.UsageIOPressure),
	}
	for mount, used := range u.Disks {
		s.FileSystems = append(s.FileSystems, &v2pb.FileSystemUsage{Mountpoint: mount, UsedPercent: float32(used)})
	}
	for _, b := range busyServices(r) {
		s.Services = append(s.Services, &v2pb.ServiceUsage{Name: b.Name, Container: b.Container, CpuPercent: float32(b.CPU), MemoryPercent: float32(b.Memory)})
	}
	return s
}

// sendLogs keeps the stream for log lines open, with the warning about the last
// link that ended.
func (h host) sendLogs(ctx context.Context, sess *link.Session, again bool) {
	s := logship.New(logship.Options{MaxRecords: 16})
	if again {
		s.Enqueue(&v2pb.LogRecord{UnixNano: time.Now().UnixNano(), Level: v2pb.LogLevel_LOG_LEVEL_WARN, Message: "agent connect failed, retrying", Attrs: map[string]string{"error": "EOF", "next_retry_in": "2s"}})
	}
	_ = s.Serve(ctx, sess)
}
