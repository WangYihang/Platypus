package alerts

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// What a usage_high rule can watch.
const (
	MetricDisk   = "disk"
	MetricMemory = "memory"
	MetricCPU    = "cpu"
)

// Metrics are the values of Params.Metric.
var Metrics = []string{MetricDisk, MetricMemory, MetricCPU}

const (
	// calmAfter is how long usage must be below the limit before its alert
	// ends, or as long as it had to be above, when that is less: usage
	// around the limit is one alert, not one a minute.
	calmAfter = 5 * time.Minute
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
		hosts, err := u.db.Alerts().ScopeHosts(ctx, r.ProjectID, r.Scope, after, batch)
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
		s := subject(h.ID, key)
		if known[s] || !r.alwaysHigh(rows, key) {
			continue
		}
		out = append(out, storage.AlertRaise{
			Rule: r.AlertRule, HostID: h.ID, Hostname: h.Name, Subject: s, Severity: r.Severity,
			Title:  r.usageTitle(key, now),
			Detail: fmt.Sprintf("At %d%% or more for %d min, up to %s.", r.LimitPercent, r.HighMin, utc(rows[len(rows)-1].At)),
			Once:   true,
		})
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

func (p Params) usageTitle(mount string, percent float64) string {
	switch p.Metric {
	case MetricDisk:
		return fmt.Sprintf("Disk %s is %.0f%% full", mount, percent)
	case MetricMemory:
		return fmt.Sprintf("Memory is %.0f%% used", percent)
	}
	return fmt.Sprintf("CPU is %.0f%% busy", percent)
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

// usageCalm resolves the alerts about what is below the limit again. While
// nothing is recorded they stay as they are.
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
		rows, err := u.last(ctx, id, latest.At, min(calmAfter, time.Duration(r.HighMin)*time.Minute), time.Time{})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			continue
		}
		for _, s := range active[id] {
			if !r.highIn(rows, id, s) {
				changes.Resolve = append(changes.Resolve, storage.AlertResolve{RuleID: r.ID, Subject: s, Reason: r.calmReason(rows, id, s)})
			}
		}
	}
	return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, u.now))
}

// highIn: what subject s is about was at the limit in one of rows.
func (r rule) highIn(rows []storage.HostUsage, hostID, s string) bool {
	for _, u := range rows {
		for key, v := range r.readings(u) {
			if r.high(v) && subject(hostID, key) == s {
				return true
			}
		}
	}
	return false
}

func (r rule) calmReason(rows []storage.HostUsage, hostID, s string) string {
	for key := range r.readings(rows[len(rows)-1]) {
		if subject(hostID, key) == s {
			return fmt.Sprintf("Below %d%% again.", r.LimitPercent)
		}
	}
	return "The host no longer reports it."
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
