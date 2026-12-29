package alerts

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// tell has ch told of these events.
func (r *receiver) tell(ch *storage.AlertChannel, events ...string) {
	r.Helper()
	ch.Events = events
	r.must(r.db.Alerts().UpdateChannel(r.Context(), ch, nil, "u-scale", r.now, nil))
}

// did writes an activity row of the user, about the first host unless it
// names a target.
func (r *receiver) did(a storage.Activity, meta map[string]any) {
	r.Helper()
	raw, err := json.Marshal(meta)
	r.must(err)
	a.At, a.Category, a.Meta = r.now, storage.CategoryAgent, string(raw)
	a.ActorType, a.ActorUser = cmp.Or(a.ActorType, storage.ActorTypeUser), "u-scale"
	a.ActorIP, a.TargetID = "203.0.113.9", cmp.Or(a.TargetID, r.host.AgentID)
	if a.ProjectID == nil {
		a.ProjectID = &r.host.ProjectID
	}
	r.must(r.db.Activities().Record(r.Context(), &a))
}

func (r *receiver) count(q string) (n int) {
	r.Helper()
	r.must(r.db.QueryRowContext(r.Context(), q).Scan(&n))
	return n
}

func names(m request) string {
	var out []string
	for _, e := range m.body.Events {
		out = append(out, e.Event)
	}
	return strings.Join(out, " ")
}

func TestEventsOfTheActivityLog(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := r.ch(ChannelJSON, "")
	r.tell(ch, storage.ChannelEvents...)
	plugin := func(status, from string) map[string]any {
		return map[string]any{"plugin_id": "org.example.scan", "version": "1.2.0", "status": status, "from_version": from, "scope_digest": "SECRET"}
	}
	r.did(storage.Activity{Action: "shell.open"}, map[string]any{"shell": "SECRET"})
	r.did(storage.Activity{Action: "plugin.install"}, plugin("installed", ""))
	r.did(storage.Activity{Action: "plugin.install", ActorType: storage.ActorTypeAPIToken}, plugin("installed", "1.1.0"))
	r.did(storage.Activity{Action: "pat.issue", TargetID: "tok"}, map[string]any{"description": "SECRET"})
	r.did(storage.Activity{Action: "install.issue", TargetID: "dl"}, nil)
	r.did(storage.Activity{Action: "bulk_task.end", TargetID: "task", Outcome: storage.OutcomeError}, map[string]any{"kind": "exec", "agents": 3, "failed": 2, "offline": 1})
	// None of these is an event.
	r.did(storage.Activity{Action: "shell.open", Outcome: storage.OutcomeDenied, Error: "SECRET"}, nil)
	r.did(storage.Activity{Action: "plugin.upgrade"}, plugin("failed", "1.1.0"))
	r.did(storage.Activity{Action: "plugin.list"}, nil)
	r.did(storage.Activity{Action: "pat.issue", TargetID: "own", ProjectID: new(string)}, nil)

	got := r.sent(0)
	if len(got) != 1 || got[0].body.Event != "events" || got[0].body.Version != 1 {
		t.Fatalf("messages %+v", got)
	}
	want := "terminal.opened plugin.installed plugin.upgraded enrollment_token.created enrollment_token.created bulk_task.ended"
	if names(got[0]) != want {
		t.Fatalf("events %s, want %s", names(got[0]), want)
	}
	for _, hidden := range []string{"SECRET", "203.0.113.9"} {
		if strings.Contains(string(got[0].raw), hidden) {
			t.Errorf("%s is in %s", hidden, got[0].raw)
		}
	}
	e := got[0].body.Events
	if e[0].Host == nil || e[0].Host.ID != r.host.ID || e[0].Actor.Type != "user" || e[0].Actor.ID != "u-scale" || !strings.HasSuffix(e[0].URL, "/hosts/"+r.host.ID) || !e[0].At.Equal(r.now) {
		t.Errorf("terminal %+v", e[0])
	}
	if p := e[2].Plugin; p == nil || *p != (storage.EventPlugin{ID: "org.example.scan", Version: "1.2.0", FromVersion: "1.1.0"}) || e[2].Actor.Type != "user" {
		t.Errorf("upgrade %+v", e[2])
	}
	if e[3].Token.Type != "enrollment_token" || e[4].Token.Type != "install_command" || e[4].Token.ID != "dl" {
		t.Errorf("tokens %+v, %+v", e[3].Token, e[4].Token)
	}
	if task := e[5].Task; task.Result != "failed" || task.Kind != "exec" || task.Hosts["failed"] != 2 || len(task.Hosts) != 2 || !strings.HasSuffix(e[5].URL, "/activity/tasks/task") {
		t.Errorf("task %+v", e[5])
	}
	for _, line := range []string{
		"1 terminal opened, 1 plugin installed, 1 plugin upgraded, 2 enrollment tokens created",
	} {
		if !strings.Contains(got[0].body.Text, line) {
			t.Errorf("no %q in %s", line, got[0].body.Text)
		}
	}
	if got := r.sent(time.Hour); len(got) != 0 {
		t.Fatalf("told twice: %+v", got)
	}
}

