package operations

import (
	"io"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

var forecastNow = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

// fills stores 17 days of host up to forecastNow: / grows by 2 points a day to
// 87.8% at that midnight, and /srv is a read-only image, which is always full.
func fills(t *testing.T, db *storage.DB, host *storage.Host) {
	t.Helper()
	var rows []storage.UsageRow
	midnight := forecastNow.Truncate(24 * time.Hour)
	for at := midnight.AddDate(0, 0, -17); at.Before(forecastNow); at = at.Add(time.Hour) {
		rows = append(rows, storage.UsageRow{HostID: host.ID, HostUsage: storage.HostUsage{
			At: at, Disks: map[string]float64{"/": 87.8 + 2*at.Sub(midnight).Hours()/24, "/srv": 100},
		}})
	}
	if err := db.HostUsage().Insert(t.Context(), storage.UsageHours, rows); err != nil {
		t.Fatal(err)
	}
}

func TestDiskForecasts(t *testing.T) {
	f := diskSpaceFixture(t, func(mountpoint string, stream io.ReadWriteCloser) {
		_ = link.WriteFrame(stream, diskSpaceAnswer(mountpoint))
	})
	f.svc.now = func() time.Time { return forecastNow }
	fills(t, f.db, f.dbA)
	want := DiskForecast{Mountpoint: "/", FullOn: "2026-12-31", UsedPercent: 88.5, GrowthPerDay: 2}
	metrics := func(host *storage.Host) []DiskForecast {
		t.Helper()
		// It is about now, also for a chart of last month.
		m, err := f.svc.HostMetrics.Do(t.Context(), f.callers["viewer"], &HostMetricsRequest{
			HostTarget: HostTarget{Host: host.ID}, Since: forecastNow.AddDate(0, 0, -60).Unix(), Until: forecastNow.AddDate(0, 0, -30).Unix(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return m.DiskForecasts
	}
	if got := metrics(f.dbA); !slices.Equal(got, []DiskForecast{want}) {
		t.Errorf("usage: %+v", got)
	}
	if got := metrics(f.hostA); got == nil || len(got) != 0 {
		t.Errorf("a host without data: %+v", got)
	}
	space, err := f.svc.GetHostDiskSpace.Do(t.Context(), f.callers["operator"], &HostDiskSpaceRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil || len(space.FileSystems) != 2 || space.FileSystems[0].Forecast == nil || *space.FileSystems[0].Forecast != want || space.FileSystems[1].Forecast != nil {
		t.Fatalf("disk space: %+v, %v", space, err)
	}

	// Who has just cleaned up sees no estimate any more, before the hour is over.
	if err := f.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: f.dbA.ID, HostUsage: storage.HostUsage{
		At: forecastNow.Add(-time.Minute), Disks: map[string]float64{"/": 50, "/srv": 100},
	}}}); err != nil {
		t.Fatal(err)
	}
	if got := metrics(f.dbA); len(got) != 0 {
		t.Errorf("after a cleanup: %+v", got)
	}
}

// Who may see only some hosts (#612) sees neither the alert nor the estimate of another.
func TestDiskForecasts_SomeHosts(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.now = func() time.Time { return forecastNow }
	ctx, viewer := t.Context(), f.callers["viewer"]
	fills(t, f.db, f.hostA)
	fills(t, f.db, f.dbA)
	rule := alerts.NewRule("A", alerts.KindOf(storage.AlertDiskFilling), alerts.Params{}, storage.AlertScope{})
	if err := f.db.Alerts().CreateRule(ctx, &rule, nil, MaxAlertRules, "", forecastNow); err != nil {
		t.Fatal(err)
	}
	var raise []storage.AlertRaise
	for _, h := range []*storage.Host{f.hostA, f.dbA} {
		raise = append(raise, storage.AlertRaise{Rule: &rule, HostID: h.ID, Hostname: h.Hostname, Subject: h.ID + " /", Severity: rule.Severity, Title: "Disk /"})
	}
	if err := f.db.Alerts().Apply(ctx, storage.AlertChanges{Raise: raise}, forecastNow); err != nil {
		t.Fatal(err)
	}
	if err := f.db.HostAnnotations().SetTag(ctx, f.dbA.ID, "A", "role", "db", "chen", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE project_members SET host_tags = '["role=db"]' WHERE user_id = ?`, viewer.UserID); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.ListAlerts.Do(ctx, viewer, &ListAlertsRequest{Project: "A"})
	if err != nil || len(page.Alerts) != 1 || page.Alerts[0].HostID != f.dbA.ID {
		t.Fatalf("alerts: %+v, %v", page, err)
	}
	for host, code := range map[*storage.Host]apierror.Code{f.dbA: "", f.hostA: apierror.CodeNotFound} {
		m, err := f.svc.HostMetrics.Do(ctx, viewer, &HostMetricsRequest{HostTarget: HostTarget{Host: host.ID}})
		if (err == nil) != (code == "") || err != nil && KindOf(err) != code || err == nil && len(m.DiskForecasts) != 1 {
			t.Errorf("%s: %+v, %v", host.Hostname, m, err)
		}
	}
}
