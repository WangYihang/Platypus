package alerts

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// weekly turns the summary of ch on for a day of the week and returns the
// time until it is due.
func (r *receiver) weekly(ch *storage.AlertChannel) time.Duration {
	r.Helper()
	ch.Summary = storage.Schedule{Every: storage.EveryWeek, Weekday: "monday", At: "09:00", TimeZone: "Asia/Shanghai"}
	next, err := schedule.Next(ch.Summary, r.now)
	r.must(err)
	ch.SummaryNextAt = next.UnixMilli()
	r.must(r.db.Alerts().UpdateChannel(r.Context(), ch, nil, "u-scale", r.now, nil))
	return next.Sub(r.now)
}

// seen has the host report at now: how full a disk is, and its security
// updates, less than 0 when it does not know them.
func (r *receiver) seen(h *storage.Host, percent float64, updates int) {
	r.Helper()
	_, err := r.db.ExecContext(r.Context(), `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, r.now, h.ID)
	r.must(err)
	r.must(r.db.HostUsage().Insert(r.Context(), storage.UsageMinutes, []storage.UsageRow{
		{HostID: h.ID, HostUsage: storage.HostUsage{At: r.now, Disks: map[string]float64{"/": 40, "/var": percent}}}}))
	known := map[string]any{"security": "not_known"}
	if updates >= 0 {
		known = map[string]any{"security": "known", "security_total": updates}
	}
	r.must(r.db.HostAudits(storage.InventoryKindPackageAudit).Save(r.Context(),
		&storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: r.now.Unix(), UpdatedAtUnix: r.now.Unix(), Payload: []byte("{}")},
		[]*storage.AuditItem{{Type: "updates", Name: "apt", Item: map[string]any{"type": "updates", "updates": known}}}, nil))
}

func TestWeeklySummary(t *testing.T) {
	r := newReceiver(newWorld(t, 6))
	ch := r.ch(ChannelJSON, "")
	r.now = r.now.Add(r.weekly(ch) - time.Second)
	hosts := r.fleet.Hosts[0]
	r.seen(hosts[0], 91.7, 0)
	r.seen(hosts[1], 96, 3)
	r.seen(hosts[2], 89.9, 23)
	r.seen(hosts[3], 50, -1)
	r.seen(hosts[4], 50, 0)
	_, err := r.db.ExecContext(t.Context(), `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, r.now.Add(-25*time.Hour), hosts[5].ID)
	r.must(err)
	r.enable(storage.AlertUsageHigh, true)
	rule := r.rule(storage.AlertUsageHigh)
	raise := func(subject string, at time.Time) {
		r.must(r.db.Alerts().Apply(t.Context(), storage.AlertChanges{Raise: []storage.AlertRaise{
			{Rule: rule, HostID: hosts[1].ID, Hostname: "x", Subject: subject, Severity: "high", Title: subject}}}, at))
	}
	raise("last week", r.now.Add(-8*24*time.Hour))
	raise("this week", r.now.Add(-time.Hour))
	raise("too", r.now.Add(-time.Hour))

	if got := r.sent(0); len(got) != 0 {
		t.Fatalf("sent before its time: %s", got[0].raw)
	}
	// Two servers that both believe to lead, and a receiver that is down.
	r.status = http.StatusServiceUnavailable
	r.now = r.now.Add(time.Second)
	r.must(r.server().addSummaries(t.Context()))
	if got := r.sent(0); len(got) != 1 {
		t.Fatalf("%d messages, want 1", len(got))
	}
	r.status = http.StatusOK
	r.seen(hosts[0], 10, 0) // does not change what is tried again
	got := r.sent(2 * time.Minute)
	if len(got) != 1 || got[0].body.Event != "weekly_summary" {
		t.Fatalf("tried again: %+v", got)
	}
	s := got[0].body.WeeklySummary
	first := func(in storage.SummaryHosts) string {
		names := make([]string, len(in.First))
		for i, h := range in.First {
			for j, of := range hosts {
				if of.ID == h.ID {
					names[i] = fmt.Sprint(j, h.Disk, h.Percent, h.Updates)
				}
			}
		}
		return fmt.Sprint(in.Count, names)
	}
	if got, want := fmt.Sprint(s.Hosts, first(s.DisksNearlyFull), first(s.SecurityUpdates), first(s.Offline), first(s.WithoutData)),
		fmt.Sprint(6, fmt.Sprint(2, []string{fmt.Sprint(1, "/var", 96, 0), fmt.Sprint(0, "/var", 91, 0)}), fmt.Sprint(2, []string{fmt.Sprint(2, "", 0, 23), fmt.Sprint(1, "", 0, 3)}),
			fmt.Sprint(1, []string{fmt.Sprint(5, "", 0, 0)}), fmt.Sprint(1, []string{fmt.Sprint(3, "", 0, 0)})); got != want {
		t.Errorf("hosts: %s\nwant   %s", got, want)
	}
	if a := s.Alerts; a.Opened != 2 || a.Active != 2 || a.BySeverity["high"] != 2 || a.MostFrequent == nil || a.MostFrequent.Kind != storage.AlertUsageHigh || a.MostFrequent.Count != 2 {
		t.Errorf("alerts: %+v", a)
	}
	list, _, err := r.db.Alerts().ChannelDeliveries(t.Context(), ch.ID, storage.PageOpts{})
	if err != nil || len(list) != 1 || !list[0].Summary {
		t.Errorf("messages of the channel: %+v, %v", list, err)
	}
	if got := r.sent(time.Hour); len(got) != 0 {
		t.Errorf("sent twice: %s", got[0].raw)
	}
	if got := r.sent(7 * 24 * time.Hour); len(got) != 1 {
		t.Errorf("%d messages a week later, want 1", len(got))
	}
}