func TestTaskResults(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.tell(r.ch(ChannelJSON, ""), storage.EventBulkTaskEnded)
	for _, c := range []struct {
		want  string
		hosts map[string]any
	}{
		{"succeeded", map[string]any{"succeeded": 2}},
		{"partial", map[string]any{"succeeded": 2, "unknown": 1}},
		{"failed", map[string]any{"offline": 1}},
		{"cancelled", map[string]any{"succeeded": 2, "cancelled": 1}},
	} {
		r.did(storage.Activity{Action: "bulk_task.end", TargetID: "task"}, c.hosts)
		got := r.sent(time.Minute)
		if len(got) != 1 || got[0].body.Events[0].Task.Result != c.want {
			t.Errorf("%v: %+v, want %s", c.hosts, got, c.want)
		}
	}
}

// A name that may be an e-mail address stays inside.
func TestEventActorWithoutAddress(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.tell(r.ch(ChannelJSON, ""), storage.EventTerminalOpened)
	r.exec(`UPDATE users SET username = 'someone@example.com' WHERE id = 'u-scale'`)
	r.did(storage.Activity{Action: "shell.open"}, nil)
	got := r.sent(0)
	if len(got) != 1 || strings.Contains(string(got[0].raw), "example.com") || got[0].body.Events[0].Actor.ID != "u-scale" {
		t.Fatalf("told %s", got[0].raw)
	}
}

// 120 at once: none is left out, and one that is sent again keeps its id.
func TestEventBurst(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.tell(r.ch(ChannelJSON, ""), storage.EventTerminalOpened)
	for range 120 {
		r.did(storage.Activity{Action: "shell.open"}, nil)
	}
	r.status = 503
	first := r.sent(0)
	r.status = 200
	seen, sizes := map[string]int{}, []int{}
	for range 5 {
		for _, m := range r.sent(time.Minute) {
			sizes = append(sizes, len(m.body.Events))
			for _, e := range m.body.Events {
				seen[e.ID]++
			}
		}
	}
	slices.Sort(sizes)
	if fmt.Sprint(sizes) != "[20 50 50]" || len(seen) != 120 {
		t.Fatalf("messages of %v, %d events", sizes, len(seen))
	}
	for _, e := range first[0].body.Events {
		if seen[e.ID] != 1 {
			t.Fatalf("%s of the first attempt came %d times after it", e.ID, seen[e.ID])
		}
	}
}

