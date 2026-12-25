package hostmetrics

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// When a disk will be full (docs/design/disk-forecast.md). The rule is silent
// rather than wrong: it speaks only about disks that have grown steadily.

const (
	// ForecastDays is how many whole days, in UTC, an estimate needs.
	ForecastDays = 17
	// ForecastWithin is how many days ahead an estimate looks.
	ForecastWithin = 14

	day      = 24 * time.Hour
	weekdays = 7
	// Of the comparisons with the same day a week before, how many must be known.
	leastKnown = 8
	// tenth: percentages are stored in tenths of a point. The rule counts in
	// them, so that no rounding decides.
	tenth = 10
	// leastGrowth in a week.
	leastGrowth = 1 * tenth
	// cleanedBy is how far below the day before yesterday a disk is that
	// somebody has just cleaned up.
	cleanedBy = 2 * tenth
)

// DiskForecast is what the last days of a disk say about the next ones.
type DiskForecast struct {
	// Known is false with too little data to say anything: a new host, or gaps.
	Known bool
	// Fills: the disk is full in Days, at most ForecastWithin, from the
	// midnight before now. Only then are the fields below it set.
	Fills  bool
	Days   float64
	PerDay float64 // growth in percentage points
	// FullOn is that day, in UTC as midnight. It is one date for all readers.
	FullOn time.Time
	// Used is the newest percentage.
	Used float64
	// Gone: the host still reports disks, but not this one.
	Gone bool
}

// diskDays is a disk in tenths of a percent, -1 where nothing is known.
type diskDays struct {
	high   [ForecastDays]int
	low    int // of the second last day
	newest int
	at     time.Time // of newest
}

// ForecastSince is from when ForecastDisks needs the hours of a host.
func ForecastSince(now time.Time) time.Time {
	return now.UTC().Truncate(day).Add(-ForecastDays * day)
}

// forecastBatch is how many hosts' hours are read at once, 408 of each.
const forecastBatch = 50

// ReadForecasts returns the forecast of each disk of hosts, by host id and
// mount point. newest, which may be nil, has the last minute of some of them:
// it tells of a cleanup before the hour is over.
func ReadForecasts(ctx context.Context, db *storage.DB, hostIDs []string, newest map[string]storage.HostUsage, now time.Time) (map[string]map[string]DiskForecast, error) {
	out := make(map[string]map[string]DiskForecast, len(hostIDs))
	for batch := range slices.Chunk(hostIDs, forecastBatch) {
		hours, err := db.HostUsage().DiskHours(ctx, batch, ForecastSince(now))
		if err != nil {
			return nil, err
		}
		for id, of := range hours {
			if last, ok := newest[id]; ok && last.At.After(of[len(of)-1].At) {
				of = append(of, last)
			}
			out[id] = ForecastDisks(of, now)
		}
	}
	return out, nil
}

// ForecastDisks returns the forecast of each disk in hours, which are those of
// a host from ForecastSince on, the oldest first. The last may be shorter.
func ForecastDisks(hours []storage.HostUsage, now time.Time) map[string]DiskForecast {
	since := ForecastSince(now)
	disks := map[string]*diskDays{}
	var last time.Time
	for _, u := range hours {
		if len(u.Disks) == 0 || u.At.Before(since) {
			continue // not measured: a disk that hangs hides all of them
		}
		last = u.At
		for mount, percent := range u.Disks {
			d := disks[mount]
			if d == nil {
				d = newDiskDays()
				disks[mount] = d
			}
			d.add(int(u.At.Sub(since)/day), int(math.Round(percent*tenth)), u.At)
		}
	}
	out := make(map[string]DiskForecast, len(disks))
	for mount, d := range disks {
		f := d.forecast(since.Add(ForecastDays * day))
		f.Used, f.Gone = float64(d.newest)/tenth, d.at.Before(last)
		f.Fills = f.Fills && !f.Gone
		out[mount] = f
	}
	return out
}

func newDiskDays() *diskDays {
	d := &diskDays{low: -1}
	for i := range d.high {
		d.high[i] = -1
	}
	return d
}

func (d *diskDays) add(n, used int, at time.Time) {
	d.newest, d.at = used, at
	if n >= ForecastDays {
		return // today
	}
	d.high[n] = max(d.high[n], used)
	if n == ForecastDays-2 && (d.low < 0 || used < d.low) {
		d.low = used
	}
}

// forecast is the rule. Comparing with the same weekday cancels out nightly
// backups, quiet weekends and a cleanup each Sunday, and a jump raises too few
// of the comparisons to look like growth.
func (d *diskDays) forecast(midnight time.Time) DiskForecast {
	var growth []int
	for i := weekdays; i < ForecastDays; i++ {
		if d.high[i] >= 0 && d.high[i-weekdays] >= 0 {
			growth = append(growth, d.high[i]-d.high[i-weekdays])
		}
	}
	yesterday := d.high[ForecastDays-1]
	if len(growth) < leastKnown || d.high[0] < 0 || yesterday < 0 {
		return DiskForecast{}
	}
	out := DiskForecast{Known: true}
	slices.Sort(growth)
	least, most := growth[0], growth[len(growth)-1]
	cleaned := d.low >= 0 && d.newest < d.low-cleanedBy
	if least < leastGrowth || 2*least < most || cleaned || d.newest >= 100*tenth {
		return out
	}
	half := len(growth) / 2
	middle := float64(growth[half]+growth[len(growth)-1-half]) / 2
	perDay := middle / weekdays
	days := max(0, float64(100*tenth-yesterday)/perDay)
	if days > ForecastWithin {
		return out
	}
	out.Fills, out.Days, out.PerDay = true, days, perDay/tenth
	out.FullOn = midnight.Add(time.Duration(days * float64(day))).Truncate(day)
	return out
}
