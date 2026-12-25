package alerts

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// lose has host i seen last at the i-th time from now, and the others all
// along, for d, with the rounds of a server. It returns what was told, and when.
func (r *receiver) lose(ids []string, last []time.Duration, d time.Duration) []string {
	r.Helper()
	var out []string
	start := r.now
	for t := time.Duration(0); t <= d; t += sendInterval {
		r.now = start.Add(t)
		for i, id := range ids {
			if i >= len(last) || t <= last[i] {
				r.contact(id)
			}
		}
		if t%pollInterval == 0 {
			r.must(r.e.Hosts(r.Context()))
		}
		if t%timerInterval == 0 {
			r.must(r.e.Timer(r.Context()))
		}
		for _, m := range r.sent(0) {
			out = append(out, fmt.Sprintf("%s: %d offline, %d online, %d alerts", t, m.body.HostsOffline, m.body.HostsOnline, m.body.Opened))
		}
	}
	return out
}

func (r *receiver) wantLost(got []string, want ...string) {
	r.Helper()
	if !slices.Equal(got, want) {
		r.Fatalf("told %q, want %q", got, want)
	}
}

// evenly are n times, one every step.
func evenly(n int, step time.Duration) []time.Duration {
	out := make([]time.Duration, n)
	for i := range out {
		out[i] = time.Duration(i) * step
	}
	return out
}

// The server notices the hosts of a site one after the other.
func TestSiteOffline(t *testing.T) {
	r, _, ids := hostWorld(t, 70)
	r.wantLost(r.lose(ids, evenly(68, time.Second), 10*time.Minute), "2m10s: 68 offline, 0 online, 0 alerts")
}

func TestOneHostOfflineIsToldAtOnce(t *testing.T) {
	r, _, ids := hostWorld(t, 3)
	r.wantLost(r.lose(ids, evenly(1, 0), 5*time.Minute), "1m10s: 1 offline, 0 online, 0 alerts")
}

// Hosts that go one by one for a long time are not waited for.
func TestHostsThatKeepGoing(t *testing.T) {
	r, _, ids := hostWorld(t, 30)
	r.wantLost(r.lose(ids, evenly(30, 10*time.Second), 10*time.Minute),
		"2m40s: 10 offline, 0 online, 0 alerts", "4m20s: 10 offline, 0 online, 0 alerts", "6m0s: 10 offline, 0 online, 0 alerts")
}

// What is held back is only news about hosts that are gone, and another
// project has nothing to do with it.
func TestHeldBackAlone(t *testing.T) {
	r, ch, ids := hostWorld(t, 3)
	rule := r.rule(storage.AlertFindingNew)
	r.exec(`INSERT INTO alert_rule_channels (rule_id, channel_id) VALUES (?, ?)`, rule.ID, ch.ID)
	r.wantLost(r.lose(ids, []time.Duration{0, 25 * time.Second}, 70*time.Second))
	r.raise(rule, "a")
	got := r.sent(0)
	r.wantTold("an alert meanwhile", got, "alerts: 0 online, 0 offline")
}

func TestOfflineByRule(t *testing.T) {
	for name, c := range map[string]struct {
		hosts int
		last  []time.Duration
		want  string
	}{
		"a site": {70, evenly(68, time.Second), "17m0s: 0 offline, 0 online, 68 alerts"},
		"alone":  {3, evenly(1, 0), "16m0s: 0 offline, 0 online, 1 alerts"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReceiver(newWorld(t, c.hosts))
			var ids []string
			for _, h := range r.fleet.Hosts[0] {
				ids = append(ids, h.ID)
			}
			r.contact(ids...)
			r.enable(storage.AlertHostOffline, true)
			r.ch(ChannelJSON, "", r.rule(storage.AlertHostOffline))
			r.wantLost(r.lose(ids, c.last, 25*time.Minute), c.want)
		})
	}
}
