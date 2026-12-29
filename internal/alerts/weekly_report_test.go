package alerts

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// attachment returns the texts of a mail, and the name and content of its file.
func attachment(t *testing.T, raw string) (texts, name string, pdf []byte) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if kind != "multipart/mixed" {
		p := parseMail(t, raw)
		return p.text + p.html, "", nil
	}
	parts := multipart.NewReader(m.Body, params["boundary"])
	first, err := parts.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	inner, _ := io.ReadAll(first)
	p := parseMail(t, "Content-Type: "+first.Header.Get("Content-Type")+"\r\n\r\n"+string(inner))
	file, err := parts.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	name = file.FileName()
	if pdf, err = io.ReadAll(base64.NewDecoder(base64.StdEncoding, file)); err != nil {
		t.Fatal(err)
	}
	return p.text + p.html, name, pdf
}

func TestWeeklyReport(t *testing.T) {
	r := newReceiver(newWorld(t, 3))
	ch, srv := r.email("ops@example.com")
	set := func(value string) {
		r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, storage.ChannelSettings{SettingWeeklyReport: value}, "u-scale", r.now, nil))
	}
	set("true")
	ch.Language = translate.Chinese
	hosts := r.fleet.Hosts[0]
	next := func() (string, string, []byte) {
		t.Helper()
		r.now = r.now.Add(r.weekly(ch))
		r.seen(hosts[0], 50, 0)
		r.seen(hosts[2], 50, 0)
		r.seen(hosts[1], 96.4, 3)
		before := len(srv.Mails())
		r.sent(0)
		mails := srv.Mails()
		if len(mails) != before+1 {
			t.Fatalf("%d mails, want 1", len(mails)-before)
		}
		return attachment(t, mails[before].Data)
	}

	texts, name, pdf := next()
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !strings.HasPrefix(name, "每周报告-") || !strings.HasSuffix(name, ".pdf") {
		t.Errorf("file %q of %d bytes", name, len(pdf))
	}
	if !strings.Contains(texts, "磁盘空间不足：1 台主机") || !strings.Contains(texts, "详情见附件") || !strings.Contains(texts, "1. 清理磁盘 /var") || strings.Contains(texts, "/security") {
		t.Errorf("the mail of a PDF:\n%s", texts)
	}
	set("")
	if texts, _, pdf := next(); pdf != nil || !strings.Contains(texts, "/var") {
		t.Errorf("switched off:\n%s", texts)
	}
	set("true")
	_, err := r.db.ExecContext(t.Context(), `DROP TABLE host_metrics_hours`)
	r.must(err)
	r.sender.logger = slog.New(slog.DiscardHandler)
	if texts, _, pdf := next(); pdf != nil || !strings.Contains(texts, "/var") || !strings.Contains(texts, "未能生成 PDF 报告") {
		t.Errorf("the PDF failed:\n%s", texts)
	}
}

func TestWeeklyReportOfAQuietWeek(t *testing.T) {
	m := message{summary: &storage.WeeklySummary{Hosts: 3}}
	newReceiver(newWorld(t, 1)).sender.attachReport(t.Context(), &m)
	if m.report != nil || m.noReport {
		t.Error("it has a PDF")
	}
}

