package recording

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
)

// retentionBatch is how many recordings one query of the retention
// sweep fetches.
const retentionBatch = 500

// Expired is what one retention sweep deleted.
type Expired struct {
	Count int
	Bytes int64
	// Projects counts the deleted recordings per project id.
	Projects map[string]int
}

func (e *Expired) add(rec *storage.TerminalRecording) {
	if e.Projects == nil {
		e.Projects = map[string]int{}
	}
	e.Count++
	e.Bytes += rec.SizeBytes
	e.Projects[rec.ProjectID]++
}

// DeleteFinishedBefore deletes the finished recordings that started before
// cutoff: first the cast, then the row, so that a failure leaves the row for
// the next sweep. It stops at the first error. Two sweeps at once do no harm.
func (m *Manager) DeleteFinishedBefore(ctx context.Context, cutoff time.Time) (Expired, error) {
	var res Expired
	if m.db == nil || m.objects == nil {
		return res, nil
	}
	repo := m.db.TerminalRecordings()
	for {
		recs, err := repo.ListFinishedBefore(ctx, cutoff, retentionBatch)
		if err != nil {
			return res, err
		}
		for _, rec := range recs {
			if err := m.expire(ctx, rec); err != nil {
				return res, err
			}
			res.add(rec)
		}
		if len(recs) < retentionBatch {
			return res, nil
		}
	}
}

func (m *Manager) expire(ctx context.Context, rec *storage.TerminalRecording) error {
	err := m.DeleteFile(ctx, rec)
	if err == nil {
		err = m.db.TerminalRecordings().Delete(ctx, rec.ID)
	}
	if err == nil && !isPacked(rec.FilePath) {
		return m.DeleteFile(ctx, rec) // it may have been packed between the two
	}
	return err
}

// Reaper deletes recordings older than the retention window,
// hourly. Run it on one replica only (the cluster leader); running it
// on several at once is still safe, see DeleteFinishedBefore.
type Reaper struct {
	m        *Manager
	logger   *slog.Logger
	interval time.Duration
	now      func() time.Time
}

// NewReaper builds a Reaper over m sweeping every hour.
func NewReaper(m *Manager, logger *slog.Logger) *Reaper {
	if logger == nil {
		logger = slog.Default()
	}
	return &Reaper{
		m:        m,
		logger:   logger.With(slog.String("component", "recording.reaper")),
		interval: time.Hour,
		now:      time.Now,
	}
}

// Run sweeps a minute after start and then every interval, until ctx
// is cancelled.
func (r *Reaper) Run(ctx context.Context) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			r.Sweep(ctx)
		}
		wait = r.interval
	}
}

// Sweep runs one retention pass and records one activity row for it
// (recording.retention_delete) when it deleted anything or failed.
// Errors are logged, never returned: the next sweep retries.
func (r *Reaper) Sweep(ctx context.Context) Expired {
	days := r.m.RetentionDays()
	if days <= 0 {
		return Expired{}
	}
	cutoff := r.now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	res, err := r.m.DeleteFinishedBefore(ctx, cutoff)
	if errors.Is(err, context.Canceled) {
		err = nil // shutdown: record what was deleted so far
	}
	if res.Count == 0 && err == nil {
		return res
	}
	in := activity.Input{
		ActorType: storage.ActorTypeSystem, ActorUser: "system:retention",
		Category: storage.CategorySession, Action: "recording.retention_delete",
		TargetType: "recording", Outcome: storage.OutcomeSuccess,
		Meta: map[string]any{
			"deleted": res.Count, "bytes": res.Bytes, "projects": res.Projects,
			"retention_days": days, "cutoff": cutoff.Format(time.RFC3339),
		},
	}
	if err != nil {
		in.Outcome, in.Error = storage.OutcomeError, err.Error()
		r.logger.Warn("recording retention", slog.Int("deleted", res.Count), slog.String("error", err.Error()))
	} else {
		r.logger.Info("recordings purged", slog.Int("deleted", res.Count), slog.Int64("bytes", res.Bytes),
			slog.Int("retention_days", days))
	}
	activity.RecordWithContext(context.WithoutCancel(ctx), in)
	return res
}
