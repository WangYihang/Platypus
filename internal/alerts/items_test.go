package alerts

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/autostart"
	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

func newItemsWorld(t *testing.T) *world {
	w := newWorld(t, 1)
	w.e.ItemKey = changes.Key("a key of the server")
	return w
}

func (w *world) snapshot(audit any, content ...any) *storage.HostSnapshot {
	w.Helper()
	payload, err := json.Marshal(audit)
	w.must(err)
	hash, err := json.Marshal(append(content, audit))
	w.must(err)
	return &storage.HostSnapshot{
		HostID: w.host.ID, ProjectID: w.host.ProjectID, CollectedAtUnix: w.now.Unix(), Payload: payload, ContentHash: string(hash),
	}
}

func (w *world) autostart(cover hostaudit.Coverage, entries ...*storage.AutostartEntry) {
	w.Helper()
	w.must(w.db.Autostart().Save(w.Context(), w.snapshot(autostart.Audit{Coverage: cover}, entries), entries, nil))
	w.recorded(storage.InventoryKindAutostart)
	w.poll()
}

func (w *world) containers(runtimes []containers.Runtime, list ...*storage.Container) {
	w.Helper()
	audit := containers.Audit{Runtimes: runtimes}
	for _, r := range runtimes {
		if r.Unanswered() {
			audit.Missing(r.Runtime)
		}
	}
	w.must(w.db.Containers().Save(w.Context(), w.snapshot(audit, list), list, nil, nil))
	w.recorded(storage.InventoryKindContainers)
	w.poll()
}

func (w *world) ssh(audit sshaudit.Audit, keys ...*storage.SSHKey) {
	w.Helper()
	w.must(w.db.SSHAudits().Save(w.Context(), w.snapshot(audit, keys), keys, func(storage.SharedKeys) []*storage.AuditFinding { return nil }))
	w.recorded(storage.InventoryKindSSHAudit)
	w.poll()
}

// changed takes the changes recorded since the last call, in order.
func (w *world) changed() []*storage.InventoryChange {
	w.Helper()
	out, next, err := w.db.InventoryChanges().List(w.Context(), storage.InventoryChangeFilter{
		ProjectID: w.host.ProjectID, HostID: w.host.ID, PageOpts: storage.PageOpts{Limit: 200},
	})
	if err != nil || next != "" {
		w.Fatalf("changes: %q, %v", next, err)
	}
	_, err = w.db.InventoryChanges().DeleteBefore(w.Context(), w.now.Unix()+1, 0)
	w.must(err)
	slices.Reverse(out)
	return out
}

func (w *world) wantChanged(want ...string) []*storage.InventoryChange {
	w.Helper()
	rows := w.changed()
	got := []string{}
	for _, c := range rows {
		fields := []string{}
		for _, f := range c.Details {
			fields = append(fields, f.Field)
		}
		got = append(got, c.Change+" "+c.Title+" ["+strings.Join(fields, " ")+"]")
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		w.Fatalf("changes = %q\nwant %q", got, want)
	}
	return rows
}

func cronLine(line int64, schedule, command string) *storage.AutostartEntry {
	return &storage.AutostartEntry{
		Kind: storage.AutostartCron, Scope: "system", User: "root", Name: "backup", Path: "/etc/cron.d/backup", Line: line, Schedule: schedule, Enabled: true,
		Commands: []storage.AutostartCommand{{Command: command}}, AutostartDetails: storage.AutostartDetails{Mode: 0o644, MtimeUnix: 77},
	}
}

func unit(name string, mode uint32) *storage.AutostartEntry {
	return &storage.AutostartEntry{
		Kind: storage.AutostartSystemd, Scope: "system", User: "root", Name: name, Path: "/etc/systemd/system/" + name, Enabled: true,
		Commands: []storage.AutostartCommand{{Directive: "ExecStart", Command: "/usr/bin/" + name}}, AutostartDetails: storage.AutostartDetails{Mode: mode},
	}
}

