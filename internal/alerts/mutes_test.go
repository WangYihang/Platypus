package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// mute stores a mute of the receiver's project from now on for d.
func (r *receiver) mute(d time.Duration, m storage.AlertMute) string {
	r.Helper()
	m.ProjectID, m.CreatedBy = r.host.ProjectID, "u-scale"
	m.StartsAt = max(m.StartsAt, r.now.UnixMilli())
	m.EndsAt = m.StartsAt + d.Milliseconds()
	r.must(r.db.Alerts().CreateMute(r.Context(), &m, 100, r.now))
	return m.ID
}

func (r *receiver) wantEvents(what string, got []request, want string) {
	r.Helper()
	var out []string
	for _, m := range got {
		for _, a := range m.body.Alerts {
			out = append(out, a.Event+" "+strings.TrimPrefix(a.Title, "Title of "))
		}
	}
	if s := strings.Join(out, ", "); s != want {
		r.Fatalf("%s: got %q, want %q", what, s, want)
	}
}

// What a mute held back is told at its end, unless it is over by then. The
// alerts themselves are there at once.
func TestMuteHoldsMessages(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)
	r.raise(rule, "before")
	r.wantEvents("before the mute", r.sent(0), "opened before")

	r.mute(2*time.Hour, storage.AlertMute{HostID: r.host.ID})
	r.now = r.now.Add(time.Minute)
	r.raise(rule, "over", "seen", "open")
	if n := len(r.alerts(storage.AlertOpen)); n != 4 {
		t.Fatalf("%d open alerts, want all 4", n)
	}
	r.resolve(rule, "over")
	r.resolve(rule, "before")
	for _, a := range r.alerts(storage.AlertOpen) {
		if a.Title == "Title of seen" {
			r.ack([]*storage.Alert{a})
		}
	}
	r.wantEvents("in the mute", r.sent(time.Hour), "")
	r.wantEvents("at the end", r.sent(time.Hour), "opened open, resolved before")
	r.wantEvents("later", r.sent(time.Hour), "")
}

// A mute can be planned, moved and ended early, and the longest one counts.
func TestMuteTimes(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)
	planned := r.mute(time.Hour, storage.AlertMute{RuleID: rule.ID, StartsAt: r.now.Add(time.Hour).UnixMilli()})
	r.raise(rule, "a")
	r.wantEvents("before it begins", r.sent(time.Minute), "opened a")

	r.now = r.now.Add(time.Hour)
	r.raise(rule, "b")
	r.wantEvents("begun", r.sent(time.Minute), "")
	r.must(r.db.Alerts().MoveMuteEnd(t.Context(), planned, r.now.Add(5*time.Hour).UnixMilli(), r.now))
	r.wantEvents("moved", r.sent(2*time.Hour), "")
	r.mute(time.Hour, storage.AlertMute{})
	r.must(r.db.Alerts().EndMute(t.Context(), planned, "u-scale", r.now))
	r.wantEvents("another still runs", r.sent(time.Minute), "")
	r.wantEvents("all are over", r.sent(time.Hour), "opened b")
}

