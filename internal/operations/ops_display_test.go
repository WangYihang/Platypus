package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/ipinfo/ipinfotest"
	"github.com/WangYihang/Platypus/internal/storage"
)

// displayFixture has three hosts in A with usage, and an alert on host busy.
func displayFixture(t *testing.T) (*fixture, map[string]string) {
	t.Helper()
	ipinfotest.Install(t, map[string]string{"1.1.1.0/24": "中国|江苏省|苏州市|电信|CN"})
	f, _ := alertFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	ids := map[string]string{}
	for name, percent := range map[string]float64{"busy": 93, "half": 85, "idle": 12} {
		h := addHost(t, f.db, "A", name, "1.1.1.1", storage.HostApprovalApproved, now)
		ids[name] = h.ID
		for _, ago := range []time.Duration{2, 5, 30} {
			u := storage.HostUsage{At: now.Add(-ago * time.Minute).Truncate(time.Minute), Disks: map[string]float64{"/": percent / 2, "/secret-mount": percent}}
			u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: percent, Max: 100}
			if err := f.db.HostUsage().Insert(ctx, storage.UsageMinutes, []storage.UsageRow{{HostID: h.ID, HostUsage: u}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return f, ids
}

func TestDisplayCounts(t *testing.T) {
	f, ids := displayFixture(t)
	ctx := context.Background()
	d, err := f.svc.ProjectDisplay.Do(ctx, f.callers["operator"], &ProjectRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	cpu := d.Usage.CPU
	got := fmt.Sprintf("%s %v; %d at %d places; cpu of %d: %.1f, %d over 80, %d over 90, top %v; disk %v; memory of %d; %d times, last %.1f",
		d.Project, d.Names, d.Places[0].Hosts, len(d.Places), cpu.Hosts, cpu.Average, cpu.Over80, cpu.Over90, cpu.Top, d.Usage.Disk.Top[0],
		d.Usage.Memory.Hosts, len(d.Usage.Hour), *d.Usage.Hour[len(d.Usage.Hour)-1].CPU)
	want := "A true; 3 at 1 places; cpu of 3: 63.3, 2 over 80, 1 over 90, top [{busy 93} {half 85} {idle 12}]; disk {busy 93}; memory of 0; 3 times, last 63.3"
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if d.Alerts.Open == 0 || len(d.Alerts.Worst) != displayAlerts || !slices.IsSortedFunc(d.Alerts.Worst, func(a, b DisplayAlert) int {
		return slices.Index([]string{"critical", "high", "medium", "low"}, a.Severity) - slices.Index([]string{"critical", "high", "medium", "low"}, b.Severity)
	}) {
		t.Errorf("alerts %+v", d.Alerts)
	}

	// Somebody who sees one host has the numbers of that host, not the shared ones.
	if _, err := f.db.ExecContext(ctx, `INSERT INTO host_tags (host_id, project_id, key, value) VALUES (?, 'A', 'role', 'web')`, ids["idle"]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE project_members SET host_tags = '["role=web"]' WHERE user_id = ?`, f.callers["operator"].UserID); err != nil {
		t.Fatal(err)
	}
	d, err = f.svc.ProjectDisplay.Do(ctx, f.callers["operator"], &ProjectRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Hosts != 1 || d.Alerts.Open != 0 || d.Usage.CPU.Average != 12 || *d.Usage.Hour[0].CPU != 12 {
		raw, _ := json.Marshal(d)
		t.Errorf("limited: %s", raw)
	}
}
