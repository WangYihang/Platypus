package alerts

import (
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// night stores a run of s that ended now with the states of its hosts.
func (w *world) night(s *storage.Script, scheduled bool, states ...string) {
	w.Helper()
	w.now = w.now.Add(time.Hour)
	hosts := make([]*storage.BulkTaskHost, len(states))
	for i, state := range states {
		hosts[i] = &storage.BulkTaskHost{HostID: fmt.Sprint(i), AgentID: fmt.Sprint(i), Hostname: fmt.Sprintf("web-%d", i), State: state}
	}
	w.must(w.db.BulkTasks().Create(w.Context(), &storage.BulkTask{
		ID: fmt.Sprint("run", w.now.Unix()), ProjectID: s.ProjectID, Kind: "exec", MaxConcurrency: 1, ScriptID: s.ID, Scheduled: scheduled, CreatedAt: w.now.UnixMilli(),
	}, "", hosts))
	w.timer(time.Minute)
}

func TestScheduledScriptFailed(t *testing.T) {
	w := newWorld(t, 1)
	const failed, stopped = "Clean failed on 2 of 3 hosts", "The schedule of Clean has stopped"
	open, over := []string{storage.AlertOpen, storage.AlertAcknowledged}, storage.AlertResolved
	s := &storage.Script{
		ProjectID: w.host.ProjectID, Name: "Clean", Text: "true", Interpreter: "sh", TimeoutSec: 1, UpdatedBy: "u",
		Schedule: storage.Schedule{Every: storage.EveryDay, At: "03:00", TimeZone: "UTC"}, NextRunAt: 1,
	}
	w.must(w.db.Scripts().Create(w.Context(), s, 1, w.now))

	w.night(s, true, storage.BulkSucceeded, storage.BulkOffline)
	w.night(s, false, storage.BulkFailed)
	w.want(w.titles())

	w.night(s, true, storage.BulkFailed, storage.BulkUnknown, storage.BulkSucceeded)
	w.want(w.titles(open...), failed)
	a := w.alerts()[0]
	if a.Detail != "web-0, web-1" || a.HostID != "" || a.Subject != s.ID {
		t.Errorf("alert %+v", a)
	}
	// Neither time, nor another server, nor a run by hand changes it.
	w.timer(time.Hour)
	w.must(w.engine().Timer(w.Context()))
	w.night(s, false, storage.BulkSucceeded)
	if a = w.alerts()[0]; a.State != storage.AlertOpen || a.Count != 1 {
		t.Errorf("judged again: %+v", a)
	}
	w.night(s, true, storage.BulkSucceeded)
	w.want(w.titles(over), failed)

	w.now = w.now.Add(time.Hour)
	w.must(w.db.Scripts().Stop(w.Context(), s, w.now))
	w.timer(time.Minute)
	w.want(w.titles(open...), stopped)
	w.must(w.db.Scripts().Update(w.Context(), s, w.now))
	w.timer(time.Minute)
	w.want(w.titles(open...))

	w.now = w.now.Add(24 * time.Hour)
	w.night(s, true, storage.BulkFailed, storage.BulkFailed, storage.BulkSucceeded)
	w.want(w.titles(open...), failed)
	if p, err := PreviewRule(w.Context(), w.db, *w.rule(storage.AlertScriptFailed), w.now, 0); err != nil || p.Found != 1 || p.HostsInScope != 0 {
		t.Errorf("preview %+v, %v", p, err)
	}
	w.must(w.db.Scripts().Delete(w.Context(), s.ID))
	w.timer(time.Minute)
	w.want(w.titles(open...))
}

// Runs on new hosts have an alert of their own, until the script succeeded on
// each of them or the host is gone.
func TestScriptFailedOnNewHosts(t *testing.T) {
	w := newWorld(t, 3)
	hosts := w.fleet.Hosts[0]
	open := []string{storage.AlertOpen, storage.AlertAcknowledged}
	s := &storage.Script{ProjectID: w.host.ProjectID, Name: "Tools", Text: "true", Interpreter: "sh", TimeoutSec: 1, UpdatedBy: "u"}
	w.must(w.db.Scripts().Create(w.Context(), s, 1, w.now))
	w.exec(`UPDATE scripts SET new_hosts = 1`)
	run := func(h *storage.Host, isNew bool, state string) {
		w.Helper()
		w.now = w.now.Add(time.Hour)
		w.must(w.db.BulkTasks().Create(w.Context(), &storage.BulkTask{
			ID: fmt.Sprint("run", w.now.Unix()), ProjectID: s.ProjectID, Kind: "exec", MaxConcurrency: 1, ScriptID: s.ID, NewHosts: isNew, CreatedAt: w.now.UnixMilli(),
		}, "", []*storage.BulkTaskHost{{HostID: h.ID, AgentID: h.AgentID, Hostname: h.Hostname, State: state}}))
		w.timer(time.Minute)
	}
	run(hosts[0], true, storage.BulkSucceeded)
	w.want(w.titles())
	run(hosts[1], true, storage.BulkFailed)
	run(hosts[2], true, storage.BulkUnknown)
	w.want(w.titles(open...), "Tools failed on new hosts")
	a := w.alerts()[0]
	if a.Detail != "host-00001, host-00002" || a.HostID != "" || ScriptOf(a.Subject) != s.ID || alertPath(a) != "/activity/scripts/"+s.ID {
		t.Errorf("alert %+v", a)
	}
	run(hosts[1], false, storage.BulkSucceeded)
	w.want(w.titles(open...), "Tools failed on new hosts")
	if runs, err := w.db.Scripts().RunsOnNewHost(w.Context(), hosts[1].ID); err != nil || len(runs) != 1 || !runs[0].SucceededLater {
		t.Errorf("runs %+v, %v", runs, err)
	}
	w.exec(`DELETE FROM hosts WHERE id = ?`, hosts[2].ID)
	w.timer(time.Minute)
	w.want(w.titles(open...))

	w.now = w.now.Add(time.Hour)
	w.must(w.db.Scripts().Stop(w.Context(), s, w.now))
	w.timer(time.Minute)
	w.want(w.titles(open...), "The schedule of Tools has stopped")
}

func TestAlertAboutNoHost(t *testing.T) {
	a := storage.NoticedAlert{Event: storage.AlertEventOpened, Alert: &storage.Alert{Subject: "s1", Severity: "medium", Title: "Clean failed on 1 of 3 hosts"}}
	if got := (message{clock: message{}.newClock()}).alertLine(a, true); got != "[medium] Clean failed on 1 of 3 hosts" {
		t.Errorf("line %q", got)
	}
	if got := alertPath(a.Alert); got != "/activity/scripts/s1" {
		t.Errorf("path %q", got)
	}
}