func TestEventsOfHosts(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.tell(r.ch(ChannelJSON, ""), storage.EventHostPending, storage.EventHostApproved)
	enroll := func(agent string, approval storage.HostApprovalStatus) *storage.Host {
		t.Helper()
		h, err := r.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
			ProjectID: r.host.ProjectID, MachineID: "m-" + agent, Fingerprint: "f-" + agent, Hostname: "new-" + agent, AgentID: agent, InitialApproval: approval, SeenAt: r.now,
		})
		r.must(err)
		return h
	}
	waits := enroll("a1", "")
	enroll("a1", "") // it connects again
	enroll("a2", storage.HostApprovalApproved)
	got := r.sent(0)
	if len(got) != 1 || len(got[0].body.Events) != 2 {
		t.Fatalf("enrolled: %+v", got)
	}
	for _, e := range got[0].body.Events {
		switch e.Event {
		case storage.EventHostPending:
			if e.Host.ID != waits.ID || e.Host.Name != "new-a1" || e.Actor.Type != "agent" {
				t.Errorf("waits %+v", e)
			}
		case storage.EventHostApproved:
			if !e.Automatic || e.Host.Name != "new-a2" || e.Actor.Type != "system" {
				t.Errorf("approved by its token %+v", e)
			}
		default:
			t.Errorf("told %+v", e)
		}
	}
	for range 2 { // the second changes nothing
		r.must(r.db.Hosts().Approve(t.Context(), waits.ID, "u-scale", "SECRET", r.now))
	}
	got = r.sent(time.Minute)
	if len(got) != 1 || names(got[0]) != storage.EventHostApproved || got[0].body.Events[0].Automatic || got[0].body.Events[0].Actor.ID != "u-scale" ||
		strings.Contains(string(got[0].raw), "SECRET") {
		t.Fatalf("approved: %+v", got)
	}
}

// Only the project's own channels that are on and chose the event hear of
// it, and turning it off gives up what waits.
func TestEventsForWhom(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := r.ch(ChannelJSON, "")
	r.did(storage.Activity{Action: "shell.open"}, nil) // before it was chosen
	r.tell(ch, storage.EventTerminalOpened)
	other := "p-other"
	r.exec(`INSERT INTO projects (id, slug, name, created_by, created_at) VALUES ('p-other', 'other', 'Other', 'u-scale', ?)`, r.now)
	r.did(storage.Activity{Action: "shell.open", ProjectID: &other}, nil)
	r.did(storage.Activity{Action: "pat.issue", TargetID: "tok"}, nil)
	if got := r.sent(0); len(got) != 0 {
		t.Fatalf("told %+v", got)
	}
	r.did(storage.Activity{Action: "shell.open"}, nil)
	r.tell(ch)
	if got := r.sent(time.Minute); len(got) != 0 {
		t.Fatalf("told what was given up: %+v", got)
	}
	r.tell(ch, storage.EventTerminalOpened)
	r.did(storage.Activity{Action: "shell.open"}, nil)
	ch.Enabled = false
	r.tell(ch, storage.EventTerminalOpened)
	r.did(storage.Activity{Action: "shell.open"}, nil)
	ch.Enabled = true
	r.tell(ch, storage.EventTerminalOpened)
	if got := r.sent(time.Minute); len(got) != 0 {
		t.Fatalf("told what happened while it was off: %+v", got)
	}
}

// The activity row must not be lost with its event.
func TestActivityWithoutEvent(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.tell(r.ch(ChannelJSON, ""), storage.EventTerminalOpened)
	r.exec(`ALTER TABLE event_notices RENAME TO event_notices_gone`)
	r.did(storage.Activity{Action: "shell.open"}, nil)
	if n := r.count(`SELECT COUNT(*) FROM activities WHERE action = 'shell.open'`); n != 1 {
		t.Fatalf("%d rows", n)
	}
	r.exec(`ALTER TABLE event_notices_gone RENAME TO event_notices`)
	r.did(storage.Activity{Action: "shell.open"}, nil)
	if n := r.count(`SELECT COUNT(*) FROM event_notices`); n != 1 {
		t.Fatalf("%d notices", n)
	}
}

