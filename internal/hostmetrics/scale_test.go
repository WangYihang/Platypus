package hostmetrics

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What recording the usage of a fleet costs the server:
//
//	go test ./internal/hostmetrics -run '^$' -bench . -benchtime 1x
//
// (PLATYPUS_TEST_DB=postgres for PostgreSQL). Every host has a stream
// and sends a sample a minute, spread over that minute, here in a tenth
// of the time. A small write every 10 ms shows how long the rest of the
// server waits meanwhile.

const speedUp = 10

func BenchmarkRecord(b *testing.B) {
	for _, hosts := range []int{1000, 5000} {
		b.Run(fmt.Sprint(hosts), func(b *testing.B) { benchRecord(b, hosts) })
	}
}

// benchSample is one of a busy host, which also names its services.
func benchSample() *v2pb.HostMetricsSample {
	v := func(f float32) *v2pb.UsageValue { return &v2pb.UsageValue{Avg: f, Max: f * 1.5} }
	return &v2pb.HostMetricsSample{
		CpuPercent: v(12.3), MemoryPercent: v(45.6), SwapPercent: v(1.2), Load1: v(0.7), ReceiveRate: v(123456), TransmitRate: v(65432),
		FileSystems: []*v2pb.FileSystemUsage{{Mountpoint: "/", UsedPercent: 71.5}, {Mountpoint: "/boot", UsedPercent: 30}, {Mountpoint: "/data", UsedPercent: 55}},
		CpuPressure: v(25), MemoryPressure: v(0), IoPressure: v(3.4),
		Services: []*v2pb.ServiceUsage{
			{Name: "postgresql.service", CpuPercent: 31.2, MemoryPercent: 51.2}, {Name: "9d3a540648b0", Container: true, CpuPercent: 12, MemoryPercent: 9},
			{Name: "nginx.service", CpuPercent: 3.1, MemoryPercent: 0.8}, {Name: "docker.service", MemoryPercent: 1.1}, {Name: "sshd", CpuPercent: 0.4},
		},
	}
}

func benchRecord(b *testing.B, n int) {
	db := storagetest.OpenDB(b)
	hosts := storagetest.SeedFleet(b, db, 1, n).Hosts[0]
	conf := &config{}
	conf.interval.Store(1)
	hub := NewHub(db, conf, slog.New(slog.DiscardHandler))
	begin := time.Now()
	hub.now = func() time.Time { return begin.Add(time.Since(begin) * speedUp) }

	conns := make([]net.Conn, n)
	for i, h := range hosts {
		near, far := net.Pipe()
		conns[i] = near
		go func() { _ = hub.Serve(context.Background(), far, h.ProjectID, h.AgentID) }()
		if err := link.ReadFrame(near, &v2pb.HostMetricsControl{}); err != nil {
			b.Fatal(err)
		}
	}
	b.Cleanup(func() {
		for _, c := range conns {
			_ = c.Close()
		}
	})

	idle := otherWrites(b, db)
	time.Sleep(3 * time.Second)
	idleP99, _ := idle()

	const minutes = 3
	var flushed []float64
	busy := otherWrites(b, db)
	var senders sync.WaitGroup
	sample := benchSample()
	for i, c := range conns {
		senders.Go(func() {
			time.Sleep(time.Duration(i) * time.Minute / speedUp / time.Duration(n))
			for range minutes {
				if err := link.WriteFrame(c, sample); err != nil {
					b.Errorf("send: %v", err)
				}
				time.Sleep(time.Minute / speedUp)
			}
		})
	}
	done := make(chan struct{})
	go func() { senders.Wait(); close(done) }()
	flush := func() {
		start := time.Now()
		if err := hub.Flush(context.Background()); err != nil {
			b.Error(err)
		}
		flushed = append(flushed, float64(time.Since(start).Microseconds())/1000)
	}
	for tick := time.NewTicker(flushEvery / speedUp); ; {
		select {
		case <-done:
			tick.Stop()
			flush()
		case <-tick.C:
			flush()
			continue
		}
		break
	}
	busyP99, busyMax := busy()

	var rows int
	if err := db.QueryRowContext(b.Context(), `SELECT COUNT(*) FROM host_metrics_minutes`).Scan(&rows); err != nil {
		b.Fatal(err)
	}
	if rows != n*minutes {
		b.Errorf("%d rows stored, want %d", rows, n*minutes)
	}
	slices.Sort(flushed)
	b.ReportMetric(flushed[len(flushed)/2], "ms/flush")
	b.ReportMetric(flushed[len(flushed)-1], "ms/flush-max")
	b.ReportMetric(idleP99, "ms-other-p99-idle")
	b.ReportMetric(busyP99, "ms-other-p99")
	b.ReportMetric(busyMax, "ms-other-max")
	b.ReportMetric(0, "ns/op")
}

