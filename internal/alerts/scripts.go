package alerts

import (
	"context"
	"strings"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// scriptNames is how many of the hosts a script failed on are named.
const scriptNames = 10

// scriptStopped is the code of the title of a schedule that turned itself off.
const scriptStopped = "script_stopped"

// scheduledScripts are the project's scripts that have a schedule, by id.
func scheduledScripts(ctx context.Context, db *storage.DB, projectID string) (map[string]*storage.Script, error) {
	out := map[string]*storage.Script{}
	page := storage.PageOpts{Limit: storage.MaxPageLimit}
	for {
		scripts, next, err := db.Scripts().List(ctx, projectID, page)
		if err != nil {
			return nil, err
		}
		for _, s := range scripts {
			if s.Schedule.Every != "" {
				out[s.ID] = s
			}
		}
		if page.Cursor = next; next == "" {
			return out, nil
		}
	}
}

// scripts has one alert for each script of the project whose schedule turned
// itself off, or whose last scheduled run failed on some hosts. A run is
// judged once: when it ended after the alert was last seen or over.
func (e *Engine) scripts(ctx context.Context, r rule) error {
	scripts, err := scheduledScripts(ctx, e.db, r.ProjectID)
	if err != nil {
		return err
	}
	known, err := e.db.Alerts().LastOfSubjects(ctx, r.ID)
	if err != nil {
		return err
	}
	var changes storage.AlertChanges
	for id, a := range known {
		if a.FinishedAt == 0 && scripts[id] == nil {
			changes.Resolve = append(changes.Resolve, r.over(id, sentence.Of("script_unscheduled", "The script no longer runs by itself.")))
		}
	}
	for id, s := range scripts {
		if err := r.script(ctx, e.db, s, known[id], &changes); err != nil {
			return err
		}
	}
	return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, e.now()))
}

// script judges s, whose last alert, if any, is last.
func (r rule) script(ctx context.Context, db *storage.DB, s *storage.Script, last *storage.Alert, out *storage.AlertChanges) error {
	from, active := r.ActiveFrom, last != nil && last.FinishedAt == 0
	if last != nil {
		from = max(from, last.LastSeenAt+1, last.FinishedAt+1)
	}
	if s.StoppedAt > 0 {
		if s.StoppedAt >= from {
			out.Raise = append(out.Raise, r.stopped(s))
		}
		return nil
	}
	if active && len(last.Texts.Title) > 0 && last.Texts.Title[0].Code == scriptStopped {
		out.Resolve = append(out.Resolve, r.over(s.ID, sentence.Of("script_runs_again", "The schedule was started again.")))
		return nil
	}
	run, err := db.BulkTasks().LastScheduled(ctx, s.ID)
	if err != nil || run == nil || run.FinishedAt < from {
		return err
	}
	failed, err := r.failed(ctx, db, s, run)
	switch {
	case failed != nil:
		out.Raise = append(out.Raise, *failed)
	case err == nil && active:
		out.Resolve = append(out.Resolve, r.over(s.ID, sentence.Of("script_fine", "The last run had no failures.")))
	}
	return err
}

func (r rule) stopped(s *storage.Script) storage.AlertRaise {
	return r.aboutScript(s, sentence.Of(scriptStopped, "The schedule of %s has stopped", "name", s.Name),
		sentence.Of("script_stopped_why", "Who saved the script last may no longer run commands. Save it to start the schedule again."))
}

func (r rule) aboutScript(s *storage.Script, title, detail sentence.Text) storage.AlertRaise {
	a := r.raise("", "", "", r.Severity, title, detail)
	a.Subject = s.ID
	return a
}

// failed is the alert about a run of s, nil when no host failed. One of which
// nobody knows how it ended counts, an offline one does not.
func (r rule) failed(ctx context.Context, db *storage.DB, s *storage.Script, run *storage.BulkTask) (*storage.AlertRaise, error) {
	n := run.Counts[storage.BulkFailed] + run.Counts[storage.BulkUnknown]
	if n == 0 {
		return nil, nil
	}
	hosts, _, err := db.BulkTasks().HostsPage(ctx, run.ID, storage.BulkHostFilter{
		States: []string{storage.BulkFailed, storage.BulkUnknown}, PageOpts: storage.PageOpts{Limit: scriptNames},
	})
	if err != nil {
		return nil, err
	}
	names := make([]string, len(hosts))
	for i, h := range hosts {
		names[i] = h.Hostname
	}
	detail := sentence.Of("script_failed_on", "%s", "hosts", strings.Join(names, ", "))
	if more := n - len(names); more > 0 {
		detail = sentence.Of("script_failed_on_more", "%s and %d more", "hosts", strings.Join(names, ", "), "count", more)
	}
	a := r.aboutScript(s, sentence.Of("script_failed", "%s failed on %d of %d hosts", "name", s.Name, "failed", n, "hosts", run.Hosts()), detail)
	return &a, nil
}

// previewScripts finds the scripts that are not well now.
func previewScripts(ctx context.Context, db *storage.DB, r rule, out *Preview) error {
	scripts, err := scheduledScripts(ctx, db, r.ProjectID)
	if err != nil {
		return err
	}
	r.ActiveFrom = 0
	for _, s := range scripts {
		var changes storage.AlertChanges
		if err := r.script(ctx, db, s, nil, &changes); err != nil {
			return err
		}
		out.add(changes.Raise...)
	}
	out.Hosts, out.HostsInScope, out.HostsChecked = 0, 0, 0
	return nil
}
