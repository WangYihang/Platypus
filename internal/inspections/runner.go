package inspections

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	tick = 2 * time.Second
	// batch is how many hosts are judged and stored at once.
	batch = 100
	// giveUpAfter ends a run that keeps failing, so that the next one can
	// begin.
	giveUpAfter = time.Hour
)

// Runner begins the runs that are due and does all that were started. It runs on the leader; a run that
// it did not finish is continued by the next one.
type Runner struct {
	db     *storage.DB
	logger *slog.Logger
	now    func() time.Time
	// OnChange runs after a run of the project has begun by itself or ended.
	OnChange func(projectID string)
}

func NewRunner(db *storage.DB, logger *slog.Logger) *Runner {
	return &Runner{db: db, logger: logger.With(slog.String("component", "inspections")), now: time.Now}
}

// Run does what there is to do until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		if err := r.Sweep(ctx); err != nil && ctx.Err() == nil {
			r.logger.Warn("inspection failed, trying again", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// startDue begins a run of each inspection whose time has come: one, however
// many were missed.
func (r *Runner) startDue(ctx context.Context) error {
	due, err := r.db.Inspections().Due(ctx, r.now())
	if err != nil {
		return err
	}
	var failed error
	for _, i := range due {
		next, err := schedule.Next(i.Schedule, r.now())
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		started, err := r.db.Inspections().StartDue(ctx, i, next, r.now())
		failed = errors.Join(failed, err)
		if started {
			r.changed(i.ProjectID)
		}
	}
	return failed
}

func (r *Runner) changed(projectID string) {
	if r.OnChange != nil {
		r.OnChange(projectID)
	}
}

// Sweep begins what is due, then does the runs that are not finished, one
// after the other.
func (r *Runner) Sweep(ctx context.Context) error {
	failed := r.startDue(ctx)
	runs, err := r.db.Inspections().UnfinishedRuns(ctx)
	if err != nil {
		return errors.Join(failed, err)
	}
	for _, run := range runs {
		err := log.Guard("an inspection", func() error { return r.do(ctx, run) })
		if ctx.Err() != nil {
			return ctx.Err()
		}
		problem := ""
		if err != nil {
			failed = errors.Join(failed, err)
			if r.now().Sub(time.UnixMilli(run.StartedAt)) < giveUpAfter {
				continue
			}
			problem = "Given up after an hour: " + err.Error()
		}
		if err := r.db.Inspections().FinishRun(ctx, run, problem, r.now()); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		r.changed(run.ProjectID)
	}
	return failed
}

// do judges the hosts that the run does not have yet.
func (r *Runner) do(ctx context.Context, run *storage.InspectionRun) error {
	repo := r.db.Inspections()
	policies, err := r.db.InventoryPolicies().All(ctx)
	if err != nil {
		return err
	}
	after, err := repo.LastHost(ctx, run.ID)
	if err != nil {
		return err
	}
	j := &judge{run: run, policies: policies, now: r.now()}
	needs := j.needs()
	for {
		hosts, err := repo.InspectedHosts(ctx, run.ProjectID, run.Scope, needs, after, batch)
		if err != nil || len(hosts) == 0 {
			return err
		}
		judged := make([]storage.InspectionHost, len(hosts))
		for i, h := range hosts {
			judged[i] = j.host(h)
		}
		if err := repo.AddHosts(ctx, run.ID, judged); err != nil {
			return err
		}
		after = hosts[len(hosts)-1].ID
	}
}