func TestAutostartChanges(t *testing.T) {
	w := newItemsWorld(t)
	a, b := unit("a", 0o644), unit("b", 0o644)
	w.autostart(hostaudit.Coverage{}, a, cronLine(1, "@daily", "one"), cronLine(2, "@daily", "two"))
	w.wantChanged() // what the others are compared with
	first := w.now.Add(-time.Minute).Unix()

	b.Flags = []storage.AutostartFlag{{Flag: "x", Severity: storage.SeverityLow}, {Flag: "y", Severity: storage.SeverityHigh}}
	at := w.now.Unix()
	w.autostart(hostaudit.Coverage{}, a, b, cronLine(1, "@daily", "one"), cronLine(2, "@daily", "two"))
	c := w.wantChanged("added Unit /etc/systemd/system/b [command enabled mode]")[0]
	if c.SeenAt != at || c.AfterAt != first || c.Severity != storage.SeverityHigh || c.User != "root" || c.Kind != "autostart" || c.Place != "/etc/systemd/system/b" {
		t.Errorf("row = %+v", c)
	}

	// Lines that moved are the same; an edited one is one change.
	w.autostart(hostaudit.Coverage{}, a, b, cronLine(4, "@daily", "one"), cronLine(9, "@hourly", "two"))
	c = w.wantChanged("changed Cron job in /etc/cron.d/backup [schedule]")[0]
	if d := c.Details[0]; d.Before != "@daily" || d.After != "@hourly" || c.HostTime != 77 {
		t.Errorf("row = %+v", c)
	}
	// Two edited lines cannot be told apart.
	w.autostart(hostaudit.Coverage{}, a, b, cronLine(4, "@daily", "three"), cronLine(9, "@hourly", "four"))
	if rows := w.changed(); len(rows) != 4 {
		t.Errorf("%d rows", len(rows))
	}

	w.autostart(hostaudit.Coverage{}, unit("a", 0o666), cronLine(4, "@daily", "three"), cronLine(9, "@hourly", "four"))
	w.wantChanged("changed Unit /etc/systemd/system/a [mode]", "removed Unit /etc/systemd/system/b [command enabled mode]")

	// The same content again: no change, and the next one is after it.
	w.autostart(hostaudit.Coverage{}, unit("a", 0o666), cronLine(4, "@daily", "three"), cronLine(9, "@hourly", "four"))
	w.wantChanged()
	again := w.now.Add(-time.Minute).Unix()
	w.autostart(hostaudit.Coverage{}, unit("a", 0o666))
	if rows := w.changed(); len(rows) != 2 || rows[0].AfterAt != again {
		t.Errorf("rows = %+v", rows)
	}
	since, err := w.db.InventoryChanges().Since(t.Context(), w.host.ID)
	if err != nil || since["autostart"] != first {
		t.Errorf("since = %v, %v; want %d", since, err, first)
	}
}

func TestUnreadIsNotGone(t *testing.T) {
	w := newItemsWorld(t)
	a, b := unit("a", 0o644), cronLine(1, "@daily", "one")
	w.autostart(hostaudit.Coverage{}, a, b)
	unread := hostaudit.Coverage{Warnings: []hostaudit.Warning{{Path: "/etc/cron.d", Message: "m"}}}
	w.autostart(unread, a)
	w.wantChanged()
	// One that is new in a place that was not read may be older.
	two := cronLine(2, "@daily", "two")
	two.Path = "/etc/cron.d/two"
	w.autostart(hostaudit.Coverage{}, a, b, two)
	if c := w.wantChanged("added Cron job in /etc/cron.d/two [command enabled mode schedule]")[0]; c.AfterAt != 0 {
		t.Errorf("after = %d", c.AfterAt)
	}
	// A line that is not understood hides nothing else.
	w.autostart(hostaudit.Coverage{Warnings: []hostaudit.Warning{{Path: "/etc/cron.d/two", Line: 3, Message: "m"}}}, a, b)
	w.wantChanged("removed Cron job in /etc/cron.d/two [command enabled mode schedule]")
	var cut hostaudit.Coverage
	cut.Missing("the rest")
	w.autostart(cut)
	w.wantChanged()
	w.autostart(hostaudit.Coverage{})
	if rows := w.changed(); len(rows) != 2 {
		t.Errorf("%d rows", len(rows))
	}
}

func TestContainerChanges(t *testing.T) {
	w := newItemsWorld(t)
	docker := []containers.Runtime{{Runtime: "docker", Status: containers.StatusOK}}
	web := func(image string) *storage.Container {
		return &storage.Container{
			Runtime: "docker", ID: fmt.Sprint(w.now.Unix()), Name: "web", Image: image, State: "running", Command: "nginx",
			ContainerDetails: storage.ContainerDetails{Started: w.now.String(), Mounts: []storage.ContainerMount{
				{Kind: "volume", Source: "/v/" + fmt.Sprint(w.now.Unix()), Destination: "/data"}, {Kind: "bind", Source: "/srv", Destination: "/srv", Writable: true},
			}},
		}
	}
	w.containers(docker, web("nginx:1"))
	w.containers(docker, web("nginx:1")) // made again
	w.wantChanged()
	w.containers([]containers.Runtime{{Runtime: "docker", Status: containers.StatusStopped}})
	w.wantChanged()
	open := web("nginx:2")
	open.Privileged = true
	w.containers(docker, open)
	w.wantChanged("changed Container web (docker) [image privileges]")
	w.containers(docker)
	w.wantChanged("removed Container web (docker) [command image mounts privileges]")
}

