package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Channels hear once who works on an alert, and that nobody does any more; not
// what was undone before the message, nor that somebody took over.
func TestChannelHearsWhoHasIt(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)
	for _, name := range []string{"lina", "wang@example.com"} {
		_, err := r.db.ExecContext(t.Context(), `INSERT INTO users (id, username, password_hash, role, created_at) VALUES (?, ?, 'x', 'viewer', ?)`, name, name, r.now)
		r.must(err)
	}
	kinds := []string{storage.AlertFindingNew}
	take := func(user string, over bool, want int) {
		t.Helper()
		if n, _, err := r.db.Alerts().Take(t.Context(), storage.AllHosts(), r.host.ProjectID, kinds, []string{r.alerts()[0].ID}, user, over, r.now); err != nil || n != want {
			t.Fatalf("%s took %d, %v; want %d", user, n, err, want)
		}
	}
	release := func(user string, want int) {
		t.Helper()
		if n, err := r.db.Alerts().Release(t.Context(), storage.AllHosts(), r.host.ProjectID, kinds, []string{r.alerts()[0].ID}, user, r.now); err != nil || n != want {
			t.Fatalf("%s gave back %d, %v; want %d", user, n, err, want)
		}
	}
	// told is what a message says of its one alert: the event and who has it.
	want := func(d time.Duration, told string) {
		t.Helper()
		var out []string
		for _, m := range r.sent(d) {
			for _, a := range m.body.Alerts {
				out = append(out, strings.TrimSuffix(a.Event+" "+a.TakenBy, " "))
			}
		}
		if got := strings.Join(out, ", "); got != told {
			t.Fatalf("after %s: %q, want %q", d, got, told)
		}
	}

	// Before the alert itself was sent, its line has the name.
	r.raise(rule, "a")
	take("lina", false, 1)
	want(time.Second, "opened lina")
	want(time.Hour, "")
	release("lina", 1)
	want(time.Second, "released")

	take("lina", false, 1)
	want(29*time.Second, "")
	release("lina", 1) // before anybody heard of it
	want(time.Hour, "")

	take("lina", false, 1)
	want(30*time.Second, "taken lina")
	take("wang@example.com", false, 0)
	release("wang@example.com", 0)
	take("wang@example.com", true, 1)
	want(time.Hour, "")
	release("wang@example.com", 1)
	take("lina", false, 1) // before anybody heard that it was free
	want(time.Hour, "")
	take("wang@example.com", true, 1)
	release("wang@example.com", 1)
	want(time.Second, "released")

	// Without a name that may be an address.
	take("wang@example.com", false, 1)
	want(time.Minute, "taken")

	// It ends and comes back within the cooldown: the same person has it.
	r.resolve(rule, "a")
	want(10*time.Minute, "resolved")
	r.raise(rule, "a")
	want(time.Minute, "opened")
	if a := r.alerts()[0]; a.TakenBy != "wang@example.com" {
		t.Fatalf("came back: %+v", a)
	}

	// It was acknowledged and gets worse: nobody has it.
	r.ack(r.alerts())
	r.must(r.db.Alerts().Apply(t.Context(), storage.AlertChanges{Raise: []storage.AlertRaise{{
		Rule: rule, HostID: r.host.ID, Subject: "a", Severity: "critical", Title: "Worse",
	}}}, r.now))
	if a := r.alerts()[0]; a.State != storage.AlertOpen || a.TakenBy != "" || a.TakenAt != 0 {
		t.Fatalf("got worse: %+v", a)
	}
}

// News that a receiver did not take is not tried again after the opposite.
func TestLateNewsOfHolder(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)
	r.raise(rule, "a")
	r.sent(time.Second)
	ids, kinds := []string{r.alerts()[0].ID}, []string{storage.AlertFindingNew}
	_, _, err := r.db.Alerts().Take(t.Context(), storage.AllHosts(), r.host.ProjectID, kinds, ids, "u-scale", false, r.now)
	r.must(err)
	r.status = 500
	if got := r.sent(time.Minute); events(got) != "taken" {
		t.Fatalf("sent %q", events(got))
	}
	_, err = r.db.Alerts().Release(t.Context(), storage.AllHosts(), r.host.ProjectID, kinds, ids, "u-scale", r.now)
	r.must(err)
	r.status = 200
	if got := events(append(r.sent(time.Hour), r.sent(time.Hour)...)); got != "released" {
		t.Fatalf("sent %q after the outage, want only that nobody has it", got)
	}
}
