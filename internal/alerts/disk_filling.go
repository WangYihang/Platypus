package alerts

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/hostmetrics"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Disks that will be full soon (docs/design/disk-forecast.md). An estimate
// changes once a day, so that is how often one can open an alert. Whether it is
// over is looked at once an hour.

const (
	// hourKnown is how long after its end an hour is stored at the latest.
	hourKnown = 30 * time.Minute
	// almostFull: such a disk no longer grows, and is not well for that.
	almostFull = 98
)

// diskLook is when a rule last looked at the disks, and at which version.
type diskLook struct {
	hour    time.Time
	changed int64
}

// filling evaluates a rule about disks that will be full. all are the rules of
// its project.
func (e *Engine) filling(ctx context.Context, r rule, all []rule) error {
	now := e.now()
	look := diskLook{now.Add(-hourKnown).UTC().Truncate(time.Hour), r.UpdatedAt}
	last := e.looked[r.ID]
	if look == last {
		return nil
	}
	active, err := e.db.Alerts().ActiveSubjects(ctx, r.ID)
	if err != nil {
		return err
	}
	if err := e.fillingOver(ctx, r, active, now); err != nil {
		return err
	}
	const day = 24 * time.Hour
	if look.changed != last.changed || !look.hour.Truncate(day).Equal(last.hour.Truncate(day)) {
		if err := e.fillingSoon(ctx, r, all, active, now); err != nil {
			return err
		}
	}
	e.looked[r.ID] = look
	return nil
}

// fillingSoon opens an alert for each disk that has none, neither here nor by
// a rule about how full disks are.
func (e *Engine) fillingSoon(ctx context.Context, r rule, all []rule, active map[string][]string, now time.Time) error {
	known := map[string]bool{}
	note := func(active map[string][]string) {
		for _, subjects := range active {
			for _, s := range subjects {
				known[s] = true
			}
		}
	}
	note(active)
	for _, other := range all {
		if other.Kind == storage.AlertUsageHigh && other.Metric == MetricDisk {
			full, err := e.db.Alerts().ActiveSubjects(ctx, other.ID)
			if err != nil {
				return err
			}
			note(full)
		}
	}
	return foundFilling(ctx, e.db, r, now, known, func(raise []storage.AlertRaise) error {
		changes := storage.AlertChanges{Raise: raise}
		return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, now))
	})
}

// foundFilling passes on the disks in the scope of r that will be full in
// time, without those in known.
func foundFilling(ctx context.Context, db *storage.DB, r rule, now time.Time, known map[string]bool, each func([]storage.AlertRaise) error) error {
	for after := ""; ; {
		hosts, err := db.Alerts().ScopeHosts(ctx, storage.AllHosts(), r.ProjectID, r.Scope, after, batch)
		if err != nil || len(hosts) == 0 {
			return err
		}
		ids := make([]string, len(hosts))
		for i, h := range hosts {
			ids[i] = h.ID
		}
		forecasts, err := hostmetrics.ReadForecasts(ctx, db, ids, nil, now)
		if err != nil {
			return err
		}
		var raise []storage.AlertRaise
		for _, h := range hosts {
			raise = append(raise, r.disksFilling(h, forecasts[h.ID], known)...)
		}
		if err := each(raise); err != nil {
			return err
		}
		after = hosts[len(hosts)-1].ID
	}
}

func (r rule) disksFilling(h storage.OfflineHost, disks map[string]hostmetrics.DiskForecast, known map[string]bool) []storage.AlertRaise {
	var out []storage.AlertRaise
	for _, mount := range slices.Sorted(maps.Keys(disks)) {
		f := disks[mount]
		if !f.Fills || f.Days > float64(r.WithinDays) || known[subject(h.ID, mount)] {
			continue
		}
		// The date, as days left would be wrong tomorrow.
		a := r.raise(h.ID, h.Name, mount, r.Severity,
			sentence.Of("disk_filling", "Disk %s will be full around %s", "disk", mount, "date", f.FullOn.Format(time.DateOnly)),
			sentence.Of("disk_growth", "%s%% used, and %s percentage points more each day over the last %d days.",
				"percent", fmt.Sprintf("%.0f", f.Used), "points", fmt.Sprintf("%.1f", f.PerDay), "days", hostmetrics.ForecastDays))
		a.Once = true
		out = append(out, a)
	}
	return out
}

// fillingOver resolves the alerts about disks that will not be full soon any
// more. While too little is known they stay as they are.
func (e *Engine) fillingOver(ctx context.Context, r rule, active map[string][]string, now time.Time) error {
	if len(active) == 0 {
		return nil
	}
	forecasts, err := hostmetrics.ReadForecasts(ctx, e.db, slices.Sorted(maps.Keys(active)), nil, now)
	if err != nil {
		return err
	}
	var changes storage.AlertChanges
	for id, disks := range forecasts {
		of := make(map[string]hostmetrics.DiskForecast, len(disks))
		for mount, f := range disks {
			of[subject(id, mount)] = f
		}
		for _, s := range active[id] {
			if reason := notFilling(of, s); reason != nil {
				changes.Resolve = append(changes.Resolve, r.over(s, reason))
			}
		}
	}
	return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, now))
}

// notFilling is why the alert about subject s is over, nil when it is not.
func notFilling(of map[string]hostmetrics.DiskForecast, s string) sentence.Text {
	switch f, ok := of[s]; {
	case !ok || f.Gone:
		return sentence.Of("not_reported", "The host no longer reports it.")
	case f.Known && !f.Fills && f.Used < almostFull:
		return sentence.Of("disk_not_filling", "At %s%%, and no longer expected to be full soon.", "percent", fmt.Sprintf("%.0f", f.Used))
	}
	return nil
}

func previewFilling(ctx context.Context, db *storage.DB, r rule, now time.Time, out *Preview) error {
	return foundFilling(ctx, db, r, now, nil, out.addAll)
}
