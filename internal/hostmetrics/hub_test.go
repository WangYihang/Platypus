package hostmetrics

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

var start = time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

// config is the settings, in minutes and days.
type config struct{ interval, minutes, hours atomic.Int64 }

func (c *config) MetricsInterval() time.Duration {
	return time.Duration(c.interval.Load()) * time.Minute
}
func (c *config) MetricsMinutesRetentionDays() int { return int(c.minutes.Load()) }
func (c *config) MetricsHoursRetentionDays() int   { return int(c.hours.Load()) }

type fixture struct {
	*Hub
	conf  *config
	hosts []*storage.Host
	clock atomic.Int64
}

func newHubFixture(t *testing.T) *fixture {
	t.Helper()
	db := storagetest.OpenDB(t)
	f := &fixture{conf: &config{}, hosts: storagetest.SeedFleet(t, db, 1, 2).Hosts[0]}
	f.conf.interval.Store(1)
	f.Hub = NewHub(db, f.conf, slog.New(slog.DiscardHandler))
	f.at(start)
	f.now = func() time.Time { return time.Unix(0, f.clock.Load()) }
	return f
}

func (f *fixture) at(t time.Time) { f.clock.Store(t.UnixNano()) }

// agent is the far end of a usage stream.
type agent struct {
	t    *testing.T
	conn net.Conn
	done chan error
}

func (f *fixture) connect(t *testing.T, host *storage.Host) *agent {
	t.Helper()
	near, far := net.Pipe()
	a := &agent{t: t, conn: near, done: make(chan error, 1)}
	go func() { a.done <- f.Serve(context.Background(), far, host.ProjectID, host.AgentID) }()
	t.Cleanup(func() { _ = near.Close(); _ = far.Close() })
	return a
}

func (a *agent) expectInterval(want uint32) {
	a.t.Helper()
	var ctl v2pb.HostMetricsControl
	_ = a.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := link.ReadFrame(a.conn, &ctl); err != nil || ctl.GetIntervalSeconds() != want {
		a.t.Fatalf("control = %v, %v; want %d s", &ctl, err, want)
	}
}

func (a *agent) send(samples ...*v2pb.HostMetricsSample) {
	a.t.Helper()
	for _, s := range samples {
		if err := link.WriteFrame(a.conn, s); err != nil {
			a.t.Fatal(err)
		}
	}
}

// hangUp ends the stream; what was sent has been read then.
func (a *agent) hangUp() {
	a.t.Helper()
	_ = a.conn.Close()
	if err := <-a.done; err != nil && !errors.Is(err, io.ErrClosedPipe) {
		a.t.Fatal(err)
	}
}

func cpu(v float32, age time.Duration) *v2pb.HostMetricsSample {
	return &v2pb.HostMetricsSample{AgeMs: uint32(age.Milliseconds()), CpuPercent: &v2pb.UsageValue{Avg: v, Max: v}}
}

