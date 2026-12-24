package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// behind says that the link of host goes through another one, or directly.
func (w *world) behind(host, next *storage.Host) {
	w.Helper()
	id := ""
	if next != nil {
		id = next.AgentID
	}
	w.must(w.db.Relay().SetReported(w.Context(), host.AgentID, storage.RelayReport{Next: id}, w.now))
}

func newRelayWorld(t *testing.T, hosts int) *world {
	w := newWorld(t, hosts)
	for _, h := range w.fleet.Hosts[0] {
		if h.AgentID == "" {
			h.AgentID = "agent-" + h.ID
			_, err := w.db.ExecContext(t.Context(), `UPDATE hosts SET agent_id = ? WHERE id = ?`, h.AgentID, h.ID)
			w.must(err)
		}
		w.seen(h, w.now)
	}
	return w
}

// A host that takes others with it is one alert, with their number.
func TestHostOffline_WithThoseBehind(t *testing.T) {
	w := newRelayWorld(t, 5)
	h := w.fleet.Hosts[0]
	w.enable(storage.AlertHostOffline, true)
	w.behind(h[0], nil)
	w.behind(h[1], h[0])
	w.behind(h[2], h[1]) // two hosts away
	w.behind(h[3], h[0])
	w.seen(h[3], w.now.Add(10*time.Minute)) // it lived on for a while
	w.timer(20 * time.Minute)
	got := map[string]string{}
	for _, a := range w.alerts() {
		got[a.HostID] = a.Detail
	}
	if len(got) != 2 || !strings.Contains(got[h[0].ID], "offline too: 2.") || got[h[4].ID] == "" {
		t.Fatalf("20 min: %v", got)
	}
	w.timer(10 * time.Minute)
	if n := len(w.alerts()); n != 3 {
		t.Fatalf("%d alerts, the host that went later has none", n)
	}
	// The first one is back and those behind it are not: now it is about them.
	w.seen(h[0], w.now.Add(time.Minute))
	w.timer(time.Minute)
	w.timer(time.Second)
	if open := w.alerts(storage.AlertOpen); len(open) != 3 {
		t.Fatalf("after it came back: %d open", len(open))
	}
}

// Hosts that name each other, or one that the rule leaves out, hide nobody.
func TestHostOffline_NobodyIsHidden(t *testing.T) {
	w := newRelayWorld(t, 4)
	h := w.fleet.Hosts[0]
	w.enable(storage.AlertHostOffline, true)
	_, err := w.db.ExecContext(t.Context(), `UPDATE alert_rules SET scope = ?`, `{"not_tag":"alerts=off"}`)
	w.must(err)
	w.must(w.db.HostAnnotations().SetTag(t.Context(), h[2].ID, h[2].ProjectID, "alerts", "off", "u-scale", 1))
	w.behind(h[0], h[1])
	w.behind(h[1], h[0])
	w.behind(h[3], h[2])
	w.timer(20 * time.Minute)
	if got := w.alerts(); len(got) != 3 {
		t.Fatalf("%d alerts, want those of 0, 1 and 3", len(got))
	}
}

func TestHostIndirect(t *testing.T) {
	w := newRelayWorld(t, 3)
	h := w.fleet.Hosts[0]
	if rules, err := w.db.Alerts().EnabledRules(context.Background()); err != nil {
		t.Fatal(err)
	} else {
		for _, r := range rules {
			if r.Kind == storage.AlertHostIndirect {
				t.Fatal("it is on by default")
			}
		}
	}
	w.enable(storage.AlertHostIndirect, true)
	all := func(d time.Duration) {
		for _, h := range h {
			w.seen(h, w.now.Add(d))
		}
		w.timer(d)
	}
	w.behind(h[0], nil)
	w.behind(h[1], h[0])
	all(5 * time.Minute)
	w.want(w.titles())
	w.behind(h[1], h[0]) // a new link by the same way
	all(6 * time.Minute)
	a := w.alerts()
	if len(a) != 1 || a[0].HostID != h[1].ID || !strings.Contains(a[0].Detail, h[0].Hostname) {
		t.Fatalf("alerts %+v", a)
	}
	w.behind(h[1], nil)
	all(time.Minute)
	if a := w.alerts(storage.AlertResolved); len(a) != 1 || a[0].ResolvedReason != "The host reaches the server directly again." {
		t.Fatalf("direct again: %+v", a)
	}
}
