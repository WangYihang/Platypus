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

// onNewHosts, after the id of a script, is the subject of the alert about its
// runs on new hosts.
const onNewHosts = "/new_hosts"

// ScriptOf is the script that an alert about no host is about.
func ScriptOf(subject string) string { return strings.TrimSuffix(subject, onNewHosts) }

func unscheduled() sentence.Text {
	return sentence.Of("script_unscheduled", "The script no longer runs by itself.")
}

// scriptsBySubject are the project's scripts that run by themselves, by what
// may have an alert: their schedule and their runs on new hosts.
func scriptsBySubject(ctx context.Context, db *storage.DB, projectID string) (map[string]*storage.Script, error) {
	out := map[string]*storage.Script{}
	page := storage.PageOpts{Limit: storage.MaxPageLimit}
	for {
		scripts, next, err := db.Scripts().List(ctx, projectID, page)
		if err != nil {
			return nil, err
		}
		for _, s := range scripts {
			if s.Schedule.Every != "" || s.NewHosts {
				out[s.ID] = s
			}
			if s.NewHosts {
				out[s.ID+onNewHosts] = s
			}
		}
		if page.Cursor = next; next == "" {
			return out, nil
		}
	}
}

// scripts has one alert for each script of the project that stopped to run by
// itself, or whose last scheduled run failed on some hosts, and one for each
// that failed on new hosts. A run is judged once: when it ended after the
// alert was last seen or over.
func (e *Engine) scripts(ctx context.Context, r rule) error {
	scripts, err := scriptsBySubject(ctx, e.db, r.ProjectID)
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
			changes.Resolve = append(changes.Resolve, r.over(id, unscheduled()))
		}
	}
	for id, s := range scripts {
		if err := r.scriptSubject(ctx, e.db, id, s, known[id], &changes); err != nil {
			return err
		}
	}
	return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, e.now()))
}

// scriptSubject judges s as subject, whose last alert, if any, is last.
func (r rule) scriptSubject(ctx context.Context, db *storage.DB, subject string, s *storage.Script, last *storage.Alert, out *storage.AlertChanges) error {
	from, active := r.ActiveFrom, last != nil && last.FinishedAt == 0
	if last != nil {
		from = max(from, last.LastSeenAt+1, last.FinishedAt+1)
	}
	if subject != s.ID {
		return r.newHosts(ctx, db, s, from, active, out)
	}
	return r.script(ctx, db, s, last, from, active, out)
}

// newHosts judges the runs of s on new hosts: those that failed since from
// raise the alert, which is over when none is left.
func (r rule) newHosts(ctx context.Context, db *storage.DB, s *storage.Script, from int64, active bool, out *storage.AlertChanges) error {
	failed, err := db.Scripts().FailedOnNewHosts(ctx, s.ID)
	if err != nil {
		return err
	}
	if len(failed) == 0 {
		if active {
			out.Resolve = append(out.Resolve, r.over(s.ID+onNewHosts, sentence.Of("script_new_fine", "The script no longer has failures on new hosts.")))
		}
		return nil
	}
	names, latest := make([]string, len(failed)), int64(0)
	for i, f := range failed {
		names[i], latest = f.Hostname, max(latest, f.FinishedAt)
	}
	if latest >= from {
		a := r.aboutScript(s, sentence.Of("script_failed_new", "%s failed on new hosts", "name", s.Name), hostNames(names, len(names)))
		a.Subject += onNewHosts
		out.Raise = append(out.Raise, a)
	}
	return nil
}

// hostNames names the first of n hosts.
func hostNames(names []string, n int) sentence.Text {
	names = names[:min(len(names), scriptNames)]
	if more := n - len(names); more > 0 {
		return sentence.Of("script_failed_on_more", "%s and %d more", "hosts", strings.Join(names, ", "), "count", more)
	}
	return sentence.Of("script_failed_on", "%s", "hosts", strings.Join(names, ", "))
}

// script judges the schedule of s: runs that ended since from count.
func (r rule) script(ctx context.Context, db *storage.DB, s *storage.Script, last *storage.Alert, from int64, active bool, out *storage.AlertChanges) error {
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
	if s.Schedule.Every == "" {
		if active {
			out.Resolve = append(out.Resolve, r.over(s.ID, unscheduled()))
		}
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
		sentence.Of("script_stopped_why", "The user who last saved the script is no longer allowed to run commands. Save it to start the schedule again."))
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
	hosts, _, err := db.BulkTasks().HostsPage(ctx, storage.AllHosts(), run.ID, storage.BulkHostFilter{
		States: []string{storage.BulkFailed, storage.BulkUnknown}, PageOpts: storage.PageOpts{Limit: scriptNames},
	})
	if err != nil {
		return nil, err
	}
	names := make([]string, len(hosts))
	for i, h := range hosts {
		names[i] = h.Hostname
	}
	a := r.aboutScript(s, sentence.Of("script_failed", "%s failed on %d of %d hosts", "name", s.Name, "failed", n, "hosts", run.Hosts()), hostNames(names, n))
	return &a, nil
}

// previewScripts finds the scripts that are not well now.
func previewScripts(ctx context.Context, db *storage.DB, r rule, out *Preview) error {
	scripts, err := scriptsBySubject(ctx, db, r.ProjectID)
	if err != nil {
		return err
	}
	r.ActiveFrom = 0
	for id, s := range scripts {
		var changes storage.AlertChanges
		if err := r.scriptSubject(ctx, db, id, s, nil, &changes); err != nil {
			return err
		}
		out.add(changes.Raise...)
	}
	out.Hosts, out.HostsInScope, out.HostsChecked = 0, 0, 0
	return nil
}