func TestWeeklyReportData(t *testing.T) {
	r := newReceiver(newWorld(t, 2))
	host := r.fleet.Hosts[0][0]
	r.seen(host, 96.4, 3)
	to := r.now.UTC().Truncate(time.Second).Add(time.Second)
	r.must(r.db.HostUsage().Insert(t.Context(), storage.UsageHours, []storage.UsageRow{
		{HostID: host.ID, HostUsage: storage.HostUsage{At: to.Add(-week - 5*time.Hour), Disks: map[string]float64{"/var": 70}}},
		{HostID: host.ID, HostUsage: storage.HostUsage{At: to.Add(-week - 2*time.Hour), Disks: map[string]float64{"/var": 88.7}}},
		{HostID: host.ID, HostUsage: storage.HostUsage{At: to.Add(-week + 2*time.Hour), Disks: map[string]float64{"/var": 90}}}}))
	raise := func(kind, severity string, at time.Time) {
		r.enable(kind, true)
		r.must(r.db.Alerts().Apply(t.Context(), storage.AlertChanges{Raise: []storage.AlertRaise{
			{Rule: r.rule(kind), HostID: host.ID, Hostname: "db", Subject: at.String(), Severity: severity, Title: severity + kind}}}, at))
	}
	raise(storage.AlertUsageHigh, "low", to.Add(-week-time.Hour))
	raise(storage.AlertUsageHigh, "medium", to.Add(-26*time.Hour))
	raise(storage.AlertUsageHigh, "critical", to.Add(-time.Hour))
	raise(storage.AlertLoginAfterFailures, "high", to.Add(-25*time.Hour))
	for _, a := range r.alerts() {
		if a.Kind == storage.AlertLoginAfterFailures { // which ends it
			_, err := r.db.Alerts().Acknowledge(t.Context(), storage.AllHosts(), a.ProjectID, []string{a.Kind}, []string{a.ID}, "u-scale", r.now)
			r.must(err)
		}
	}
	project, err := r.db.Projects().GetByID(t.Context(), host.ProjectID)
	r.must(err)
	project.CreatedAt = to.Add(-5 * week)
	m := message{language: translate.English, project: project, summary: &storage.WeeklySummary{To: to, TimeZone: "Asia/Kolkata"}}
	s, got, err := r.sender.gatherReport(t.Context(), m)
	r.must(err)
	if d := got.Disks; len(d) != 1 || d[0].Percent != 96 || d[0].WeekAgo == nil || *d[0].WeekAgo != 88 {
		t.Errorf("disks: %+v", d)
	}
	a := got.Alerts
	if s.Alerts.Opened != 3 || s.Alerts.Active != 2 || a.Opened != 3 || a.Active != 2 || a.OpenAll != 3 || a.WeekBefore == nil || *a.WeekBefore != 1 {
		t.Errorf("alerts: %+v\n%+v", s.Alerts, a)
	}
	open := make([]string, len(a.Open))
	for i, o := range a.Open {
		open[i] = o.Severity
	}
	if fmt.Sprint(open) != "[critical medium low]" || len(a.Rules) != 2 || a.Rules[0].Opened != 2 || a.Rules[1].Active != 0 {
		t.Errorf("open %v, rules %+v", open, a.Rules)
	}
	perDay := 0
	for _, d := range a.Days {
		perDay += d.Alerts[0] + d.Alerts[1] + d.Alerts[2] + d.Alerts[3]
	}
	if len(a.Days) != 8 || perDay != 3 {
		t.Errorf("days: %+v", a.Days)
	}
	r.sender.AlertDays = func() int { return 13 }
	if _, got, err := r.sender.gatherReport(t.Context(), m); err != nil || got.Alerts.WeekBefore != nil {
		t.Errorf("compared with alerts that may be deleted already: %v", err)
	}
}

// A day of a time zone begins where it does there, also when the clock changes.
func TestPerDay(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	to := time.Date(2026, 3, 30, 9, 0, 0, 0, zone) // the clock changed on the 29th
	at := func(day, hour, minute int) storage.OpenedCount {
		return storage.OpenedCount{At: time.Date(2026, 3, day, hour, minute, 0, 0, zone), Severity: "high", Count: 1}
	}
	days := perDay([]storage.OpenedCount{at(28, 23, 45), at(29, 0, 0), at(29, 23, 45), at(30, 0, 0)}, to.AddDate(0, 0, -7), to)
	got := make([]int, len(days))
	for i, d := range days {
		got[i] = d.Alerts[1]
	}
	if fmt.Sprint(got) != "[0 0 0 0 0 1 2 1]" {
		t.Errorf("by day: %v", got)
	}
}