func TestSSHChanges(t *testing.T) {
	w := newItemsWorld(t)
	command := "backup --token=hunter2"
	key := func(options ...storage.SSHKeyOption) *storage.SSHKey {
		return &storage.SSHKey{Kind: storage.SSHKeyAuthorized, User: "ada", Path: "/home/ada/.ssh/authorized_keys", Fingerprint: "SHA256:abcdefghijklmnopqrstuvwxyz", Options: options}
	}
	settings := func(root string) sshaudit.Audit {
		return sshaudit.Audit{RulesVersion: 1, Config: sshaudit.Config{Settings: []sshaudit.Setting{
			{Keyword: "permitrootlogin", Value: root, File: "/etc/ssh/sshd_config"},
			{Keyword: "permitrootlogin", Value: "later", Shadowed: true},
			{Keyword: "acceptenv", Value: "A"}, {Keyword: "acceptenv", Value: "B"},
			{Keyword: "forcecommand", Value: command, Match: []string{"User", "git"}},
		}}}
	}
	w.ssh(settings("no"))
	w.ssh(settings("no"), key())
	w.wantChanged("added SSH key SHA256:abcdefghijkl for ada [fingerprint]")
	w.ssh(settings("yes"), key(storage.SSHKeyOption{Name: "command", Value: &command}))
	rows := w.wantChanged("changed SSH key SHA256:abcdefghijkl for ada [options]", "changed sshd setting permitrootlogin [value]")
	for _, c := range rows {
		if d := c.Details[0]; d.Private != (c.Item == "key") {
			t.Errorf("%s: private = %v", c.Title, d.Private)
		}
	}
	changed := settings("yes")
	changed.Config.Settings[4].Value = "other"
	w.ssh(changed)
	if c := w.wantChanged("removed SSH key SHA256:abcdefghijkl for ada [fingerprint options]", "changed sshd setting forcecommand for User git [value]")[1]; !c.Details[0].Private {
		t.Errorf("row = %+v", c)
	}
	unread := changed
	unread.Config = sshaudit.Config{Warnings: []sshaudit.Warning{{Code: "unreadable", Message: "m"}}}
	w.ssh(unread)
	w.wantChanged()
}

func TestManyChanges(t *testing.T) {
	w := newItemsWorld(t)
	w.autostart(hostaudit.Coverage{}, unit("a", 0o644))
	entries := []*storage.AutostartEntry{}
	for i := range 500 {
		entries = append(entries, unit(fmt.Sprintf("u%03d", i), 0o644))
	}
	entries[499].Flags = []storage.AutostartFlag{{Severity: storage.SeverityCritical}}
	w.autostart(hostaudit.Coverage{}, entries...)
	f := storage.InventoryChangeFilter{ProjectID: w.host.ProjectID, Changes: []string{storage.ChangeMany}}
	rows, _, err := w.db.InventoryChanges().List(t.Context(), f)
	if err != nil || len(rows) != 1 || rows[0].Title != "301 more changes, not listed" {
		t.Fatalf("%v, %v", rows, err)
	}
	// The worst are listed.
	f.Changes, f.Severities = nil, []string{storage.SeverityCritical}
	if rows, _, err := w.db.InventoryChanges().List(t.Context(), f); err != nil || len(rows) != 1 || rows[0].Place != "/etc/systemd/system/u499" {
		t.Errorf("%v, %v", rows, err)
	}
}

// Another key or an unreadable baseline starts again instead of calling
// everything new, and a long text is in the baseline as a digest that needs
// the server's key.
func TestItemKey(t *testing.T) {
	w := newItemsWorld(t)
	long := cronLine(1, "@daily", strings.Repeat("x", 2000)+"end")
	w.autostart(hostaudit.Coverage{}, long)
	src := storage.AlertSource{HostID: w.host.ID, Source: storage.InventoryKindAutostart, EvaluatedRev: 1}
	state, err := w.db.Alerts().ItemsState(t.Context(), src)
	w.must(err)
	if text := long.Commands[0].Command; strings.Contains(string(state), "end") || !strings.Contains(string(state), w.e.ItemKey.Digest(text)) ||
		w.e.ItemKey.Digest(text) == changes.Key("another").Digest(text) {
		t.Errorf("state = %s", state)
	}
	w.e.ItemKey = changes.Key("another")
	w.autostart(hostaudit.Coverage{}, unit("a", 0o644))
	w.wantChanged()
	w.autostart(hostaudit.Coverage{}, unit("b", 0o644))
	if rows := w.changed(); len(rows) != 2 {
		t.Errorf("%d rows", len(rows))
	}
	if _, err := w.db.ExecContext(t.Context(), `UPDATE alert_sources SET items = 'broken', items_encoding = ''`); err != nil {
		t.Fatal(err)
	}
	w.autostart(hostaudit.Coverage{}, unit("c", 0o644))
	w.wantChanged()
	w.autostart(hostaudit.Coverage{}, unit("d", 0o644))
	if rows := w.changed(); len(rows) != 2 {
		t.Errorf("after a damaged baseline: %d rows", len(rows))
	}
	// Without a key nothing is recorded, and alerts go on.
	w.e.ItemKey = nil
	w.autostart(hostaudit.Coverage{})
	w.wantChanged()
}
