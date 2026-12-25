package alerts

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/weeklyreport"
	"github.com/WangYihang/Platypus/pkg/version"
)

const (
	// maxReport is the size of a PDF that mail servers still take.
	maxReport = 5 << 20
	// maxReportText is how much of a title or name the PDF has, in bytes.
	maxReportText = 300
)

// attachReport gives m the PDF, and the numbers that are in it. A quiet week
// has none. Without it the mail goes out all the same, and says so.
func (w *Channels) attachReport(ctx context.Context, m *message) {
	if m.summary.Quiet() {
		return
	}
	w.report.Lock()
	defer w.report.Unlock()
	summary, digest, pdf, err := w.weeklyReport(ctx, *m)
	if err != nil {
		w.logger.Warn("weekly report not made", slog.String("project_id", m.project.ID), slog.String("error", err.Error()))
		m.noReport = true
		return
	}
	m.summary, m.digest, m.report = summary, digest, pdf
}

func (w *Channels) weeklyReport(ctx context.Context, m message) (s *storage.WeeklySummary, digest weeklyreport.Digest, pdf []byte, err error) {
	defer func() {
		// Names come from hosts: what the PDF library cannot take must not stop the server.
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	s, report, err := w.gatherReport(ctx, m)
	if err != nil {
		return nil, digest, nil, err
	}
	var b bytes.Buffer
	if digest, err = weeklyreport.WritePDF(&b, report, m.language); err != nil {
		return nil, digest, nil, err
	}
	if b.Len() > maxReport {
		return nil, digest, nil, fmt.Errorf("the PDF has %d bytes, more than %d", b.Len(), maxReport)
	}
	return s, digest, b.Bytes(), nil
}

// gatherReport reads the week of the summary of m again, with the whole lists.
func (w *Channels) gatherReport(ctx context.Context, m message) (*storage.WeeklySummary, *weeklyreport.Report, error) {
	hosts, err := w.weekHosts(ctx, m.project.ID, m.summary.To)
	if err != nil {
		return nil, nil, err
	}
	s := hosts.summary()
	s.TimeZone = m.summary.TimeZone
	r := &weeklyreport.Report{Project: reportText(m.project.Name), ServerVersion: version.Version, From: s.From, To: s.To, Zone: m.weekZone(), Hosts: s.Hosts}
	for list, of := range map[*[]weeklyreport.Disk][]weekHost{&r.Disks: hosts.full, &r.Filling: hosts.filling} {
		if *list, err = w.reportDisks(ctx, of, s.From); err != nil {
			return nil, nil, err
		}
	}
	for _, h := range hosts.updates {
		r.Updates = append(r.Updates, weeklyreport.Updates{Host: reportText(h.Name), Security: h.Updates, All: h.updates.Total, CheckedAt: h.checked})
	}
	for _, h := range hosts.gone {
		r.Offline = append(r.Offline, weeklyreport.Offline{Host: reportText(h.Name), LastSeenAt: *h.LastSeenAt})
	}
	for _, h := range hosts.unknown {
		r.NoData = append(r.NoData, weeklyreport.NoData{Host: reportText(h.Name), Disks: h.noDisks, Updates: h.noUpdates})
	}
	s.Alerts, r.Alerts, err = w.reportAlerts(ctx, m, s.From, s.To)
	return s, r, err
}

func reportText(s string) string { return shorten(s, maxReportText, plain) }

// reportDisks adds how full the disks that the report names were at before.
func (w *Channels) reportDisks(ctx context.Context, full []weekHost, before time.Time) ([]weeklyreport.Disk, error) {
	out := make([]weeklyreport.Disk, len(full))
	for i, h := range full {
		out[i] = weeklyreport.Disk{Host: reportText(h.Name), Path: reportText(h.Disk), Percent: h.Percent}
		if day, err := time.Parse(time.DateOnly, h.FullOn); err == nil {
			out[i].FullOn = day
		}
		if i >= weeklyreport.MaxRows {
			continue
		}
		hours, err := w.db.HostUsage().List(ctx, storage.UsageHours, h.ID, before.Add(-goneAfter), before)
		if err != nil {
			return nil, err
		}
		for _, u := range hours {
			if percent, ok := u.Disks[h.Disk]; ok {
				out[i].WeekAgo = new(int(percent))
			}
		}
	}
	return out, nil
}

func (w *Channels) reportAlerts(ctx context.Context, m message, from, to time.Time) (storage.WeekAlerts, weeklyreport.Alerts, error) {
	repo, project := w.db.Alerts(), m.project
	var out weeklyreport.Alerts
	counts, rules, err := repo.AlertsBetween(ctx, project.ID, from, to)
	if err != nil {
		return counts, out, err
	}
	out.Opened, out.Active = counts.Opened, counts.Active
	for _, r := range rules {
		name := ruleName(m.language, storage.NoticedAlert{Alert: &storage.Alert{Kind: r.Kind, RuleName: r.Name}})
		out.Rules = append(out.Rules, weeklyreport.Rule{Name: reportText(name), Opened: r.Count, Active: r.Active})
	}
	// Not known when there was no project yet, or its alerts are deleted already.
	before := from.Add(-week)
	if days := w.AlertDays(); project.CreatedAt.Before(before) && (days == 0 || time.Duration(days)*24*time.Hour >= 2*week) {
		earlier, _, err := repo.AlertsBetween(ctx, project.ID, before, from)
		if err != nil {
			return counts, out, err
		}
		out.WeekBefore = &earlier.Opened
	}
	opened, err := repo.AlertsOverTime(ctx, project.ID, from, to)
	if err != nil {
		return counts, out, err
	}
	out.Days = perDay(opened, from.In(m.weekZone()), to)
	open, all, err := repo.UnfinishedAlerts(ctx, project.ID, to, weeklyreport.MaxRows)
	out.OpenAll = all
	for _, a := range open {
		out.Open = append(out.Open, weeklyreport.Alert{
			Severity: a.Severity, Title: reportText(m.alertTitle(a)), Host: reportText(a.Hostname), TakenBy: a.TakenByName, OpenedAt: time.UnixMilli(a.OpenedAt),
		})
	}
	return counts, out, err
}

// perDay adds up the alerts of each day from the one of from, in its time zone.
func perDay(opened []storage.OpenedCount, from, to time.Time) []weeklyreport.Day {
	var out []weeklyreport.Day
	for i := 0; ; i++ {
		day := time.Date(from.Year(), from.Month(), from.Day()+i, 0, 0, 0, 0, from.Location())
		if !day.Before(to) {
			return out
		}
		out = append(out, weeklyreport.Day{Date: day})
		next := time.Date(from.Year(), from.Month(), from.Day()+i+1, 0, 0, 0, 0, from.Location())
		for ; len(opened) > 0 && opened[0].At.Before(next); opened = opened[1:] {
			for s, severity := range weeklyreport.Severities {
				if opened[0].Severity == severity {
					out[i].Alerts[s] += opened[0].Count
				}
			}
		}
	}
}
