package hostmetrics

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

var forecastStart = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// disk has a value per hour from forecastStart on, less than 0 for none.
func disk(values []float64) []storage.HostUsage {
	var out []storage.HostUsage
	for i, v := range values {
		if v >= 0 {
			out = append(out, storage.HostUsage{At: forecastStart.Add(time.Duration(i) * time.Hour), Disks: map[string]float64{"/": math.Round(v*10) / 10}})
		}
	}
	return out
}

// steady is a disk that grows by perDay for days, up to full at the end.
func steady(days int, end, perDay float64) []float64 {
	out := make([]float64, days*24)
	for i := range out {
		out[i] = end - perDay*float64(len(out)-1-i)/24
	}
	return out
}

func after(values []float64) time.Time {
	return forecastStart.Add(time.Duration(len(values)) * time.Hour)
}

func TestForecast(t *testing.T) {
	set := func(v []float64, from, to int, used float64) []float64 {
		for i := from; i < to; i++ {
			v[i] = used
		}
		return v
	}
	for name, c := range map[string]struct {
		values []float64
		more   []float64 // of the day that is not over
		known  bool
		days   float64 // 0 for no estimate
		fullOn string
	}{
		"grows":                          {values: steady(17, 87, 2.1), known: true, days: 6.2, fullOn: "2026-12-24"},
		"grows, later in the day":        {values: steady(17, 87, 2.1), more: []float64{87, 87.1, 87.5}, known: true, days: 6.2, fullOn: "2026-12-24"},
		"16 days":                        {values: steady(16, 87, 2.1)},
		"full in more than 14 days":      {values: steady(17, 80, 1.4), known: true},
		"hardly grows":                   {values: steady(17, 99.5, 0.1), known: true},
		"always full":                    {values: steady(17, 100, 0), known: true},
		"full now":                       {values: steady(17, 99.9, 2), more: []float64{100}, known: true},
		"cleaned a moment ago":           {values: steady(17, 87, 2.1), more: []float64{60}, known: true},
		"two days without data":          {values: set(steady(17, 87, 2.1), 5*24, 7*24, -1), known: true, days: 6.2, fullOn: "2026-12-24"},
		"three days without data":        {values: set(steady(17, 87, 2.1), 12*24, 15*24, -1)},
		"nothing since yesterday":        {values: set(steady(17, 87, 2.1), 16*24, 17*24, -1)},
		"a jump of 30 points, then flat": {values: set(set(steady(17, 0, 0), 0, 12*24, 50), 12*24, 17*24, 80), known: true},
	} {
		t.Run(name, func(t *testing.T) {
			now := after(c.values).Add(time.Duration(len(c.more)) * time.Hour)
			got := ForecastDisks(disk(append(c.values, c.more...)), now)["/"]
			fullOn := ""
			if got.Fills {
				fullOn = got.FullOn.Format(time.DateOnly)
			}
			if got.Known != c.known || got.Fills != (c.days > 0) || math.Abs(got.Days-c.days) > 0.1 || fullOn != c.fullOn {
				t.Errorf("got %+v, full on %q", got, fullOn)
			}
		})
	}
}

// A mount point that is no longer reported is gone, and one that no hour
// names is not known at all.
func TestForecastGone(t *testing.T) {
	values := steady(17, 87, 2.1)
	hours := disk(values)
	hours = append(hours, storage.HostUsage{At: after(values)}) // no disk measured
	if got := ForecastDisks(hours, after(values))["/"]; !got.Fills || got.Gone {
		t.Errorf("nothing measured: %+v", got)
	}
	hours = append(hours, storage.HostUsage{At: after(values).Add(time.Hour), Disks: map[string]float64{"/other": 3}})
	got := ForecastDisks(hours, after(values))
	if !got["/"].Gone || got["/"].Fills || got["/other"].Known || got["/other"].Gone {
		t.Errorf("unmounted: %+v", got)
	}
}

// The kinds of series of the design, with few disks of each. It has the numbers for 1,000.
// A disk is looked at once a day for 30 days, and an alert is opened 7 days ahead.
func TestForecastSeries(t *testing.T) {
	const disks = 25
	for _, k := range forecastSeries {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			var sum seen
			for i := range uint64(disks) {
				s := &series{Rand: rand.New(rand.NewPCG(670, i)), firstDay: int(i % 7)} //nolint:gosec // G404: made-up disks
				v := k.make(s)
				sum.add(watch(v, s.alone))
			}
			if sum.wrongAlerts > k.wrong || sum.alerts > k.alerts || sum.full != 0 && float64(sum.announced) < k.announced*float64(sum.full) {
				t.Errorf("%+v, want at most %d alerts, %d wrong, and %.0f%% of the full disks announced", sum, k.alerts, k.wrong, 100*k.announced)
			}
			if k.announced > 0 && sum.full < 3 {
				t.Errorf("only %d disks were full, which proves nothing", sum.full)
			}
		})
	}
}

// seen is what came of looking at disks each day.
type seen struct{ alerts, wrongAlerts, full, announced int }

