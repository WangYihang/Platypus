package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	week = 7 * 24 * time.Hour
	// summaryLate is how late a summary is still sent, such as after the
	// server was off.
	summaryLate = 24 * time.Hour
	// goneAfter is how long a host is offline before a summary names it.
	goneAfter = 24 * time.Hour
	// maxSummaryName is how much of a name a summary has, in bytes.
	maxSummaryName = 60
)

// addSummaries makes the weekly summaries that are due messages.
func (w *Channels) addSummaries(ctx context.Context) error {
	due, err := w.db.Alerts().DueSummaries(ctx, w.now())
	if err != nil {
		return err
	}
	for _, ch := range due {
		if err := w.addSummary(ctx, ch); err != nil && ctx.Err() == nil {
			w.logger.Warn("weekly summary not written", slog.String("channel_id", ch.ID), slog.String("error", err.Error()))
		}
	}
	return nil
}

func (w *Channels) addSummary(ctx context.Context, ch *storage.AlertChannel) error {
	now := w.now()
	next, err := schedule.Next(ch.Summary, now)
	if err != nil {
		return err
	}
	var s *storage.WeeklySummary
	if now.Sub(time.UnixMilli(ch.SummaryNextAt)) <= summaryLate {
		if s, err = w.summarize(ctx, ch.ProjectID, now); err != nil {
			return err
		}
		s.TimeZone = ch.Summary.TimeZone
	}
	return w.db.Alerts().AddSummary(ctx, ch, s, next, now)
}

// summarize reads what a project needs now.
func (w *Channels) summarize(ctx context.Context, projectID string, now time.Time) (*storage.WeeklySummary, error) {
	s := &storage.WeeklySummary{From: now.Add(-week).UTC().Truncate(time.Second), To: now.UTC().Truncate(time.Second)}
	var err error
	if s.Alerts, err = w.db.Alerts().AlertsSince(ctx, projectID, s.From); err != nil {
		return nil, err
	}
	audits, err := w.db.HostAudits(storage.InventoryKindPackageAudit).OneOfEach(ctx, projectID, packageaudit.TypeUpdates, s.From)
	if err != nil {
		return nil, err
	}
	of := summaryHosts{now: now, audits: audits}
	for after := ""; ; {
		hosts, err := w.db.Alerts().ScopeHosts(ctx, storage.AllHosts(), projectID, storage.AlertScope{}, after, batch)
		if err != nil {
			return nil, err
		}
		if len(hosts) == 0 {
			break
		}
		after = hosts[len(hosts)-1].ID
		s.Hosts += len(hosts)
		ids := make([]string, len(hosts))
		for i, h := range hosts {
			ids[i] = h.ID
		}
		usage, err := w.db.HostUsage().Latest(ctx, ids, now.Add(-goneAfter))
		if err != nil {
			return nil, err
		}
		for _, h := range hosts {
			of.add(h, usage[h.ID].Disks)
		}
	}
	s.DisksNearlyFull = firstOf(of.full, func(h storage.SummaryHost) int64 { return -int64(h.Percent) })
	s.SecurityUpdates = firstOf(of.updates, func(h storage.SummaryHost) int64 { return -int64(h.Updates) })
	s.Offline = firstOf(of.gone, func(h storage.SummaryHost) int64 { return h.LastSeenAt.Unix() })
	s.WithoutData = firstOf(of.unknown, func(storage.SummaryHost) int64 { return 0 })
	return s, nil
}

// summaryHosts sorts hosts into the lists of a summary.
type summaryHosts struct {
	now                          time.Time
	audits                       map[string]json.RawMessage
	full, updates, gone, unknown []storage.SummaryHost
}

func (s *summaryHosts) add(h storage.OfflineHost, disks map[string]float64) {
	host := storage.SummaryHost{ID: h.ID, Name: h.Name}
	if h.LastSeenAt.Before(s.now.Add(-goneAfter)) {
		seen := h.LastSeenAt.UTC()
		host.LastSeenAt = &seen
		s.gone = append(s.gone, host)
		return
	}
	disk, percent := fullest(disks)
	pending := securityUpdates(s.audits[h.ID])
	if disk == "" || pending == nil {
		s.unknown = append(s.unknown, host)
	}
	if KindOf(storage.AlertUsageHigh).Params.high(percent) {
		full := host
		full.Disk, full.Percent = disk, int(percent)
		s.full = append(s.full, full)
	}
	if pending != nil && *pending > 0 {
		host.Updates = *pending
		s.updates = append(s.updates, host)
	}
}

// fullest is the disk that is the most full, "" when none is known.
func fullest(disks map[string]float64) (disk string, percent float64) {
	for name, p := range disks {
		if disk == "" || p > percent || p == percent && name < disk {
			disk, percent = name, p
		}
	}
	return disk, percent
}

// securityUpdates is nil when the host does not know them.
func securityUpdates(audit json.RawMessage) *int {
	var item packageaudit.Item
	if json.Unmarshal(audit, &item) != nil || item.Updates == nil {
		return nil
	}
	return item.Updates.SecurityTotal
}