// Every kind has room for the events, beside alerts and hosts.
func TestEventsInText(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.tell(r.ch(ChannelSlack, "", rule), storage.EventTerminalOpened)
	r.exec(`UPDATE hosts SET primary_alias = '<!channel>' WHERE id = ?`, r.host.ID)
	r.raise(rule, "one")
	r.did(storage.Activity{Action: "shell.open"}, nil)
	got := r.sent(0)
	if len(got) != 1 {
		t.Fatalf("messages %+v", got)
	}
	var body struct{ Text string }
	r.must(json.Unmarshal(got[0].raw, &body))
	if !strings.HasPrefix(body.Text, "1 new alert, 1 terminal opened in ") || !strings.Contains(body.Text, "[terminal opened] &lt;!channel&gt;, by ") || !strings.HasSuffix(body.Text, "/alerts/list") {
		t.Fatalf("text %s", body.Text)
	}
}

func TestInspectionEnded(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.tell(r.ch(ChannelJSON, ""), storage.EventInspectionEnded)
	repo := r.db.Inspections()
	i := &storage.Inspection{ProjectID: r.host.ProjectID, Name: "Baseline", Checks: []storage.InspectionCheck{{Check: "sudo"}, {Check: "disk"}}}
	r.must(repo.Create(r.Context(), i, 20, "u-scale", r.now))
	ends := func(by, problem, sudo string) []request {
		t.Helper()
		r.now = r.now.Add(time.Minute)
		run, err := repo.StartRun(r.Context(), i, by, r.now)
		r.must(err)
		r.must(repo.AddHosts(r.Context(), run.ID, []storage.InspectionHost{{
			HostID: r.host.ID, Hostname: "secret-host", Results: []storage.InspectionResult{{Check: "sudo", Result: sudo}},
		}}))
		r.must(repo.FinishRun(r.Context(), run, problem, r.now))
		// Another server that also came to the end tells nobody.
		r.must(repo.FinishRun(r.Context(), run, problem, r.now))
		return r.sent(0)
	}
	const passed, failed = storage.InspectionPassed, storage.InspectionFailed

	got := ends("", "", passed)
	if len(got) != 1 || len(got[0].body.Events) != 1 {
		t.Fatalf("first run: %+v", got)
	}
	e := got[0].body.Events[0]
	if e.Actor.Type != "system" || e.Inspection.ID != i.ID || e.Inspection.Result != "finished" || e.Inspection.Hosts != 1 || e.Inspection.HostsFailed != 0 ||
		!strings.HasSuffix(e.URL, "/security/inspections/runs/"+e.Inspection.RunID) {
		t.Errorf("first run: %+v %+v", e, e.Inspection)
	}
	got = ends("u-scale", "", failed)
	if len(got) != 1 || got[0].body.Events[0].Actor.ID != "u-scale" || got[0].body.Events[0].Inspection.NewlyFailed != 1 ||
		strings.Contains(string(got[0].raw), "secret-host") {
		t.Errorf("newly failed: %s", got[0].raw)
	}
	e = got[0].body.Events[0]
	want := "[inspection ended] Baseline: 1 of 1 hosts failed, 1 check newly failed, by scale, "
	if line := (message{clock: message{}.newClock()}).eventLine(storage.ChannelEvent{Event: e.Event, EventData: e.EventData}); !strings.HasPrefix(line, want) {
		t.Errorf("%s, want %s", line, want)
	}

	i.OnlyNewFailures = true
	r.must(repo.Update(r.Context(), i, "u-scale", r.now))
	for _, c := range []struct {
		name, problem, sudo string
		want                int
	}{
		{"still failing", "", failed, 0},
		{"fixed", "", passed, 0},
		{"failing again", "", failed, 1},
		{"given up", "SECRET", failed, 1},
	} {
		got := ends("", c.problem, c.sudo)
		if len(got) != c.want {
			t.Errorf("%s: %d messages, want %d", c.name, len(got), c.want)
		}
		if c.problem != "" && (got[0].body.Events[0].Inspection.Result != "failed" || strings.Contains(string(got[0].raw), "SECRET")) {
			t.Errorf("%s: %s", c.name, got[0].raw)
		}
	}
	// What a host or check that is new fails is news as well.
	r.exec(`DELETE FROM inspection_runs`)
	if got := ends("", "", failed); len(got) != 1 {
		t.Errorf("failed in the first run: %d messages", len(got))
	}
}