func TestWeeklySummaryLate(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := r.ch(ChannelSlack, "")
	due := r.weekly(ch)
	if got := r.sent(due + summaryLate + time.Minute); len(got) != 0 {
		t.Fatalf("more than a day late: %s", got[0].raw)
	}
	if got := r.sent(week - time.Minute); len(got) != 1 {
		t.Fatalf("%d messages, want the next one, a day late", len(got))
	}
	// A change of something else does not move it, turning the channel off ends it.
	stale := *ch
	stale.Name = "renamed"
	r.must(r.db.Alerts().UpdateChannel(t.Context(), &stale, nil, "u-scale", r.now, nil))
	if got := r.sent(time.Minute); len(got) != 0 {
		t.Fatalf("a change sent it again: %s", got[0].raw)
	}
	ch.Enabled, ch.SummaryNextAt = false, 0
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, nil, "u-scale", r.now, nil))
	if got := r.sent(week); len(got) != 0 {
		t.Errorf("sent while off: %s", got[0].raw)
	}
}

// Links work where alerts are a block of code, and names stay names.
func TestWeeklySummaryMarkup(t *testing.T) {
	now := time.Date(2026, 3, 2, 1, 0, 0, 0, time.UTC)
	s := exampleSummary(now)
	s.DisksNearlyFull.First[0].Name = "<b>@all_x"
	m := message{language: translate.English, summary: s, project: &storage.Project{Name: "P"}, web: "https://p.example/projects/p", now: now}
	const link = "\nhttps://p.example/projects/p/hosts\n"
	if got := m.telegram(); !strings.Contains(got, "<code>&lt;b&gt;@all_x: /var is 96% full, full around Dec 24</code>") || !strings.Contains(got, link) {
		t.Errorf("Telegram:\n%s", got)
	}
	if got := m.discord(); !strings.Contains(got, `\<b\>`) || strings.Contains(got, "```") || !strings.Contains(got, link) {
		t.Errorf("Discord:\n%s", got)
	}
	if got, err := m.emailHTML(); err != nil || !strings.Contains(got, `href="https://p.example/projects/p/security"`) || strings.Contains(got, "<b>@") {
		t.Errorf("mail:\n%s", got)
	}
	if got := m.text(300, plain); strings.Contains(got, "https://") || strings.Count(got, "\n") != 5 {
		t.Errorf("without room for all:\n%s", got)
	}
	if ntfyPriority.of(m) != 2 || barkLevel.of(m) != "passive" {
		t.Error("a summary is urgent")
	}
}
