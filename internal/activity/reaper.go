package activity

import (
	"context"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// RetentionProvider supplies the current retention windows in days.
// Implementations consult the settings registry live so a runtime
// edit is picked up on the next reap tick. 0 disables that retention.
type RetentionProvider interface {
	AuditRetentionDays() int
	// ResumableJobRetentionDays bounds how long finished resumable jobs
	// are kept.
	ResumableJobRetentionDays() int
	// ClosedSessionRetentionDays bounds how long closed sessions are
	// kept.
	ClosedSessionRetentionDays() int
	// BulkTaskRetentionDays bounds how long finished bulk tasks are
	// kept.
	BulkTaskRetentionDays() int
	// AlertRetentionDays bounds how long finished alerts are kept.
	AlertRetentionDays() int
	// ReportRetentionDays bounds how long host reports are kept.
	ReportRetentionDays() int
	// InspectionRetentionDays bounds how long inspection runs are kept.
	InspectionRetentionDays() int
}

// Reaper runs a background loop that deletes audit rows older than
// the current retention window. It re-reads the window on every tick
// so admin edits take effect without a restart.
type Reaper struct {
	db       *storage.DB
	settings RetentionProvider
	logger   *slog.Logger
	// interval between sweeps. Default 1 hour; kept short enough
	// that edits feel responsive without pounding the DB.
	interval time.Duration
}

// NewReaper constructs a Reaper. db must be non-nil. settings may
// return 0 from AuditRetentionDays to disable retention; the reaper
// then runs but issues no deletes.
func NewReaper(db *storage.DB, settings RetentionProvider, logger *slog.Logger) *Reaper {
	if logger == nil {
		logger = slog.Default()
	}
	return &Reaper{
		db:       db,
		settings: settings,
		logger:   logger.With(slog.String("component", "activity.reaper")),
		interval: time.Hour,
	}
}

// Run blocks until ctx is cancelled, sweeping on the configured
// interval. Errors from the delete are logged but never propagated
// — the audit log is best-effort maintenance.
func (r *Reaper) Run(ctx context.Context) {
	// First sweep after one interval, not immediately, to let the
	// server finish booting before touching the DB.
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.sweep(ctx)
		}
	}
}

// endedMuteDays is how long a mute stays in the list after its end.
const endedMuteDays = 90

func (r *Reaper) sweep(ctx context.Context) {
	r.purge("audit", r.settings.AuditRetentionDays(), func(cutoff time.Time) (int64, error) {
		return r.db.Activities().DeleteOlderThan(ctx, cutoff)
	})
	r.purge("resumable_job", r.settings.ResumableJobRetentionDays(), func(cutoff time.Time) (int64, error) {
		return r.db.ResumableJobs().DeleteFinishedOlderThan(ctx, cutoff.UnixMilli())
	})
	r.purge("session", r.settings.ClosedSessionRetentionDays(), func(cutoff time.Time) (int64, error) {
		old, err := r.db.Sessions().DeleteClosedOlderThan(ctx, cutoff)
		if err != nil {
			return old, err
		}
		many, err := r.db.Sessions().DeleteClosedBeyond(ctx, storage.MaxSessionsOfHost)
		return old + many, err
	})
	r.purge("bulk_task", r.settings.BulkTaskRetentionDays(), func(cutoff time.Time) (int64, error) {
		return r.db.BulkTasks().DeleteFinishedOlderThan(ctx, cutoff)
	})
	r.purge("alert", r.settings.AlertRetentionDays(), func(cutoff time.Time) (int64, error) {
		return r.db.Alerts().DeleteFinishedOlderThan(ctx, cutoff)
	})
	r.purge("alert_delivery", r.settings.AlertRetentionDays(), func(cutoff time.Time) (int64, error) {
		return r.db.Alerts().DeleteDeliveriesOlderThan(ctx, cutoff)
	})
	r.purge("alert_mute", endedMuteDays, func(cutoff time.Time) (int64, error) {
		return r.db.Alerts().DeleteMutesEndedBefore(ctx, cutoff)
	})
	r.purge("host_report", r.settings.ReportRetentionDays(), func(cutoff time.Time) (int64, error) {
		return r.db.HostReports().DeleteOlderThan(ctx, cutoff)
	})
	r.purge("inspection_run", r.settings.InspectionRetentionDays(), func(cutoff time.Time) (int64, error) {
		return r.db.Inspections().DeleteRunsOlderThan(ctx, cutoff)
	})
}

// purge deletes the rows of kind older than days; 0 keeps them all.
func (r *Reaper) purge(kind string, days int, deleteBefore func(cutoff time.Time) (int64, error)) {
	if days <= 0 {
		return // retention disabled
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	n, err := deleteBefore(cutoff)
	if err != nil {
		r.logger.Warn("delete older than",
			slog.String("kind", kind),
			slog.String("cutoff", cutoff.Format(time.RFC3339)),
			slog.String("error", err.Error()))
		return
	}
	if n > 0 {
		r.logger.Info("purged",
			slog.String("kind", kind),
			slog.Int64("rows", n),
			slog.Int("retention_days", days),
			slog.String("cutoff", cutoff.Format(time.RFC3339)))
	}
}