func (s *seen) add(o seen) {
	s.alerts += o.alerts
	s.wrongAlerts += o.wrongAlerts
	s.full += o.full
	s.announced += o.announced
}

const watchDays = 30

// fullAt is the first hour of v that is full, or its end.
func fullAt(v []float64) int {
	if i := slices.IndexFunc(v, func(used float64) bool { return used >= 100 }); i >= 0 {
		return i
	}
	return len(v)
}

// watch opens the alerts of v. alone is the same disk when nobody cleans it up
// later, by which an alert is judged, or nil.
func watch(v, alone []float64) (out seen) {
	full := fullAt(v)
	would := full
	if alone != nil {
		would = fullAt(alone)
	}
	hours := disk(v[:min(full, watchDays*24)])
	open := false
	next := 0 // of hours
	for d := ForecastDays; d <= watchDays && d*24 <= full; d++ {
		now := forecastStart.Add(time.Duration(d) * day)
		for next < len(hours) && hours[next].At.Before(now) {
			next++
		}
		f := ForecastDisks(hours[max(0, next-ForecastDays*24):next], now)["/"]
		switch {
		case f.Fills && f.Days <= 7 && !open:
			open = true
			out.alerts++
			if would-d*24 > 14*24 {
				out.wrongAlerts++
			}
		case f.Known && !f.Fills && f.Used < 98:
			open = false
		}
	}
	if full >= 18*24 && full < watchDays*24 {
		out.full = 1
		out.announced = min(out.alerts, 1)
	}
	return out
}

// series makes a disk, hour by hour, for long enough to see whether it fills.
type series struct {
	*rand.Rand
	firstDay int       // of the week, 0 for Monday
	alone    []float64 // see watch
}

const seriesHours = 60 * 24

func (s *series) between(a, b float64) float64 { return a + s.Float64()*(b-a) }

func (s *series) weekday(hour int) int { return (hour/24 + s.firstDay) % 7 }

// noise adds some to each hour, and cuts at limit.
func (s *series) noise(by, limit float64, value func(hour int) float64) []float64 {
	out := make([]float64, seriesHours)
	for h := range out {
		out[h] = max(0, min(value(h)+s.NormFloat64()*by, limit))
	}
	return out
}

// growth is what comes in by each hour, about perDay a day: less at night and
// at weekends, and not the same each day and week.
func (s *series) growth(perDay float64) []float64 {
	out := make([]float64, seriesHours)
	sum, today, week := 0.0, 1.0, 1.0
	for h := range out {
		if h%24 == 0 {
			today = math.Exp(s.NormFloat64() * 0.35)
		}
		if h%(7*24) == 0 {
			week = math.Exp(s.NormFloat64() * 0.18)
		}
		rate := perDay / 24 * today * week * 1.15
		if s.weekday(h) >= 5 {
			rate *= 0.35
		}
		if hour := h % 24; hour > 9 && hour < 21 {
			rate *= 1.4
		} else {
			rate *= 0.6
		}
		sum += rate
		out[h] = sum
	}
	return out
}

const noLimit = 1000

