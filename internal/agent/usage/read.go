package usage

import (
	"context"
	"math"
	"runtime"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

// reading is what the system says at one moment. A NaN or a false ok is
// something it cannot say.
type reading struct {
	cpu, net  counters
	mem, swap float64
	load1     float64
	// pressure is what waited so far, in seconds (a), in the order of
	// pressureFiles. kills counts the processes ended for lack of memory.
	pressure [3]counters
	kills    counters
}

// counters only grow; a rate is the difference of two readings.
type counters struct {
	ok   bool
	a, b float64
}

func readSystem(ctx context.Context) reading {
	r := reading{mem: math.NaN(), swap: math.NaN(), load1: math.NaN(), cpu: readCPU(ctx), net: readNet(ctx)}
	if m, err := mem.VirtualMemoryWithContext(ctx); err == nil && m.Total > 0 {
		r.mem = percent(float64(m.Total)-float64(m.Available), float64(m.Total))
	}
	if s, err := mem.SwapMemoryWithContext(ctx); err == nil && s.Total > 0 {
		r.swap = percent(float64(s.Used), float64(s.Total))
	}
	r.pressure, r.kills = readPressure(procDir), readKills(procDir)
	// Windows has no load average.
	if runtime.GOOS != "windows" {
		if l, err := load.AvgWithContext(ctx); err == nil {
			r.load1 = l.Load1
		}
	}
	return r
}

func percent(part, whole float64) float64 { return 100 * part / whole }

// readCPU returns the busy (a) and total (b) seconds of all processors.
func readCPU(ctx context.Context) counters {
	times, err := cpu.TimesWithContext(ctx, false)
	if err != nil || len(times) == 0 {
		return counters{}
	}
	t := times[0]
	total := t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
	return counters{ok: true, a: total - t.Idle - t.Iowait, b: total}
}

// readNet returns the bytes received (a) and sent (b) by the network cards.
func readNet(ctx context.Context) counters {
	all, err := net.IOCountersWithContext(ctx, true)
	if err != nil {
		return counters{}
	}
	return sumCards(all, isCard, loopbacks())
}

// sumCards adds up the cards. A container has none of its own: there
// every interface but loopback counts.
func sumCards(all []net.IOCountersStat, isCard func(name string) bool, loopback map[string]bool) counters {
	var cards, others counters
	for _, i := range all {
		switch {
		case loopback[i.Name]:
		case isCard(i.Name):
			cards.add(i)
		default:
			others.add(i)
		}
	}
	if cards.ok {
		return cards
	}
	return others
}

func (c *counters) add(i net.IOCountersStat) {
	c.ok = true
	c.a += float64(i.BytesRecv)
	c.b += float64(i.BytesSent)
}
