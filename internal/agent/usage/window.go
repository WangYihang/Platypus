package usage

import (
	"math"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// window collects the readings of one sample.
type window struct {
	length      time.Duration
	start, last time.Time
	// first and prev are the readings the counters are compared with.
	first, prev     reading
	mem, swap, load gauge
	// busiest, rx and tx are the highest rates between two readings.
	busiest, rx, tx float64
	// stalls are the highest pressures between two readings.
	stalls [3]float64
	// busy is set when the services are worth a look; earlier is what
	// they had used at some time before that.
	busy    bool
	earlier *serviceScan
}

// gauge is a value that is read, not counted.
type gauge struct {
	sum, max float64
	n        int
}

func (g *gauge) add(v float64) {
	if math.IsNaN(v) {
		return
	}
	if g.n == 0 || v > g.max {
		g.max = v
	}
	g.sum += v
	g.n++
}

func (g *gauge) value() *v2pb.UsageValue {
	if g.n == 0 {
		return nil
	}
	return value(g.sum/float64(g.n), g.max)
}

func value(avg, highest float64) *v2pb.UsageValue {
	return &v2pb.UsageValue{Avg: float32(avg), Max: float32(max(avg, highest))}
}

func (w *window) add(now time.Time, r reading) {
	w.mem.add(r.mem)
	w.swap.add(r.swap)
	w.load.add(r.load1)
	if w.start.IsZero() {
		w.start, w.first = now, r
	} else {
		if p, ok := busy(w.prev.cpu, r.cpu); ok {
			w.busiest = max(w.busiest, p)
		}
		if rx, tx, ok := rates(w.prev.net, r.net, now.Sub(w.last)); ok {
			w.rx, w.tx = max(w.rx, rx), max(w.tx, tx)
		}
		for i := range r.pressure {
			if p, ok := waited(w.prev.pressure[i], r.pressure[i], now.Sub(w.last)); ok {
				w.stalls[i] = max(w.stalls[i], p)
			}
		}
	}
	w.last, w.prev = now, r
}

// over reports whether the sample is complete. A tick may come a little
// early.
func (w *window) over(now time.Time) bool { return now.Sub(w.start) >= w.length-readEvery/2 }

// slept reports whether the host was suspended since the last reading:
// the wall clock moved on without the monotonic one, or no reading was
// taken for long.
func (w *window) slept(now time.Time) bool {
	if w.last.IsZero() {
		return false
	}
	const limit = 3 * readEvery
	wall := now.Round(0).Sub(w.last.Round(0))
	return now.Sub(w.last) > limit || wall > limit || wall < -limit
}

// sample is what the readings add up to.
func (w *window) sample() *v2pb.HostMetricsSample {
	s := &v2pb.HostMetricsSample{MemoryPercent: w.mem.value(), SwapPercent: w.swap.value(), Load1: w.load.value()}
	if p, ok := busy(w.first.cpu, w.prev.cpu); ok {
		s.CpuPercent = value(p, w.busiest)
	}
	if rx, tx, ok := rates(w.first.net, w.prev.net, w.last.Sub(w.start)); ok {
		s.ReceiveRate, s.TransmitRate = value(rx, w.rx), value(tx, w.tx)
	}
	for i, to := range []**v2pb.UsageValue{&s.CpuPressure, &s.MemoryPressure, &s.IoPressure} {
		if p, ok := waited(w.first.pressure[i], w.prev.pressure[i], w.last.Sub(w.start)); ok {
			*to = value(p, w.stalls[i])
		}
	}
	return s
}

// restart begins the next sample at the last reading, so no time is
// left out between two samples.
func (w *window) restart() {
	next := window{length: w.length}
	next.add(w.last, w.prev)
	// The reading belongs to the sample that ended.
	next.mem, next.swap, next.load = gauge{}, gauge{}, gauge{}
	next.earlier = w.earlier
	*w = next
}

// busy is the share of the processors' time that was used between two
// readings, in percent.
func busy(from, to counters) (float64, bool) {
	used, total := to.a-from.a, to.b-from.b
	if !from.ok || !to.ok || used < 0 || total <= 0 {
		return 0, false
	}
	return min(percent(used, total), 100), true
}

// rates are bytes a second. A counter that went back, because a card was
// removed or reset, gives none.
func rates(from, to counters, d time.Duration) (rx, tx float64, ok bool) {
	if !from.ok || !to.ok || to.a < from.a || to.b < from.b || d <= 0 {
		return 0, 0, false
	}
	return (to.a - from.a) / d.Seconds(), (to.b - from.b) / d.Seconds(), true
}
