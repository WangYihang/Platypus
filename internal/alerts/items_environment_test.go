package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// environment stores a collection of the plugin's version and evaluates it.
func (w *world) environment(version string, files []inventory.EnvFile, processes ...inventory.EnvProcess) {
	w.Helper()
	snap := inventory.Snapshot{Processes: processes, Files: files}
	w.must(w.db.EnvSnapshots().Save(w.Context(), w.snapshot(snap)))
	w.collected(version)
	w.poll()
}

func (w *world) collected(version string) {
	w.Helper()
	w.must(w.db.InventoryStatuses().RecordFrom(w.Context(), w.host.ID, w.host.ProjectID, storage.InventoryKindEnv,
		storage.InventoryTriggerSchedule, w.now.Unix(), "", nil, version))
}

func running(exe string, env ...string) inventory.EnvProcess {
	p := inventory.EnvProcess{User: "www", Executable: exe, Cmdline: []string{exe, "--serve"}, Cwd: "/srv", Environment: map[string]string{}}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		p.Environment[k] = v
	}
	return p
}

func TestEnvironmentChanges(t *testing.T) {
	w := newItemsWorld(t)
	etc := func(vars map[string]string) []inventory.EnvFile {
		return []inventory.EnvFile{{Path: "/etc/environment", Variables: vars}}
	}
	files := etc(map[string]string{"LANG": "C"})
	w.environment("1", files, running("/bin/web", "TOKEN=old-s3cret", "A=1"))
	w.wantChanged()

	// A new program is one change, whatever its variables are.
	w.environment("1", files, running("/bin/web", "TOKEN=old-s3cret", "A=1"), running("/bin/db", "B=1", "C=1"))
	w.wantChanged("added Program /bin/db [command working_directory]")

	// Of a value only that it changed.
	w.environment("1", etc(map[string]string{"LANG": "C", "NEW": "new-s3cret"}), running("/bin/web", "TOKEN=new-s3cret", "A=1"), running("/bin/db", "B=1", "C=1"))
	for _, c := range w.wantChanged("changed Variable TOKEN of program /bin/web [value]", "added Variable NEW of file /etc/environment []") {
		for _, d := range c.Details {
			if !d.Omitted || d.Before+d.After != "" {
				t.Errorf("details = %+v", d)
			}
		}
	}
	var rows, state string
	w.must(w.db.QueryRowContext(t.Context(), `SELECT COALESCE(MAX(details), '') FROM host_inventory_changes`).Scan(&rows))
	src := storage.AlertSource{HostID: w.host.ID, Source: storage.InventoryKindEnv}
	w.must(w.db.QueryRowContext(t.Context(), `SELECT evaluated_rev FROM alert_sources WHERE source = 'environment'`).Scan(&src.EvaluatedRev))
	raw, err := w.db.Alerts().ItemsState(t.Context(), src)
	w.must(err)
	if state = string(raw); strings.Contains(state+rows, "s3cret") || !strings.Contains(state, "TOKEN") {
		t.Errorf("state = %s", state)
	}

	// Another version of the collector starts again.
	w.environment("2", nil, running("/bin/other"))
	w.wantChanged()
	w.environment("2", nil, running("/bin/other"), running("/bin/one-more"))
	w.wantChanged("added Program /bin/one-more [command working_directory]")
}

func TestProgramsComeAndGo(t *testing.T) {
	w := newItemsWorld(t)
	web, cron := running("/bin/web", "A=1"), running("/bin/cron", "B=1")
	gone := "removed Program /bin/cron [command working_directory]"
	w.environment("1", nil, web, cron)
	seen := w.now.Add(-time.Minute).Unix()

	// Missing once is nothing yet, and the same collection counts once.
	w.environment("1", nil, web)
	w.wantChanged()
	at := w.now
	w.now = at.Add(-time.Minute)
	w.collected("1")
	w.poll()
	w.wantChanged()
	// The second time it is gone, also when nothing else changed.
	w.environment("1", nil, web)
	if c := w.wantChanged(gone)[0]; c.AfterAt != seen {
		t.Errorf("after %d, want %d", c.AfterAt, seen)
	}
	w.environment("1", nil, web)
	w.wantChanged()

	// Back within 30 days it is not new, and not soon gone again.
	w.environment("1", nil, web, cron)
	w.environment("1", nil, web)
	w.environment("1", nil, web)
	w.wantChanged()

	w.now = w.now.Add(31 * 24 * time.Hour)
	w.environment("1", nil, web, cron)
	w.wantChanged("added Program /bin/cron [command working_directory]")

	// So does a variable of a program that has several processes.
	w.environment("1", nil, web, running("/bin/cron"))
	w.wantChanged()
	w.environment("1", nil, web, running("/bin/cron"))
	w.wantChanged("removed Variable B of program /bin/cron []")
}

func TestSnapshotBeforeItsStatus(t *testing.T) {
	w := newItemsWorld(t)
	w.environment("1", nil, running("/bin/web"))
	// The new version has stored its snapshot, and not yet that it did.
	w.collected("1")
	w.now = w.now.Add(time.Minute)
	w.must(w.db.EnvSnapshots().Save(t.Context(), w.snapshot(inventory.Snapshot{Processes: []inventory.EnvProcess{running("/bin/more")}})))
	w.must(w.e.Poll(t.Context()))
	w.wantChanged()
	w.collected("2")
	w.poll()
	w.wantChanged()
}
