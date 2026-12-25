package alerts

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What a usage_high rule can watch.
const (
	MetricDisk   = "disk"
	MetricMemory = "memory"
	MetricCPU    = "cpu"
	// MetricMemoryPressure is the share of the time in which something
	// waited for memory, on Linux.
	MetricMemoryPressure = "memory_pressure"
)

// Metrics are the values of Params.Metric.
var Metrics = []string{MetricDisk, MetricMemory, MetricCPU, MetricMemoryPressure}

const (
	// calmMargin is how many percentage points usage must fall below the
	// limit before its alert ends, so that usage around the limit is one
	// alert.
	calmMargin = 2
	// usageLate is how old the last record of a host may be, beyond two
	// intervals, for it to say something about now.
	usageLate = 2 * time.Minute
)

// readings are the percentages the rule watches: by mount point for disks,
// else under "". What the host did not report is absent.
func (p Params) readings(u storage.HostUsage) map[string]float64 {
	kind := storage.UsageCPU
	switch p.Metric {
	case MetricDisk:
		return u.Disks
	case MetricMemory:
		kind = storage.UsageMemory
	case MetricMemoryPressure:
		kind = storage.UsageMemoryPressure
	}
	if v := u.Values[kind]; v != nil {
		return map[string]float64{"": v.Avg}
	}
	return nil
}

func (p Params) high(percent float64) bool { return percent >= float64(p.LimitPercent) }

// usageReader reads the usage of hosts for a rule.
type usageReader struct {
	db    *storage.DB
	now   time.Time
	every time.Duration
}

// last returns the records of span up to the host's newest one, latest,
// which are nil when that begins before from, or when more than one in five
// is missing: then nobody knows how it was.
func (u usageReader) last(ctx context.Context, hostID string, latest time.Time, span time.Duration, from time.Time) ([]storage.HostUsage, error) {
	since := latest.Add(-max(span, u.every)).Add(time.Second)
	if since.Before(from) {
		return nil, nil
	}
	rows, err := u.db.HostUsage().List(ctx, storage.UsageMinutes, hostID, since, latest.Add(time.Second))
	if expected := max(int(span/u.every), 1); err != nil || 5*len(rows) < 4*expected {
		return nil, err
	}
	return rows, nil
}

// newest returns the newest record of each of hosts that has a recent one.
func (u usageReader) newest(ctx context.Context, hostIDs []string) (map[string]storage.HostUsage, error) {
	return u.db.HostUsage().Latest(ctx, hostIDs, u.now.Add(-2*u.every-usageLate))
}

// found passes on, for each host in the scope of r, what was at the limit
// in every record of the last HighMin minutes, which begin at from or
// later. known, when not nil, are the subjects to leave out.
func (u usageReader) found(ctx context.Context, r rule, from time.Time, known map[string]bool, each func([]storage.AlertRaise) error) error {
	for after := ""; ; {
		hosts, err := u.db.Alerts().ScopeHosts(ctx, storage.AllHosts(), r.ProjectID, r.Scope, after, batch)
		if err != nil || len(hosts) == 0 {
			return err
		}
		raise, err := u.foundOn(ctx, r, hosts, from, known)
		if err != nil {
			return err
		}
		if err := each(raise); err != nil {
			return err
		}
		after = hosts[len(hosts)-1].ID
	}
}