// forecastSeries: of the disks of a kind, how many alerts there may be, and what
// share of those that are full on day 18 to 30 must have had one. An alert is
// wrong when the disk is not full within 14 days, twice what it says.
var forecastSeries = []struct {
	name      string
	alerts    int
	wrong     int
	announced float64
	make      func(s *series) []float64
}{
	{"steady growth", 25, 0, 0.9, func(s *series) []float64 {
		from, g := s.between(45, 85), s.growth(s.between(0.8, 2.5))
		return s.noise(0.1, noLimit, func(h int) float64 { return from + g[h] })
	}},
	{"a backup each week, all kept", 25, 0, 0, func(s *series) []float64 {
		used, size := s.between(45, 80), s.between(2, 6)
		return s.noise(0.1, noLimit, func(h int) float64 {
			if s.weekday(h) == 6 && h%24 == 3 {
				used += size * s.between(0.9, 1.1)
			}
			return used
		})
	}},
	{"growth with a jump", 25, 0, 0.1, func(s *series) []float64 {
		from, g, at, by := s.between(40, 65), s.growth(s.between(0.5, 1.5)), 24*(3+s.IntN(25)), s.between(5, 20)
		return s.noise(0.1, noLimit, func(h int) float64 {
			if h >= at {
				return from + g[h] + by
			}
			return from + g[h]
		})
	}},
	{"growth, host offline at times", 25, 0, 0.3, func(s *series) []float64 {
		from, g := s.between(50, 80), s.growth(s.between(0.6, 2.5))
		out := s.noise(0.1, noLimit, func(h int) float64 { return from + g[h] })
		for range 3 {
			begin := s.IntN(watchDays * 24)
			for h := begin; h < begin+6+s.IntN(90); h++ {
				out[h] = -1
			}
		}
		return out
	}},
	{"growth, cleaned once by hand", 25, 0, 0, func(s *series) []float64 {
		from, g, at, share := s.between(50, 75), s.growth(s.between(0.8, 2)), 24*(10+s.IntN(18)), s.between(0.4, 0.9)
		out := s.noise(0.1, noLimit, func(h int) float64 { return from + g[h] })
		if out[at] >= 100 {
			return out
		}
		s.alone = slices.Clone(out)
		freed := share * (out[at] - 20)
		for h := at; h < len(out); h++ {
			out[h] -= freed
		}
		return out
	}},
	{"a log that runs away", 25, 0, 0, func(s *series) []float64 {
		from, at, perDay := s.between(35, 70), 24*(3+s.IntN(23)), s.between(4, 20)
		return s.noise(0.1, noLimit, func(h int) float64 { return from + max(0, float64(h-at))*perDay/24 })
	}},
	{"logs with rotation", 0, 0, 0, func(s *series) []float64 {
		from, size, daily, amount := s.between(35, 80), s.between(3, 15), s.IntN(2) == 0, 1.0
		return s.noise(0.15, 99.9, func(h int) float64 {
			part := float64(h%24) / 24
			if !daily {
				part = float64(s.weekday(h)*24+h%24) / (7 * 24)
			}
			if part == 0 {
				amount = 1 + s.NormFloat64()*0.12
			}
			return from + size*part*amount
		})
	}},
	{"backups that come and go", 0, 0, 0, func(s *series) []float64 {
		from, daily, weekly, hours, amount := s.between(30, 70), s.between(5, 20), s.between(3, 9), 1+s.IntN(5), 1.0
		return s.noise(0.15, 99.5, func(h int) float64 {
			used := from
			if h%24 == 2 {
				amount = 1 + s.NormFloat64()*0.08
			}
			if h%24 >= 2 && h%24 < 2+hours {
				used += daily * amount
			}
			if w := s.weekday(h); w >= 5 || w < 2 {
				used += weekly
			}
			return used
		})
	}},
	{"a jump, then flat", 0, 0, 0, func(s *series) []float64 {
		from, at, over, by := s.between(30, 60), 24*(3+s.IntN(25)), s.between(1, 40), s.between(8, 35)
		return s.noise(0.15, 99.9, func(h int) float64 { return from + by*min(max(0, float64(h-at)/over), 1) })
	}},
	{"cleaned each Sunday", 0, 0, 0, func(s *series) []float64 {
		from, size, week := s.between(40, 68), s.between(6, 30), 1.0
		return s.noise(0.2, 99.5, func(h int) float64 {
			part := float64(((s.weekday(h)+1)%7)*24+h%24) / (7 * 24)
			if part == 0 {
				week = 1 + s.NormFloat64()*0.12
			}
			return from + size*part*week
		})
	}},
	{"full but stable", 0, 0, 0, func(s *series) []float64 {
		from, drift := s.between(91, 99.4), 0.0
		return s.noise(0.1, 99.9, func(int) float64 {
			drift = drift*0.99 + s.NormFloat64()*0.03
			return from + drift
		})
	}},
	{"a read-only image", 0, 0, 0, func(s *series) []float64 {
		return s.noise(0, 100, func(int) float64 { return 100 })
	}},
	{"up and down without a trend", 0, 0, 0, func(s *series) []float64 {
		from, back, by, x := s.between(35, 80), 1/s.between(48, 240), s.between(1.5, 6), 0.0
		return s.noise(0, 99.5, func(int) float64 {
			x = x*(1-back) + s.NormFloat64()*by*math.Sqrt(2*back)
			return from + x
		})
	}},
	{"new host, filled with data, then flat", 0, 0, 0, func(s *series) []float64 {
		size, over := s.between(30, 85), 24*s.between(0.5, 9)
		return s.noise(0.15, 99.9, func(h int) float64 { return 5 + size*min(float64(h)/over, 1) })
	}},
	{"/boot, a kernel now and then, 3 kept", 0, 0, 0, func(s *series) []float64 {
		size, kernels, next := s.between(14, 24), 1, 24*s.IntN(20)
		return s.noise(0, 99, func(h int) float64 {
			used := 8 + float64(kernels)*size
			if h == next {
				kernels, next = min(kernels+1, 3), next+24*(8+s.IntN(20))
				used += size // the new one is there before the oldest goes
			}
			return used
		})
	}},
	{"a cache that grows up to its limit", 0, 0, 0, func(s *series) []float64 {
		from, size, slow := s.between(20, 40), s.between(25, 50), s.between(6, 25)
		return s.noise(0.15, 99.9, func(h int) float64 { return from + size*(1-math.Exp(-float64(h)/24/slow)) })
	}},
	// It grows like any other until day 30, so an alert about it is wrong: the
	// one kind that the rule cannot tell.
	{"new logs, deleted after 30 days", 2, 2, 0, func(s *series) []float64 {
		from, g := s.between(25, 50), s.growth(s.between(0.4, 1.6))
		return s.noise(0.1, 99.5, func(h int) float64 {
			if h >= 30*24 {
				return from + g[h] - g[h-30*24]
			}
			return from + g[h]
		})
	}},
}
