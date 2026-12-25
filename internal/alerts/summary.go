package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/hostmetrics"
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

// weekHost is a host of a summary and what only the report says of it.
type weekHost struct {
	storage.SummaryHost
	updates            *packageaudit.Updates
	checked            time.Time
	noDisks, noUpdates bool
	fullOn             time.Time
}

// weekHosts sorts the hosts of a project into the lists of a summary.
type weekHosts struct {
	until                                 time.Time
	audits                                map[string]storage.ItemOfHost
	all                                   int
	full, filling, updates, gone, unknown []weekHost
}

func (w *Channels) summarize(ctx context.Context, projectID string, until time.Time) (*storage.WeeklySummary, error) {
	hosts, err := w.weekHosts(ctx, projectID, until)
	if err != nil {
		return nil, err
	}
	s := hosts.summary()
	s.Alerts, _, err = w.db.Alerts().AlertsBetween(ctx, projectID, s.From, s.To)
	return s, err
}

// weekHosts reads how the hosts of a project are at until.
func (w *Channels) weekHosts(ctx context.Context, projectID string, until time.Time) (*weekHosts, error) {
	audits, err := w.db.HostAudits(storage.InventoryKindPackageAudit).OneOfEach(ctx, projectID, packageaudit.TypeUpdates, until.Add(-week))
	if err != nil {
		return nil, err
	}
	of := &weekHosts{until: until, audits: audits}
	for after := ""; ; {
		hosts, err := w.db.Alerts().ScopeHosts(ctx, storage.AllHosts(), projectID, storage.AlertScope{}, after, batch)
		if err != nil {
			return nil, err
		}
		if len(hosts) == 0 {
			break
		}
		after = hosts[len(hosts)-1].ID
		of.all += len(hosts)
		if err := w.addHosts(ctx, of, projectID, hosts); err != nil {
			return nil, err
		}
	}
	of.sort()
	return of, nil
}

// addHosts adds a batch of the hosts of a project, with their disks.
func (w *Channels) addHosts(ctx context.Context, of *weekHosts, projectID string, hosts []storage.OfflineHost) error {
	ids := make([]string, len(hosts))
	for i, h := range hosts {
		ids[i] = h.ID
	}
	usage, err := w.db.HostUsage().Latest(ctx, ids, of.until.Add(-goneAfter))
	if err != nil {
		return err
	}
	forecasts, err := hostmetrics.ReadForecasts(ctx, w.db, ids, usage, of.until)
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		// The rest of the summary is worth sending without them.
		w.logger.Warn("weekly summary without forecasts", slog.String("project_id", projectID), slog.String("error", err.Error()))
	}
	for _, h := range hosts {
		of.add(h, usage[h.ID].Disks, forecasts[h.ID])
	}
	return nil
}

func (s *weekHosts) sort() {
	for list, by := range map[*[]weekHost]func(weekHost) int64{
		&s.full:    func(h weekHost) int64 { return -int64(h.Percent) },
		&s.updates: func(h weekHost) int64 { return -int64(h.Updates) },
		&s.filling: func(h weekHost) int64 { return h.fullOn.Unix() },
		&s.gone:    func(h weekHost) int64 { return h.LastSeenAt.Unix() },
		&s.unknown: func(weekHost) int64 { return 0 },
	} {
		slices.SortFunc(*list, func(a, b weekHost) int {
			return cmp.Or(cmp.Compare(by(a), by(b)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
		})
	}
}

func (s *weekHosts) add(h storage.OfflineHost, disks map[string]float64, forecasts map[string]hostmetrics.DiskForecast) {
	host := weekHost{SummaryHost: storage.SummaryHost{ID: h.ID, Name: h.Name}}
	if h.LastSeenAt.Before(s.until.Add(-goneAfter)) {
		seen := h.LastSeenAt.UTC()
		host.LastSeenAt = &seen
		s.gone = append(s.gone, host)
		return
	}
	disk, percent := fullest(disks)
	audit := s.audits[h.ID]
	host.updates, host.checked = updatesOf(audit.Item), audit.CollectedAt
	host.noDisks, host.noUpdates = disk == "", host.updates == nil
	if host.noDisks || host.noUpdates {
		s.unknown = append(s.unknown, host)
	}
	if KindOf(storage.AlertUsageHigh).Params.high(percent) {
		full := host
		full.Disk, full.Percent = disk, int(percent)
		if f := forecasts[disk]; f.Fills {
			full.FullOn = f.FullOn.Format(time.DateOnly)
		}
		s.full = append(s.full, full)
		forecasts = maps.Clone(forecasts)
		delete(forecasts, disk)
	}
	if disk, f := soonest(forecasts); f.Fills {
		filling := host
		filling.Disk, filling.Percent, filling.FullOn, filling.fullOn = disk, int(f.Used), f.FullOn.Format(time.DateOnly), f.FullOn
		s.filling = append(s.filling, filling)
	}
	if !host.noUpdates && *host.updates.SecurityTotal > 0 {
		host.Updates = *host.updates.SecurityTotal
		s.updates = append(s.updates, host)
	}
}

// summary has all but the alerts.
func (s *weekHosts) summary() *storage.WeeklySummary {
	to := s.until.UTC().Truncate(time.Second)
	return &storage.WeeklySummary{
		From: to.Add(-week), To: to, Hosts: s.all,
		DisksNearlyFull: firstOf(s.full), DisksFilling: firstOf(s.filling), SecurityUpdates: firstOf(s.updates), Offline: firstOf(s.gone), WithoutData: firstOf(s.unknown),
	}
}

// firstOf counts hosts and keeps the first.
func firstOf(hosts []weekHost) storage.SummaryHosts {
	out := storage.SummaryHosts{Count: len(hosts), First: []storage.SummaryHost{}}
	for _, h := range hosts[:min(len(hosts), maxNamed)] {
		out.First = append(out.First, h.SummaryHost)
	}
	return out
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

// soonest is the disk that will be full first. Its forecast has Fills false
// when none will.
func soonest(forecasts map[string]hostmetrics.DiskForecast) (disk string, first hostmetrics.DiskForecast) {
	for name, f := range forecasts {
		if f.Fills && (!first.Fills || f.Days < first.Days || f.Days == first.Days && name < disk) {
			disk, first = name, f
		}
	}
	return disk, first
}

// updatesOf is nil when the host does not know its security updates.
func updatesOf(audit json.RawMessage) *packageaudit.Updates {
	var item packageaudit.Item
	if json.Unmarshal(audit, &item) != nil || item.Updates == nil || item.Updates.SecurityTotal == nil {
		return nil
	}
	return item.Updates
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
	return t.In(m.weekZone()).Format(format)
}

// weekZone is that of the summary.
func (m message) weekZone() *time.Location {
	if zone, err := time.LoadLocation(m.summary.TimeZone); err == nil {
		return zone
	}
	return time.UTC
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
	disk := func(h storage.SummaryHost) string {
		used := diskUsed.In(l, summaryName(h.Disk), h.Percent)
		if day, err := time.Parse(time.DateOnly, h.FullOn); err == nil {
			// One date for all, in no time zone.
			used += comma.In(l) + diskFullOn.In(l, day.Format(dayFormat.In(l)))
		}
		return used
	}
	hosts(disksFull, s.DisksNearlyFull, "/hosts", disk)
	hosts(disksFilling, s.DisksFilling, "/hosts", disk)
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