func TestMuteCovers(t *testing.T) {
	r := newReceiver(newWorld(t, 2))
	other := r.fleet.Hosts[0][1].ID
	finding, login := r.rule(storage.AlertFindingNew), r.rule(storage.AlertLoginAfterFailures)
	r.ch(ChannelJSON, "", finding, login)
	r.exec(`DELETE FROM host_tags`)
	r.exec(`INSERT INTO host_tags (host_id, project_id, key, value, created_by, created_at_unix) VALUES (?, ?, 'env', 'test', '', 0)`, r.host.ID, r.host.ProjectID)
	for _, c := range []struct {
		name  string
		mute  storage.AlertMute
		rule  *storage.AlertRule
		quiet bool
	}{
		{"all", storage.AlertMute{}, finding, true},
		{"the host", storage.AlertMute{HostID: r.host.ID}, finding, true},
		{"another host", storage.AlertMute{HostID: other}, finding, false},
		{"the key of a tag", storage.AlertMute{Tag: "env"}, finding, true},
		{"the tag", storage.AlertMute{Tag: "env=test"}, finding, true},
		{"another value", storage.AlertMute{Tag: "env=live"}, finding, false},
		{"the rule", storage.AlertMute{RuleID: finding.ID}, finding, true},
		{"another rule", storage.AlertMute{RuleID: login.ID}, finding, false},
		{"a login after failures", storage.AlertMute{HostID: r.host.ID}, login, false},
		{"a login, named", storage.AlertMute{RuleID: login.ID}, login, true},
	} {
		id := r.mute(time.Hour, c.mute)
		r.raise(c.rule, c.name)
		if quiet := len(r.sent(time.Minute)) == 0; quiet != c.quiet {
			t.Errorf("%s: quiet is %v", c.name, quiet)
		}
		until, err := r.db.Alerts().MutedUntil(t.Context(), []string{r.alerts()[0].ID}, r.now)
		r.must(err)
		if (len(until) > 0) != c.quiet {
			t.Errorf("%s: muted until %v", c.name, until)
		}
		r.must(r.db.Alerts().EndMute(t.Context(), id, "u-scale", r.now))
		r.sent(time.Minute)
	}
}

// An alert about no host is held back by its rule or the whole project only.
func TestMuteCoversNoHost(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)
	for _, c := range []struct {
		name  string
		mute  storage.AlertMute
		quiet bool
	}{
		{"a host", storage.AlertMute{HostID: r.host.ID}, false},
		{"a tag", storage.AlertMute{Tag: "env"}, false},
		{"the rule", storage.AlertMute{RuleID: rule.ID}, true},
		{"the project", storage.AlertMute{}, true},
	} {
		id := r.mute(time.Hour, c.mute)
		r.must(r.db.Alerts().Apply(t.Context(), storage.AlertChanges{Raise: []storage.AlertRaise{{Rule: rule, Subject: c.name, Severity: "high", Title: c.name}}}, r.now))
		if quiet := len(r.sent(time.Minute)) == 0; quiet != c.quiet {
			t.Errorf("%s: quiet is %v", c.name, quiet)
		}
		r.must(r.db.Alerts().EndMute(t.Context(), id, "u-scale", r.now))
		r.sent(time.Minute)
	}
}

// A host is told at the end only if its state is not the one told last.
func TestMuteHostEvents(t *testing.T) {
	r, _, ids := hostWorld(t, 2)
	r.mute(time.Hour, storage.AlertMute{})
	r.wantTold("both go", r.after(2*time.Minute), "")
	r.wantTold("one is back", r.after(10*time.Minute, ids[0]), "")
	r.wantTold("at the end", r.after(time.Hour, ids[0]), "hosts: 0 online, 1 offline, first offline")
	r.mute(time.Hour, storage.AlertMute{HostID: ids[1]})
	r.wantTold("it is back in a second mute", r.after(time.Minute, ids...), "")
	r.wantTold("which ends", r.after(time.Hour, ids...), "hosts: 1 online, 0 offline, first online")
}

// The running come first, then the planned, however late they end.
func TestMutesInOrder(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	repo := r.db.Alerts()
	r.mute(time.Hour, storage.AlertMute{Reason: "over"})
	r.now = r.now.Add(2 * time.Hour)
	r.mute(time.Hour, storage.AlertMute{Reason: "planned", StartsAt: r.now.Add(48 * time.Hour).UnixMilli()})
	r.mute(time.Hour, storage.AlertMute{Reason: "short"})
	r.mute(2*time.Hour, storage.AlertMute{Reason: "long"})
	var got []string
	f := storage.MuteFilter{ProjectID: r.host.ProjectID, Now: r.now, PageOpts: storage.PageOpts{Limit: 1}}
	for {
		page, next, err := repo.MutesPage(t.Context(), storage.AllHosts(), f)
		r.must(err)
		for _, m := range page {
			got = append(got, m.Reason)
		}
		if f.Cursor = next; next == "" {
			break
		}
	}
	if s := strings.Join(got, ", "); s != "long, short, planned, over" {
		t.Fatalf("order %s", s)
	}
}