func (f *fixture) stored(t *testing.T, host *storage.Host) map[string]float64 {
	t.Helper()
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.HostUsage().List(t.Context(), storage.UsageMinutes, host.ID, start.Add(-24*time.Hour), start.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, r := range rows {
		out[r.At.Format("15:04")] = r.Values[storage.UsageCPU].Avg
	}
	return out
}

func TestHub_StoresWhatAgentsSend(t *testing.T) {
	f := newHubFixture(t)
	a := f.connect(t, f.hosts[0])
	a.expectInterval(60)
	// Held samples come with their age: the gap stays where it was, and
	// one that is too old is not taken.
	a.send(cpu(1, 20*time.Minute), cpu(2, 9*time.Minute), cpu(3, 5*time.Minute), &v2pb.HostMetricsSample{}, cpu(4, 0))
	a.hangUp()
	if got, want := f.stored(t, f.hosts[0]), (map[string]float64{"09:50": 2, "09:54": 3, "09:59": 4}); !reflect.DeepEqual(got, want) {
		t.Fatalf("stored %v, want %v", got, want)
	}
	if got := f.stored(t, f.hosts[1]); len(got) != 0 {
		t.Fatalf("other host has %v", got)
	}
}

// An agent that sends as fast as it can gets no more than its share.
func TestHub_LimitsSamples(t *testing.T) {
	f := newHubFixture(t)
	a := f.connect(t, f.hosts[0])
	a.expectInterval(60)
	for range 500 {
		a.send(cpu(1, 0))
	}
	a.hangUp()
	if n := len(f.pending); n != sampleBurst {
		t.Fatalf("%d samples taken, want %d", n, sampleBurst)
	}
}

// The share is the agent's, however many streams it opens.
func TestHub_LimitsSamplesOverStreams(t *testing.T) {
	f := newHubFixture(t)
	other := f.connect(t, f.hosts[1])
	other.expectInterval(60)
	for range 3 {
		first, second := f.connect(t, f.hosts[0]), f.connect(t, f.hosts[0])
		for _, a := range []*agent{first, second} {
			a.expectInterval(60)
			for range sampleBurst {
				a.send(cpu(1, 0))
			}
			a.hangUp()
		}
	}
	if n := len(f.pending); n != sampleBurst {
		t.Fatalf("%d samples taken, want %d", n, sampleBurst)
	}
	other.send(cpu(1, 0))
	other.hangUp()
	if n := len(f.pending); n != sampleBurst+1 {
		t.Fatalf("the other host's sample was not taken: %d", n)
	}
	// Agents that are gone are forgotten, once that changes nothing.
	for _, tc := range []struct {
		after time.Duration
		kept  int
	}{{budgetKept, 2}, {budgetKept + time.Second, 0}} {
		f.at(start.Add(tc.after))
		if err := f.replan(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(f.budgets) != tc.kept {
			t.Fatalf("%d budgets after %s, want %d", len(f.budgets), tc.after, tc.kept)
		}
	}
}

// An agent that does not read what it is told loses its stream.
func TestHub_AgentThatDoesNotRead(t *testing.T) {
	defer func(d time.Duration) { tellTimeout = d }(tellTimeout)
	tellTimeout = 50 * time.Millisecond
	f := newHubFixture(t)
	a := f.connect(t, f.hosts[0])
	select {
	case err := <-a.done:
		if err == nil {
			t.Error("the stream ended without an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream goes on")
	}
	if len(f.streams) != 0 {
		t.Errorf("%d streams left", len(f.streams))
	}
}

func TestHub_SettingsReachAgents(t *testing.T) {
	f := newHubFixture(t)
	first, second := f.connect(t, f.hosts[0]), f.connect(t, f.hosts[1])
	first.expectInterval(60)
	second.expectInterval(60)

	f.conf.interval.Store(5)
	replan := func() {
		t.Helper()
		if err := f.replan(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	replan()
	first.expectInterval(300)
	second.expectInterval(300)

	off := map[string]bool{storage.PolicyKindMetrics: true}
	policy := &storage.InventoryPolicy{ProjectID: f.hosts[0].ProjectID, HostID: f.hosts[0].ID, Mode: storage.InventoryModeFull, Skip: off}
	if err := f.db.InventoryPolicies().Put(t.Context(), policy); err != nil {
		t.Fatal(err)
	}
	replan() // only the first host hears of it
	first.expectInterval(0)
	first.send(cpu(1, 0))
	first.hangUp()
	second.send(cpu(2, 0))
	second.hangUp()
	if got := f.stored(t, f.hosts[0]); len(got) != 0 {
		t.Fatalf("switched off, but stored %v", got)
	}
	if got := f.stored(t, f.hosts[1]); len(got) != 1 {
		t.Fatalf("other host: %v", got)
	}
	// A new link of the host gets its own policy at once.
	f.connect(t, f.hosts[0]).expectInterval(0)
}

// Samples wait while the database fails, the oldest going first when
// there are too many, and those of a host that is gone are dropped.
func TestHub_KeepsSamplesOfAFailedWrite(t *testing.T) {
	f := newHubFixture(t)
	usage, _ := clean(cpu(1, 0))
	usage.At = start
	f.enqueue(agentUsage{agentID: "gone", usage: usage}, agentUsage{agentID: f.hosts[0].AgentID, usage: usage})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := f.Flush(ctx); err == nil || len(f.pending) != 2 {
		t.Fatalf("err %v, %d wait", err, len(f.pending))
	}
	if got := f.stored(t, f.hosts[0]); len(got) != 1 || len(f.pending) != 0 {
		t.Fatalf("stored %v, %d wait", got, len(f.pending))
	}
	f.enqueue(make([]agentUsage, maxPending)...)
	f.enqueue(agentUsage{agentID: "newest"})
	if len(f.pending) != maxPending || f.pending[maxPending-1].agentID != "newest" {
		t.Fatalf("%d wait", len(f.pending))
	}
}

func TestClean(t *testing.T) {
	nan := float32(math.NaN())
	value := func(avg, highest float32) *v2pb.UsageValue { return &v2pb.UsageValue{Avg: avg, Max: highest} }
	disks := []*v2pb.FileSystemUsage{
		{Mountpoint: "/", UsedPercent: 80}, {Mountpoint: "/over", UsedPercent: 101}, {Mountpoint: "/nan", UsedPercent: nan},
		{Mountpoint: "", UsedPercent: 1}, {Mountpoint: "/a\n\u202eb\x1b[1m\xff", UsedPercent: 2}, {Mountpoint: strings.Repeat("ü", 500), UsedPercent: 3},
	}
	u, ok := clean(&v2pb.HostMetricsSample{
		CpuPercent: value(50, 40), MemoryPercent: value(-1, 5), SwapPercent: value(1, 101), Load1: value(nan, 1),
		ReceiveRate: value(float32(math.Inf(1)), 1), TransmitRate: value(0, 0), FileSystems: disks,
	})
	var want storage.HostUsage
	want.Values[storage.UsageCPU] = &storage.UsageValue{Avg: 50, Max: 50}
	want.Values[storage.UsageTransmit] = &storage.UsageValue{}
	want.Disks = map[string]float64{"/": 80, "/ab[1m": 2, strings.Repeat("ü", maxMount): 3}
	if !ok || !reflect.DeepEqual(u, want) {
		t.Fatalf("clean = %+v, %v", u, ok)
	}
	many := make([]*v2pb.FileSystemUsage, 1000)
	for i := range many {
		many[i] = &v2pb.FileSystemUsage{Mountpoint: strings.Repeat("x", i+1)}
	}
	if u, _ := clean(&v2pb.HostMetricsSample{FileSystems: many}); len(u.Disks) != maxDisks {
		t.Fatalf("%d disks", len(u.Disks))
	}
	if _, ok := clean(&v2pb.HostMetricsSample{CpuPercent: value(nan, nan)}); ok {
		t.Fatal("a sample without a value was taken")
	}
}

// Samples a minute apart get a minute each, however they jitter.
func TestStream_Minute(t *testing.T) {
	var s stream
	seen := map[time.Time]bool{}
	end := start.Add(29 * time.Second)
	for i := range 200 {
		at := s.minute(end.Add(time.Duration(i%3-1) * 2 * time.Second))
		if seen[at] {
			t.Fatalf("sample %d shares minute %s", i, at)
		}
		seen[at] = true
		end = end.Add(time.Minute)
	}
	// Two in a few seconds are one minute's.
	if a, b := s.minute(end), s.minute(end.Add(3*time.Second)); !a.Equal(b) {
		t.Fatalf("%s and %s", a, b)
	}
}