// firstOf counts hosts and keeps those with the least by.
func firstOf(hosts []storage.SummaryHost, by func(storage.SummaryHost) int64) storage.SummaryHosts {
	slices.SortFunc(hosts, func(a, b storage.SummaryHost) int {
		return cmp.Or(cmp.Compare(by(a), by(b)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return storage.SummaryHosts{Count: len(hosts), First: append([]storage.SummaryHost{}, hosts[:min(len(hosts), maxNamed)]...)}
}

// summaryPart is a count, what it counts, and the page that shows more.
type summaryPart struct {
	head  string
	lines []string
	path  string
}

func (m message) summaryTitle() string {
	day := func(t time.Time) string { return m.localTime(t, dayFormat.In(m.language)) }
	return titleSummary.In(m.language, shorten(m.project.Name, 200, plain), day(m.summary.From), day(m.summary.To))
}

// localTime is t in the time zone of the summary.
func (m message) localTime(t time.Time, format string) string {
	if zone, err := time.LoadLocation(m.summary.TimeZone); err == nil {
		t = t.In(zone)
	}
	return t.Format(format)
}

// summaryParts leaves out what there is nothing to tell of.
func (m message) summaryParts() []summaryPart {
	l, s := m.language, m.summary
	var out []summaryPart
	hosts := func(what amount, in storage.SummaryHosts, path string, line func(storage.SummaryHost) string) {
		if in.Count == 0 {
			return
		}
		p := summaryPart{head: what.in(l, in.Count), path: path}
		for _, h := range in.First {
			p.lines = append(p.lines, summaryName(h.Name)+colon.In(l)+line(h))
		}
		if rest := in.Count - len(in.First); rest > 0 {
			p.lines[len(p.lines)-1] += comma.In(l) + moreHosts.In(l, rest)
		}
		out = append(out, p)
	}
	hosts(disksFull, s.DisksNearlyFull, "/hosts", func(h storage.SummaryHost) string { return diskUsed.In(l, summaryName(h.Disk), h.Percent) })
	hosts(updatesMissing, s.SecurityUpdates, "/security", func(h storage.SummaryHost) string { return updatesOfHost.in(l, h.Updates) })
	if s.Alerts.Opened > 0 {
		out = append(out, m.summaryAlerts())
	}
	hosts(hostsGone, s.Offline, "/hosts?status=offline", func(h storage.SummaryHost) string {
		return lastSeen.In(l, m.localTime(*h.LastSeenAt, dayTimeFormat.In(l)))
	})
	checked := s.Hosts - s.WithoutData.Count
	switch {
	case len(out) > 0:
	case s.Hosts == 0:
		out = append(out, summaryPart{head: noHosts.In(l)})
	case checked > 0:
		out = append(out, summaryPart{head: allInOrder.in(l, checked)})
	}
	if n := s.WithoutData.Count; n > 0 {
		names := make([]string, len(s.WithoutData.First))
		for i, h := range s.WithoutData.First {
			names[i] = summaryName(h.Name)
		}
		named := strings.Join(names, betweens.In(l))
		if rest := n - len(names); rest > 0 {
			named += comma.In(l) + moreHosts.In(l, rest)
		}
		out = append(out, summaryPart{head: hostsWithoutData.In(l, n, s.Hosts), lines: []string{named}})
	}
	return out
}

func (m message) summaryAlerts() summaryPart {
	l, a := m.language, m.summary.Alerts
	p := summaryPart{head: alertsOfWeek.In(l, a.Opened, a.Active), path: "/alerts/list"}
	if a.Active == 0 {
		p.head = alertsOfWeekOver.In(l, a.Opened)
	}
	var by []string
	for _, severity := range Severities {
		if n := a.BySeverity[severity]; n > 0 {
			by = append(by, ofSeverity.In(l, severityWord(l, severity), n))
		}
	}
	p.lines = append(p.lines, strings.Join(by, comma.In(l)))
	if most := a.MostFrequent; most != nil {
		name := ruleName(l, storage.NoticedAlert{Alert: &storage.Alert{Kind: most.Kind, RuleName: most.Name}})
		p.lines = append(p.lines, mostFrequent.In(l, summaryName(name), most.Count))
	}
	return p
}

func summaryName(name string) string { return shorten(name, maxSummaryName, plain) }

// summaryText has all parts, or only the counts for a push and when there is
// no room for more. clean is not for the links, which hold nothing from hosts.
func (m message) summaryText(limit int, clean func(string) string) string {
	var heads, parts []string
	for _, p := range m.summaryParts() {
		lines := []string{clean(p.head)}
		heads = append(heads, lines[0])
		for _, l := range p.lines {
			lines = append(lines, clean(l))
		}
		if p.path != "" {
			lines = append(lines, m.web+p.path)
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	if all := strings.Join(parts, "\n\n"); !m.brief && len(all) <= limit {
		return all + "\n" // a link to the overview follows
	}
	return strings.Join(heads, "\n")
}
