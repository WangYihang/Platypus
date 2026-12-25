package weeklyreport

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/translate"
)

func week() *Report {
	zone := time.FixedZone("Asia/Shanghai", 8*3600)
	to := time.Date(2026, 12, 25, 9, 0, 0, 0, zone)
	ago := func(d, h int) time.Time { return to.Add(-time.Duration(d*24+h) * time.Hour) }
	n := func(n int) *int { return &n }
	checked := ago(0, 5)
	r := &Report{
		Project: "商城生产环境", ServerVersion: "v2.2.0", From: ago(7, 0), To: to, Zone: zone, Hosts: 18,
		Disks:   []Disk{{"db-fra-01", "/var", 96, n(88), time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}, {"web-fra-01", "/", 91, n(90), time.Time{}}},
		Filling: []Disk{{"mes-01", "/var/lib/pgsql", 87, n(72), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}},
		Updates: []Updates{
			{"web-ams-01", 23, n(61), checked}, {"db-sjc-01", 18, n(44), checked}, {"mail-fra-01", 4, n(12), checked},
			{"git-fra-01", 2, n(9), checked}, {"wiki-fra-01", 1, nil, checked},
		},
		Offline: []Offline{{"files-ams-01", ago(1, 22)}},
		NoData:  []NoData{{"build-mac-01", true, true}, {"ci-ams-03", false, true}},
		Alerts: Alerts{
			Opened: 14, Active: 3, OpenAll: 3, WeekBefore: n(9),
			Rules: []Rule{{"用量过高", 6, 1}, {"服务出现故障", 4, 1}, {"受监视的文件被改动", 2, 0}, {"多次失败后登录成功", 1, 1}, {"新增 SSH 密钥", 1, 0}},
			Open: []Alert{
				{"critical", "root 从 203.0.113.200 登录，此前有 37 次失败的登录", "ad-ams-01", "wanglei", ago(0, 20)},
				{"high", "服务 redis-server.service 出现故障", "cache-fra-01", "", ago(0, 9)},
				{"medium", "磁盘 /var 已用 96%", "db-fra-01", "lina", ago(1, 3)},
			},
		},
	}
	for i, a := range [][4]int{{0, 1, 1, 0}, {0, 0, 1, 0}, {0, 0, 0, 0}, {0, 1, 2, 0}, {0, 1, 1, 0}, {0, 0, 1, 0}, {1, 1, 1, 0}, {0, 1, 0, 0}} {
		r.Alerts.Days = append(r.Alerts.Days, Day{ago(7-i, 0), a})
	}
	return r
}

// To look at the PDFs: REPORT_SAMPLES=/some/dir go test ./internal/weeklyreport
func TestSamples(t *testing.T) {
	dir := os.Getenv("REPORT_SAMPLES")
	if dir == "" {
		dir = t.TempDir()
	}
	for _, l := range []translate.Language{translate.Chinese, translate.English} {
		var b bytes.Buffer
		if _, err := WritePDF(&b, week(), l); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "weekly-"+string(l)+".pdf"), b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A project of many hosts with long names still has a PDF that a mail can carry.
func TestLargeProject(t *testing.T) {
	r := week()
	for i := range 10_000 {
		name := strings.Repeat("很长的名称", 18) + strconv.Itoa(i)
		r.Disks = append(r.Disks, Disk{Host: name, Path: "/" + name, Percent: 95})
		r.Filling = append(r.Filling, r.Disks[len(r.Disks)-1])
		r.Updates = append(r.Updates, Updates{Host: name, Security: 5})
		r.Offline = append(r.Offline, Offline{Host: name, LastSeenAt: r.From})
		r.NoData = append(r.NoData, NoData{Host: name, Disks: true})
	}
	var b bytes.Buffer
	if _, err := WritePDF(&b, r, translate.Chinese); err != nil || b.Len() > 2<<20 {
		t.Errorf("%d bytes, %v", b.Len(), err)
	}
	t.Logf("%d bytes", b.Len())
}