func (u usageReader) foundOn(ctx context.Context, r rule, hosts []storage.OfflineHost, from time.Time, known map[string]bool) ([]storage.AlertRaise, error) {
	ids := make([]string, len(hosts))
	for i, h := range hosts {
		ids[i] = h.ID
	}
	newest, err := u.newest(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []storage.AlertRaise
	for _, h := range hosts {
		latest, ok := newest[h.ID]
		if !ok || !r.unknownHigh(h.ID, latest, known) {
			continue
		}
		rows, err := u.last(ctx, h.ID, latest.At, time.Duration(r.HighMin)*time.Minute, from)
		if err != nil {
			return nil, err
		}
		out = append(out, r.usage(h, rows, known)...)
	}
	return out, nil
}

// unknownHigh: latest has something at the limit that known does not.
func (r rule) unknownHigh(hostID string, latest storage.HostUsage, known map[string]bool) bool {
	for key, v := range r.readings(latest) {
		if r.high(v) && !known[subject(hostID, key)] {
			return true
		}
	}
	return false
}

// usage are the alerts about what is at the limit in each of rows.
func (r rule) usage(h storage.OfflineHost, rows []storage.HostUsage, known map[string]bool) []storage.AlertRaise {
	if len(rows) == 0 {
		return nil
	}
	var out []storage.AlertRaise
	for key, now := range r.readings(rows[len(rows)-1]) {
		if known[subject(h.ID, key)] || !r.alwaysHigh(rows, key) {
			continue
		}
		a := r.raise(h.ID, h.Name, key, r.Severity, r.usageTitle(key, now),
			sentence.Of("usage_since", "At %d%% or more for %d min, up to %s.", "limit", r.LimitPercent, "minutes", r.HighMin, "time", utc(rows[len(rows)-1].At)))
		a.Once = true
		out = append(out, a)
	}
	return out
}

func (p Params) alwaysHigh(rows []storage.HostUsage, key string) bool {
	for _, u := range rows {
		if v, ok := p.readings(u)[key]; !ok || !p.high(v) {
			return false
		}
	}
	return true
}

func (p Params) usageTitle(mount string, used float64) sentence.Text {
	percent := fmt.Sprintf("%.0f", used)
	switch p.Metric {
	case MetricDisk:
		return sentence.Of("disk_full", "Disk %s is %s%% full", "disk", mount, "percent", percent)
	case MetricMemory:
		return sentence.Of("memory_used", "Memory is %s%% used", "percent", percent)
	case MetricMemoryPressure:
		return sentence.Of("memory_waits", "Waits for memory %s%% of the time", "percent", percent)
	}
	return sentence.Of("cpu_busy", "CPU is %s%% busy", "percent", percent)
}

// usageHigh opens an alert for what has been at the limit since r was
// turned on.
func (e *Engine) usageHigh(ctx context.Context, u usageReader, r rule) error {
	active, err := e.db.Alerts().ActiveSubjects(ctx, r.ID)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, subjects := range active {
		for _, s := range subjects {
			known[s] = true
		}
	}
	return u.found(ctx, r, time.UnixMilli(r.ActiveFrom), known, func(raise []storage.AlertRaise) error {
		changes := storage.AlertChanges{Raise: raise}
		return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, u.now))
	})
}

// usageCalm resolves the alerts about what is well below the limit again,
// or no longer there. While nothing is recorded they stay as they are.
func (e *Engine) usageCalm(ctx context.Context, u usageReader, r rule) error {
	active, err := e.db.Alerts().ActiveSubjects(ctx, r.ID)
	if err != nil || len(active) == 0 {
		return err
	}
	newest, err := u.newest(ctx, slices.Collect(maps.Keys(active)))
	if err != nil {
		return err
	}
	var changes storage.AlertChanges
	for id, latest := range newest {
		now := map[string]float64{}
		for key, v := range r.readings(latest) {
			now[subject(id, key)] = v
		}
		if len(now) == 0 {
			continue // not measured: a disk that hangs hides all of them
		}
		for _, s := range active[id] {
			if reason := r.calm(now, s); reason != nil {
				changes.Resolve = append(changes.Resolve, r.over(s, reason))
			}
		}
	}
	return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, u.now))
}

// calm is why the alert about subject s is over, nil when it is not.
func (p Params) calm(now map[string]float64, s string) sentence.Text {
	switch v, ok := now[s]; {
	case !ok:
		return sentence.Of("not_reported", "The host no longer reports it.")
	case v < float64(p.LimitPercent-calmMargin):
		return sentence.Of("down_to", "Down to %s%%.", "percent", fmt.Sprintf("%.0f", v))
	}
	return nil
}

// usage evaluates a rule about usage.
func (e *Engine) usage(ctx context.Context, r rule) error {
	every := e.usageEvery()
	if every <= 0 {
		return nil
	}
	u := usageReader{db: e.db, now: e.now(), every: every}
	if err := e.usageCalm(ctx, u, r); err != nil {
		return err
	}
	return e.usageHigh(ctx, u, r)
}

func (e *Engine) usageEvery() time.Duration {
	if e.UsageEvery == nil {
		return storage.UsageMinutes.Step
	}
	return e.UsageEvery()
}

// usageLimit is the limit and the minutes of a rule that sets none. A
// host with enough memory hardly ever waits for it.
func (k *Kind) usageLimit(metric string) (percent, minutes int) {
	if k.Params.Metric != "" && metric == MetricMemoryPressure {
		return 10, 5
	}
	return k.Params.LimitPercent, k.Params.HighMin
}

// checkMetric returns the metric of a rule of kind k, the built-in rule's
// when value is empty.
func (k *Kind) checkMetric(value string) (string, error) {
	switch {
	case value == "":
		return k.Params.Metric, nil
	case k.Params.Metric == "":
		return "", errors.New("this kind of rule has no metric")
	}
	if !slices.Contains(Metrics, value) {
		return "", fmt.Errorf("metric %q is not one of %s", value, strings.Join(Metrics, ", "))
	}
	return value, nil
}