// BenchmarkCondense condenses one hour of every host while seven days of
// minutes are stored for some of them, and reads the charts of a host.
func BenchmarkCondense(b *testing.B) {
	const n = 5000
	db := storagetest.OpenDB(b)
	hosts := storagetest.SeedFleet(b, db, 1, n).Hosts[0]
	usage, _ := clean(benchSample())
	at := time.Date(2026, 5, 8, 10, 0, 0, 0, time.UTC)
	var rows []storage.UsageRow
	add := func(host string, from time.Time, minutes int) {
		for m := range minutes {
			u := usage
			u.At = from.Add(time.Duration(m) * time.Minute)
			rows = append(rows, storage.UsageRow{HostID: host, HostUsage: u})
		}
	}
	for i, h := range hosts {
		if i < 50 {
			add(h.ID, at.AddDate(0, 0, -7), 7*24*60)
		}
		add(h.ID, at, 60)
	}
	if err := db.HostUsage().Insert(b.Context(), storage.UsageMinutes, rows); err != nil {
		b.Fatal(err)
	}
	conf := &config{}
	conf.minutes.Store(7)
	c := NewCondenser(db, conf, slog.New(slog.DiscardHandler))
	run := func(name string, f func() error) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if err := f(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	c.now = func() time.Time { return at.Add(settle) }
	if err := c.Sweep(b.Context()); err != nil { // the seven days
		b.Fatal(err)
	}
	c.now = func() time.Time { return at.Add(time.Hour + settle) }
	b.Run("hour", func(b *testing.B) {
		other := otherWrites(b, db)
		if err := c.Sweep(b.Context()); err != nil {
			b.Fatal(err)
		}
		p99, longest := other()
		b.ReportMetric(p99, "ms-other-p99")
		b.ReportMetric(longest, "ms-other-max")
	})
	run("nothing-new", func() error { return c.Sweep(b.Context()) })
	run("read-48h", func() error {
		_, err := db.HostUsage().List(b.Context(), storage.UsageMinutes, hosts[0].ID, at.Add(-48*time.Hour), at)
		return err
	})
}

// otherWrites writes a small row every 10 ms, as the rest of the server
// does, and returns how many milliseconds the writes took.
func otherWrites(b *testing.B, db *storage.DB) func() (p99, longest float64) {
	stop, done := make(chan struct{}), make(chan []float64)
	go func() {
		var took []float64
		for {
			select {
			case <-stop:
				done <- took
				return
			case <-time.After(10 * time.Millisecond):
			}
			start := time.Now()
			if err := db.AdminSettings().Upsert(context.Background(), "bench", "1", "u-scale", start); err != nil {
				b.Errorf("other write: %v", err)
			}
			took = append(took, float64(time.Since(start).Microseconds())/1000)
		}
	}()
	return func() (float64, float64) {
		close(stop)
		took := <-done
		slices.Sort(took)
		return took[len(took)*99/100], took[len(took)-1]
	}
}
