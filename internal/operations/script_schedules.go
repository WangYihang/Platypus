package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	scriptTick = 2 * time.Second
	// scriptCatchUp is how late a run may still begin. What is meant for the
	// night should not start in the morning.
	scriptCatchUp = time.Hour
	// KeptScriptRuns is how many scheduled runs of a script are kept.
	KeptScriptRuns = 30
)

// RunScriptSchedules begins the runs of scripts that are due, and those on new
// hosts, until ctx ends.
// It is for the leader; a second one at the same time begins none twice.
func (s *Service) RunScriptSchedules(ctx context.Context) {
	t := time.NewTicker(scriptTick)
	defer t.Stop()
	hosts := time.NewTicker(scriptNewHostTick)
	defer hosts.Stop()
	start := s.startDueScripts
	for {
		err := log.Guard("the schedules of scripts", func() error { return start(ctx) })
		if err != nil && ctx.Err() == nil {
			log.L.WarnContext(ctx, "scripts.schedule_failed", "error", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			start = s.startDueScripts
		case <-hosts.C:
			start = s.startOnNewHosts
		}
	}
}

func (s *Service) startDueScripts(ctx context.Context) error {
	due, err := s.db.Scripts().Due(ctx, s.now())
	if err != nil {
		return err
	}
	var failed error
	for _, v := range due {
		failed = errors.Join(failed, s.startDueScript(ctx, v))
	}
	return failed
}

// startDueScript moves the next run first and starts this one after that: a
// crash in between loses a run and never doubles one.
func (s *Service) startDueScript(ctx context.Context, v *storage.Script) error {
	repo, now := s.db.Scripts(), s.now()
	next, err := schedule.Next(v.Schedule, now)
	if err != nil {
		return err
	}
	won, err := repo.Advance(ctx, v, next)
	if err != nil || !won {
		return err
	}
	busy, err := s.db.BulkTasks().ScriptRuns(ctx, v.ID)
	switch {
	case err != nil:
		return errors.Join(err, repo.Skip(ctx, v, storage.ScriptSkippedError, v.NextRunAt))
	case now.Sub(time.UnixMilli(v.NextRunAt)) > scriptCatchUp:
		return repo.Skip(ctx, v, storage.ScriptSkippedLate, v.NextRunAt)
	case busy:
		return repo.Skip(ctx, v, storage.ScriptSkippedOverlap, v.NextRunAt)
	}
	return errors.Join(s.runByItself(ctx, v, nil, v.NextRunAt), s.db.BulkTasks().KeepScheduled(ctx, v.ID, KeptScriptRuns))
}

// runByItself runs v, on its hosts or on newHosts, and notes why it did not
// though it was due at.
func (s *Service) runByItself(ctx context.Context, v *storage.Script, newHosts []string, at int64) error {
	repo := s.db.Scripts()
	err := s.runAsSaved(ctx, v, newHosts)
	switch {
	case err == nil && v.Skipped == storage.ScriptSkippedError && newHosts != nil:
		return repo.Skip(ctx, v, "", 0)
	case err == nil, errors.Is(err, storage.ErrHostNotNew):
		return nil
	case denied(err):
		return repo.Stop(ctx, v, s.now())
	case errors.Is(err, errNoScriptHosts):
		return repo.Skip(ctx, v, storage.ScriptSkippedNoHosts, at)
	}
	return errors.Join(err, repo.Skip(ctx, v, storage.ScriptSkippedError, at))
}

// runAsSaved runs v as who saved it last, as they are now, so that it is
// authorized and recorded like any other run.
func (s *Service) runAsSaved(ctx context.Context, v *storage.Script, newHosts []string) error {
	caller, err := storedCaller(ctx, s.db, v.UpdatedBy, v.TokenID, OriginSchedule)
	if err != nil {
		return refuse(fromAuthz(err))
	}
	_, err = s.RunScript.Do(ctx, caller, &RunScriptRequest{
		ScriptRequest: ScriptRequest{Project: v.ProjectID, ID: v.ID}, Agents: newHosts, Revision: v.Revision, scheduled: newHosts == nil, newHosts: newHosts != nil,
	})
	return err
}
