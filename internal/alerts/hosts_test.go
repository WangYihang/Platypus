package alerts

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// contact has hosts be in contact at the world's time.
func (w *world) contact(ids ...string) {
	w.Helper()
	for _, id := range ids {
		_, err := w.db.ExecContext(w.Context(), `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, w.now, id)
		w.must(err)
	}
}

// hostWorld is a receiver whose hosts are all online and known to be, and
// a channel that wants to know about them.
func hostWorld(t *testing.T, n int) (*receiver, *storage.AlertChannel, []string) {
	r := newReceiver(newWorld(t, n))
	var ids []string
	for _, h := range r.fleet.Hosts[0] {
		ids = append(ids, h.ID)
	}
	r.contact(ids...)
	r.must(r.e.Hosts(t.Context()))
	ch := r.ch(ChannelJSON, "")
	ch.HostEvents = true
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, nil, "u-scale", r.now, nil))
	return r, ch, ids
}

// after lets d pass with the hosts in contact, then notes and sends.
func (r *receiver) after(d time.Duration, online ...string) []request {
	r.Helper()
	r.now = r.now.Add(d)
	r.contact(online...)
	r.must(r.e.Hosts(r.Context()))
	return r.sent(0)
}

// told is what the messages said about hosts.
func told(got []request) string {
	var out []string
	for _, m := range got {
		s := fmt.Sprintf("%s: %d online, %d offline", m.body.Event, m.body.HostsOnline, m.body.HostsOffline)
		if len(m.body.Hosts) > 0 {
			s += ", first " + m.body.Hosts[0].Event
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func (r *receiver) wantTold(what string, got []request, want string) {
	r.Helper()
	if s := told(got); s != want {
		r.Fatalf("%s: told %q, want %q", what, s, want)
	}
}

func TestHostEvents(t *testing.T) {
	r, ch, ids := hostWorld(t, 3)
	r.wantTold("a channel that was just added", r.after(0, ids...), "")
	got := r.after(2*time.Minute, ids[0])
	r.wantTold("two hosts are gone", got, "hosts: 0 online, 2 offline, first offline")
	h := got[0].body.Hosts[0]
	if h.Name == "" || !h.Since.Equal(r.now.Add(-2*time.Minute)) || h.ChangedAt != nil || !strings.HasSuffix(h.URL, "/hosts/"+h.ID) ||
		!strings.HasSuffix(got[0].body.URL, "/hosts") || got[0].body.Text != "2 hosts went offline in "+got[0].body.Project.Name {
		t.Fatalf("message %s", got[0].raw)
	}
	r.wantTold("nothing new", r.after(time.Minute, ids[0]), "")

	// Hosts and alerts join one message.
	rule := r.rule(storage.AlertFindingNew)
	r.exec(`INSERT INTO alert_rule_channels (rule_id, channel_id) VALUES (?, ?)`, rule.ID, ch.ID)
	r.raise(rule, "a")
	got = r.after(time.Minute, ids...)
	r.wantTold("back, with an alert", got, "alerts: 2 online, 0 offline, first online")
	if b := got[0].body; b.Total != 1 || b.Opened != 1 || b.Text != "1 new alert, 2 hosts came online in "+b.Project.Name {
		t.Fatalf("message %s", got[0].raw)
	}

	// An archived host is nobody's concern, nor is it when it returns to
	// the list without contact.
	r.exec(`UPDATE hosts SET archived_at = ? WHERE id = ?`, r.now, ids[2])
	r.wantTold("archived", r.after(5*time.Minute, ids[:2]...), "")
	r.exec(`UPDATE hosts SET archived_at = NULL WHERE id = ?`, ids[2])
	r.wantTold("unarchived", r.after(time.Minute, ids[:2]...), "")

	// A channel that does not want to know any more, also not of what waits.
	r.now = r.now.Add(2 * time.Minute)
	r.must(r.e.Hosts(t.Context()))
	ch.HostEvents = false
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, nil, "u-scale", r.now, nil))
	r.wantTold("switched off", r.sent(time.Hour), "")
}

func (w *world) exec(q string, args ...any) {
	w.Helper()
	_, err := w.db.ExecContext(w.Context(), q, args...)
	w.must(err)
}

// A server that restarts finds every host without contact until its agent
// has reconnected.
func TestHostEventsAfterRestart(t *testing.T) {
	r, _, ids := hostWorld(t, 4)
	r.after(2*time.Minute, ids[:3]...) // ids[3] is told offline
	r.now = r.now.Add(time.Hour)       // the server is down

	r.e = r.engine()
	r.e.offlineFrom = r.now.Add(settle)
	r.wantTold("at the start", r.after(0), "")
	r.wantTold("two are back", r.after(time.Minute, ids[:2]...), "")
	r.wantTold("one came back that was told offline", r.after(time.Minute, ids[0], ids[1], ids[3]), "hosts: 1 online, 0 offline, first online")
	got := r.after(settle, ids[0], ids[1], ids[3])
	r.wantTold("one did not come back", got, "hosts: 0 online, 1 offline, first offline")
	if got[0].body.Hosts[0].ID != ids[2] {
		t.Fatalf("message %s", got[0].raw)
	}

	// Another leader on the same database repeats nothing.
	r.must(r.engine().Hosts(t.Context()))
	r.wantTold("a second leader", r.sent(time.Hour), "")
}

// Two servers that find the same changes write them once.
func TestHostEventsTwoLeaders(t *testing.T) {
	r, _, _ := hostWorld(t, 2)
	r.now = r.now.Add(2 * time.Minute)
	changes, err := r.db.Alerts().HostChanges(t.Context(), r.now.Add(-onlineWindow), "", batch)
	r.must(err)
	if len(changes) != 2 {
		t.Fatalf("%d changes, want 2", len(changes))
	}
	r.must(r.db.Alerts().NoteHostChanges(t.Context(), changes, r.now))
	r.wantTold("the first", r.sent(0), "hosts: 0 online, 2 offline, first offline")
	r.must(r.db.Alerts().NoteHostChanges(t.Context(), changes, r.now))
	r.wantTold("the second", r.sent(time.Hour), "")
}

func TestHostEventsOfFlappingHost(t *testing.T) {
	r, _, ids := hostWorld(t, 1)
	r.wantTold("gone", r.after(2*time.Minute), "hosts: 0 online, 1 offline, first offline")
	// Within the spacing: one message, with the last state.
	r.wantTold("back too soon to tell", r.after(5*time.Second, ids...), "")
	r.now = r.now.Add(10 * time.Second)
	r.exec(`UPDATE hosts SET last_seen_at = ?`, r.now.Add(-2*time.Minute))
	r.must(r.e.Hosts(t.Context()))
	r.wantTold("and gone again", r.sent(15*time.Second), "hosts: 0 online, 1 offline, first offline")

	// It goes on for an hour, 75 seconds each way.
	messages := 0
	for i := range 48 {
		if i%2 == 0 {
			messages += len(r.after(75*time.Second, ids...))
		} else {
			messages += len(r.after(75 * time.Second))
		}
	}
	if messages < 4 || messages > 12 {
		t.Fatalf("%d messages about one host in an hour", messages)
	}
	// Once it is quiet, the channel knows the state.
	if got := r.after(30*time.Second, ids...); len(got) == 0 {
		got = r.after(11*time.Minute, ids...)
		r.wantTold("in the end", got, "hosts: 1 online, 0 offline, first online")
	}
}

func TestHostEventsLate(t *testing.T) {
	r, ch, ids := hostWorld(t, 1)
	r.status = http.StatusServiceUnavailable
	r.after(2 * time.Minute) // does not arrive
	r.status = http.StatusOK
	// The news goes first; the old message says how it is now.
	r.wantTold("back", r.after(time.Minute, ids...), "hosts: 1 online, 0 offline, first online")
	got := r.sent(time.Minute)
	r.wantTold("the old one", got, "hosts: 0 online, 1 offline, first offline")
	if got[0].body.Hosts[0].ChangedAt == nil {
		t.Fatalf("does not say that it is over: %s", got[0].raw)
	}
	line := (message{clock: message{}.newClock()}).hostLine(storage.NoticedHost{Name: "web", At: 0, ChangedAt: 60_000})
	if line != "[offline] web: last seen Jan 1, 1970, 00:00 (UTC). It is online since Jan 1, 1970, 00:01." {
		t.Fatalf("line %q", line)
	}

	page, next, err := r.db.Alerts().ChannelDeliveries(t.Context(), ch.ID, storage.PageOpts{Limit: 1})
	r.must(err)
	if len(page) != 1 || next == "" || page[0].Hosts != (storage.HostCounts{Online: 1}) || page[0].State != storage.DeliverySent {
		t.Fatalf("first page %+v, next %q", page, next)
	}
	page, next, err = r.db.Alerts().ChannelDeliveries(t.Context(), ch.ID, storage.PageOpts{Limit: 1, Cursor: next})
	r.must(err)
	if len(page) != 1 || next != "" || page[0].Hosts != (storage.HostCounts{Offline: 1}) || page[0].Attempts != 2 {
		t.Fatalf("second page %+v, next %q", page, next)
	}

	// The history outlives the host, and goes with the retention of alerts.
	r.exec(`DELETE FROM hosts WHERE id = ?`, ids[0])
	n, err := r.db.Alerts().DeleteDeliveriesOlderThan(t.Context(), r.now.Add(time.Hour))
	r.must(err)
	if n != 2 {
		t.Fatalf("%d messages deleted, want 2", n)
	}
}

// While the server cannot write, last_seen_at grows old though the agents are
// connected. Right after that no host counts as gone, neither for the messages
// nor for the alerts.
func TestNoHostGoneByFailedWrites(t *testing.T) {
	r, _, ids := hostWorld(t, 2)
	r.rule(storage.AlertHostOffline)
	allow := storagetest.BlockWrites(t, r.db)
	if err := r.db.Heartbeat(r.fleet.Hosts[0][0].AgentID).Beat(t.Context(), r.now, nil); err == nil {
		t.Fatal("the heartbeat was written")
	}
	allow()
	r.wantTold("one was heard again, the other not yet", r.after(time.Hour, ids[0]), "")
	r.must(r.e.Timer(t.Context()))
	var n int
	r.must(r.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM alerts`).Scan(&n))
	if n != 0 {
		t.Errorf("%d alerts", n)
	}
}
