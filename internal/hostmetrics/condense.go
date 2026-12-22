package hostmetrics

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	condenseEvery = 15 * time.Minute
	// settle is how long after its end an hour is condensed: samples
	// held by an agent without a link come late.
	settle = maxAge + 2*flushEvery + time.Minute
	// hostBatch is how many hosts' hours are written at once.
	hostBatch = 100
)

// Retention supplies how long usage is kept, in days; the settings
// registry implements it. 0 keeps it for ever.
type Retention interface {
	MetricsMinutesRetentionDays() int
	MetricsHoursRetentionDays() int
}

// Condenser writes a row per host and hour from its minutes, and deletes
// minutes and hours that are too old. It runs on the leader replica. It
// goes on from the last hour of each host, so it can stop anywhere, and
// two at once do no harm.
type Condenser struct {
	db        *storage.DB
	retention Retention
	logger    *slog.Logger
	now       func() time.Time
}

// NewCondenser builds a condenser.
func NewCondenser(db *storage.DB, retention Retention, logger *slog.Logger) *Condenser {
	if logger == nil {
		logger = slog.Default()
	}
	return &Condenser{db: db, retention: retention, logger: logger.With(slog.String("component", "hostmetrics")), now: time.Now}
}

// Run condenses until ctx is cancelled.
func (c *Condenser) Run(ctx context.Context) {
	ticker := time.NewTicker(condenseEvery)
	defer ticker.Stop()
	for {
		if err := c.Sweep(ctx); err != nil && ctx.Err() == nil {
			c.logger.Warn("usage not condensed", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep condenses every hour that is over and deletes what is too old.
func (c *Condenser) Sweep(ctx context.Context) error {
	spans, err := c.db.HostUsage().Spans(ctx)
	if err != nil {
		return err
	}
	now := c.now().UTC()
	until := now.Add(-settle).Truncate(time.Hour)
	for batch := range slices.Chunk(spans, hostBatch) {
		if err := c.condense(ctx, batch, until); err != nil {
			return err
		}
		// Only minutes that are in an hour by now are deleted.
		if err := c.purge(ctx, batch, now, until); err != nil {
			return err
		}
	}
	// The kills are kept as long as the hours.
	var cutoff time.Time
	if days := c.retention.MetricsHoursRetentionDays(); days > 0 {
		cutoff = now.AddDate(0, 0, -days)
	}
	return c.db.OomKills().Purge(ctx, cutoff)
}

func (c *Condenser) condense(ctx context.Context, batch []storage.UsageSpan, until time.Time) error {
	var rows []storage.UsageRow
	for _, s := range batch {
		from := s.FirstMinute.Truncate(time.Hour)
		if !s.LastHour.IsZero() {
			from = later(from, s.LastHour.Add(time.Hour))
		}
		if s.LastMinute.Before(from) || !from.Before(until) {
			continue
		}
		minutes, err := c.db.HostUsage().List(ctx, storage.UsageMinutes, s.HostID, from, until)
		if err != nil {
			return err
		}
		for _, hour := range storage.CondenseUsage(minutes, time.Hour) {
			hour.Services = nil // about a minute, not an hour
			rows = append(rows, storage.UsageRow{HostID: s.HostID, HostUsage: hour})
		}
	}
	return c.db.HostUsage().Insert(ctx, storage.UsageHours, rows)
}

func (c *Condenser) purge(ctx context.Context, batch []storage.UsageSpan, now, until time.Time) error {
	ids := make([]string, len(batch))
	for i, s := range batch {
		ids[i] = s.HostID
	}
	for _, p := range []struct {
		table storage.UsageTable
		days  int
	}{
		{storage.UsageMinutes, c.retention.MetricsMinutesRetentionDays()},
		{storage.UsageHours, c.retention.MetricsHoursRetentionDays()},
	} {
		if p.days <= 0 {
			continue
		}
		cutoff := now.AddDate(0, 0, -p.days)
		if cutoff.After(until) {
			cutoff = until
		}
		if _, err := c.db.HostUsage().DeleteBefore(ctx, p.table, ids, cutoff); err != nil {
			return err
		}
	}
	return nil
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
