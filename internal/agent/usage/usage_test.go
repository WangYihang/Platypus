package usage

import (
	"context"
	"errors"
	"io"
	"math"
	stdnet "net"
	"runtime"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shirou/gopsutil/v4/net"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// pipes hands out the agent's end of a stream and keeps the server's.
type pipes chan stdnet.Conn

func (p pipes) OpenContext(_ context.Context, t v2pb.StreamType, _ []byte, _ string) (io.ReadWriteCloser, error) {
	if t != v2pb.StreamType_STREAM_TYPE_HOST_METRICS {
		return nil, errors.New("wrong stream type")
	}
	agent, server := stdnet.Pipe()
	p <- server
	return agent, nil
}

func control(t *testing.T, w io.Writer, ctl *v2pb.HostMetricsControl) {
	t.Helper()
	if err := link.WriteFrame(w, ctl); err != nil {
		t.Fatal(err)
	}
}

func receive(t *testing.T, r io.Reader) *v2pb.HostMetricsSample {
	t.Helper()
	var s v2pb.HostMetricsSample
	if err := link.ReadFrame(r, &s); err != nil {
		t.Fatal(err)
	}
	return &s
}

// testMeter reads a host whose memory use is the number of the reading.
func testMeter() (*Meter, *int) {
	reads := new(int)
	m := New(func(context.Context) []*v2pb.FileSystemUsage {
		return []*v2pb.FileSystemUsage{{Mountpoint: "/", UsedPercent: 42}}
	})
	m.read = func(context.Context) reading {
		*reads++
		n := float64(*reads)
		return reading{
			mem: n, swap: math.NaN(), load1: 1,
			cpu: counters{ok: true, a: n, b: 4 * n}, net: counters{ok: true, a: 1000 * n, b: 0},
		}
	}
	return m, reads
}

func TestMeterSendsASampleEachInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, reads := testMeter()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go m.Run(ctx)
		time.Sleep(time.Hour)
		if *reads != 0 {
			t.Fatalf("%d readings before a server asked", *reads)
		}

		o := make(pipes, 1)
		go func() { _ = m.Serve(ctx, o) }()
		server := <-o
		control(t, server, &v2pb.HostMetricsControl{IntervalSeconds: 60})
		began := time.Now()
		s := receive(t, server)
		if d := time.Since(began); d != time.Minute {
			t.Errorf("first sample after %s", d)
		}
		// Readings 1 to 7 at 0, 10 … 60 s.
		if got := s.GetMemoryPercent(); got.GetAvg() != 4 || got.GetMax() != 7 {
			t.Errorf("memory = %v", got)
		}
		if got := s.GetCpuPercent(); got.GetAvg() != 25 || got.GetMax() != 25 {
			t.Errorf("cpu = %v", got)
		}
		if got := s.GetReceiveRate(); got.GetAvg() != 100 {
			t.Errorf("receive rate = %v", got)
		}
		if s.SwapPercent != nil {
			t.Errorf("swap = %v, want it missing", s.SwapPercent)
		}
		if s.GetAgeMs() != 0 || len(s.GetFileSystems()) != 1 {
			t.Errorf("age = %d, file systems = %v", s.GetAgeMs(), s.GetFileSystems())
		}
		// The next one starts where it ended and has 6 readings.
		if got := receive(t, server).GetMemoryPercent(); got.GetAvg() != 10.5 {
			t.Errorf("second sample: memory = %v", got)
		}

		control(t, server, &v2pb.HostMetricsControl{})
		synctest.Wait()
		n := *reads
		time.Sleep(time.Hour)
		if *reads != n {
			t.Error("still measuring after the server said to stop")
		}
	})
}

func TestMeterHoldsSamplesWhileTheLinkIsDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := testMeter()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go m.Run(ctx)
		o := make(pipes, 1)
		linkCtx, drop := context.WithCancel(ctx)
		go func() { _ = m.Serve(linkCtx, o) }()
		server := <-o
		control(t, server, &v2pb.HostMetricsControl{IntervalSeconds: 60})
		synctest.Wait()
		drop()
		time.Sleep(time.Hour + 5*time.Second)

		go func() { _ = m.Serve(ctx, o) }()
		server = <-o
		control(t, server, &v2pb.HostMetricsControl{IntervalSeconds: 60})
		for want := 10; want >= 0; want-- {
			got := time.Duration(receive(t, server).GetAgeMs()) * time.Millisecond
			if exp := time.Duration(want)*time.Minute + 5*time.Second; got != exp {
				t.Errorf("age = %s, want %s", got, exp)
			}
		}
	})
}

func TestMeterStopsWhenRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, reads := testMeter()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go m.Run(ctx)
		o := make(pipes, 1)
		done := make(chan error, 1)
		go func() { done <- m.Serve(ctx, o) }()
		// What a server from before this answers.
		if err := link.WriteFrame(<-o, &v2pb.StreamReject{Code: "unsupported_type", Message: "no handler"}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, ErrRejected) {
			t.Errorf("Serve = %v", err)
		}
		time.Sleep(time.Hour)
		if *reads != 0 {
			t.Errorf("%d readings for a server that refused", *reads)
		}
	})
}

func TestWindowSuspend(t *testing.T) {
	var w window
	start := time.Now()
	w.add(start, reading{})
	if w.slept(start.Add(readEvery)) {
		t.Error("a normal tick reads as a suspend")
	}
	if !w.slept(start.Add(time.Hour)) {
		t.Error("an hour without a reading is not seen")
	}
}

func TestCounterThatWentBackGivesNoRate(t *testing.T) {
	if _, _, ok := rates(counters{ok: true, a: 5, b: 5}, counters{ok: true, a: 6, b: 4}, time.Second); ok {
		t.Error("a rate from a counter that was reset")
	}
	if _, ok := busy(counters{}, counters{ok: true, a: 1, b: 2}); ok {
		t.Error("processor use from a failed reading")
	}
}

func TestSumCards(t *testing.T) {
	all := []net.IOCountersStat{
		{Name: "lo", BytesRecv: 1000}, {Name: "eth0", BytesRecv: 10, BytesSent: 1},
		{Name: "eth1", BytesRecv: 20, BytesSent: 2}, {Name: "docker0", BytesRecv: 5},
	}
	lo := map[string]bool{"lo": true}
	card := func(name string) bool { return name == "eth0" || name == "eth1" }
	if got := sumCards(all, card, lo); got != (counters{true, 30, 3}) {
		t.Errorf("cards = %v", got)
	}
	if got := sumCards(all, func(string) bool { return false }, lo); got != (counters{true, 35, 3}) {
		t.Errorf("container = %v", got)
	}
	if got := sumCards(all[:1], card, lo); got.ok {
		t.Errorf("loopback alone = %v", got)
	}
}

func TestReadSystem(t *testing.T) {
	r := readSystem(t.Context())
	if !r.cpu.ok || !(r.mem > 0 && r.mem <= 100) {
		t.Errorf("reading = %+v", r)
	}
	if (runtime.GOOS == "windows") != math.IsNaN(r.load1) {
		t.Errorf("load = %v", r.load1)
	}
}

// BenchmarkReadSystem is what the agent pays every readEvery.
func BenchmarkReadSystem(b *testing.B) {
	for b.Loop() {
		readSystem(b.Context())
	}
}
