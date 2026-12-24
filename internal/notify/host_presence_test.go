package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

type recordingNotifier struct {
	notes []Notification
}

func (r *recordingNotifier) Notify(_ context.Context, n Notification) error {
	r.notes = append(r.notes, n)
	return nil
}

func TestHostPresenceMonitor_OnlineOfflineTransitions(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	sysID, err := storage.EnsureSystemUser(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.EnsureDefaultProject(ctx, db, sysID); err != nil {
		t.Fatal(err)
	}

	now := time.Unix(1700000000, 0).UTC()
	window := defaultHostOnlineWindow
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID:       storage.DefaultProjectID,
		MachineID:       "m1",
		Fingerprint:     "fp1",
		Hostname:        "web-01",
		Platform:        "ubuntu",
		PlatformVersion: "24.04",
		Arch:            "amd64",
		NumCPU:          4,
		MemTotalBytes:   8 << 30,
		BuildVersion:    "v2.0.0-rc.10",
		BuildCommit:     "4c6859bf1991",
		CurrentUser:     "root",
		PrimaryIP:       "192.168.1.10",
		PublicIPv4:      "203.0.113.8",
		AgentID:         "agent-1",
		SeenAt:          now.Add(-2 * window),
		InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Hosts().SetMetricsSnapshot(ctx, &storage.HostMetricsSnapshot{
		HostID:         host.ID,
		ProjectID:      storage.DefaultProjectID,
		CPUPercent:     12.5,
		MemUsedBytes:   4 << 30,
		MemTotalBytes:  8 << 30,
		DiskUsedBytes:  100 << 30,
		DiskTotalBytes: 200 << 30,
		SampledAtUnix:  now.Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID:       storage.DefaultProjectID,
		MachineID:       "m2",
		Fingerprint:     "fp2",
		Hostname:        "pending",
		AgentID:         "agent-pending",
		SeenAt:          now,
		InitialApproval: storage.HostApprovalPending,
	}); err != nil {
		t.Fatal(err)
	}

	notifier := &recordingNotifier{}
	m, err := NewHostPresenceMonitor(db, notifier, HostPresenceConfig{Language: translate.Chinese, WebURL: "https://platypus.example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return now }
	m.window = window
	poll := func() []Notification {
		t.Helper()
		notifier.notes = nil
		if err := m.poll(ctx); err != nil {
			t.Fatalf("poll: %v", err)
		}
		return append([]Notification(nil), notifier.notes...)
	}

	if got := poll(); len(got) != 0 {
		t.Fatalf("baseline emitted %+v", got)
	}

	if err := db.Hosts().TouchLastSeen(ctx, "agent-1", now, nil); err != nil {
		t.Fatal(err)
	}
	got := poll()
	if len(got) != 1 || got[0].Event != EventHostOnline || !strings.Contains(got[0].Title, "主机上线") {
		t.Fatalf("online transition = %+v", got)
	}
	for _, want := range []string{
		"**主机**: web-01", "**项目**: Default", "**系统**: 🐧 ubuntu 24.04 · x86_64",
		"**CPU**: 4 vCPU · <font color='green'>█</font><font color='grey'>░░░░░░░░░</font> <font color='green'>12.5%</font>",
		"**内存**: <font color='green'>█████</font><font color='grey'>░░░░░</font> <font color='green'>50.0%</font> (4.0 GiB / 8.0 GiB)",
		"**磁盘**: <font color='green'>█████</font><font color='grey'>░░░░░</font> <font color='green'>50.0%</font> (100.0 GiB / 200.0 GiB)",
		"**资源快照**: 2023-11-14 22:13:20 UTC",
		"**Agent**: v2.0.0-rc.10 (4c6859bf)",
		"**用户**: root", "**IP**: 192.168.1.10", "**公网 IP**: 203.0.113.8",
	} {
		if !strings.Contains(got[0].Body, want) {
			t.Errorf("online body missing %q: %s", want, got[0].Body)
		}
	}
	wantURL := "https://platypus.example.com/projects/default/hosts/" + host.ID + "/files"
	if got[0].URL != wantURL {
		t.Errorf("online URL = %q; want %q", got[0].URL, wantURL)
	}
	if got := poll(); len(got) != 0 {
		t.Fatalf("steady state repeated %+v", got)
	}

	if err := db.Hosts().TouchLastSeen(ctx, "agent-1", now.Add(-2*window), nil); err != nil {
		t.Fatal(err)
	}
	if got := poll(); len(got) != 0 {
		t.Fatalf("told too soon after the last: %+v", got)
	}
	now = now.Add(presenceSpacing)
	got = poll()
	if len(got) != 1 || got[0].Event != EventHostOffline || !strings.Contains(got[0].Title, "主机下线") {
		t.Fatalf("offline transition = %+v", got)
	}
	if !strings.Contains(got[0].Body, "**最后在线**: ") {
		t.Errorf("offline body missing last-seen line: %s", got[0].Body)
	}
	if got := poll(); len(got) != 0 {
		t.Fatalf("offline repeated %+v", got)
	}

	// In a mute the bot is quiet, and after it compares with what it told last.
	mute := storage.AlertMute{ProjectID: storage.DefaultProjectID, HostID: host.ID, CreatedBy: "u", StartsAt: now.UnixMilli(), EndsAt: now.Add(time.Hour).UnixMilli()}
	if err := db.Alerts().CreateMute(ctx, &mute, 1, now); err != nil {
		t.Fatal(err)
	}
	if err := db.Hosts().TouchLastSeen(ctx, "agent-1", now.Add(time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	if got := poll(); len(got) != 0 {
		t.Fatalf("told in a mute: %+v", got)
	}
	now = now.Add(time.Hour)
	if got := poll(); len(got) != 1 || got[0].Event != EventHostOnline {
		t.Fatalf("after the mute: %+v", got)
	}

	// Pending hosts never produce presence notifications.
	if err := db.Hosts().TouchLastSeen(ctx, "agent-pending", now, nil); err != nil {
		t.Fatal(err)
	}
	if got := poll(); len(got) != 0 {
		t.Fatalf("pending host emitted %+v", got)
	}
	if host.ID == "" {
		t.Fatal("approved host missing id")
	}
}

func TestHostPresenceTemplates(t *testing.T) {
	tmpls, err := parsePresenceTemplates(translate.English,
		"{{if .Online}}UP {{.Host}}{{else}}DOWN {{.Host}}{{end}}",
		"{{.Event}} {{.Project}} {{.URL}}",
	)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000000, 0).UTC()
	n, err := tmpls.render(storage.HostPresence{
		ID:          "h1",
		ProjectName: "Default",
		ProjectSlug: "default",
		Hostname:    "web-01",
	}, true, at, "https://ui.example.com/")
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "UP web-01" || n.Body != "host.online Default (default) https://ui.example.com/projects/default/hosts/h1/files" {
		t.Errorf("rendered notification = %+v", n)
	}
	if n.URL != "https://ui.example.com/projects/default/hosts/h1/files" {
		t.Errorf("URL = %q", n.URL)
	}
	for _, src := range []string{`{{.Bogus}}`, `{{if .Online}}`} {
		if err := ValidatePresenceTemplates(src, ""); err == nil {
			t.Errorf("ValidatePresenceTemplates(%q) = nil; want error", src)
		}
	}
}

func TestIPAttributionFormatting(t *testing.T) {
	info := ipinfo.Info{
		Country:  "中国",
		Province: "广东",
		City:     "深圳",
		ISP:      "电信",
	}
	if got := ipInfoLocation(info); got != "中国 · 广东 · 深圳" {
		t.Errorf("location = %q", got)
	}
	if got := withIPAttribution("203.0.113.8", info); got != "203.0.113.8 (中国 · 广东 · 深圳 · 电信)" {
		t.Errorf("with attribution = %q", got)
	}
	if got := ipInfoLocation(ipinfo.Info{Country: "中国", Province: "北京市", City: "北京市"}); got != "中国 · 北京市" {
		t.Errorf("repeated province/city = %q", got)
	}
	if got := withIPAttribution("192.168.1.10", ipinfo.Info{}); got != "192.168.1.10" {
		t.Errorf("no-geo attribution = %q", got)
	}
}

func TestUsageBar(t *testing.T) {
	cases := []struct {
		pct  float64
		want string
	}{
		{0, "<font color='green'></font><font color='grey'>░░░░░░░░░░</font>"},
		{12.5, "<font color='green'>█</font><font color='grey'>░░░░░░░░░</font>"},
		{69.9, "<font color='green'>███████</font><font color='grey'>░░░</font>"},
		{70, "<font color='red'>███████</font><font color='grey'>░░░</font>"},
		{100, "<font color='red'>██████████</font><font color='grey'></font>"},
		{150, "<font color='red'>██████████</font><font color='grey'></font>"},
		{-5, "<font color='green'></font><font color='grey'>░░░░░░░░░░</font>"},
	}
	for _, tc := range cases {
		if got := usageBar(tc.pct); got != tc.want {
			t.Errorf("usageBar(%v) = %q, want %q", tc.pct, got, tc.want)
		}
	}
	if got := usagePercentText(72.34); got != "<font color='red'>72.3%</font>" {
		t.Errorf("usagePercentText = %q", got)
	}
}

// The address called public is the agent's own finding, IPv4 first, then
// the link's; never a private one.
func TestHostPresencePublicIP(t *testing.T) {
	for _, tc := range []struct {
		name string
		host storage.HostPresence
		want string
	}{
		{"none", storage.HostPresence{PrimaryIP: "203.0.113.1"}, ""},
		{"IPv4 first", storage.HostPresence{PublicIPv4: "203.0.113.8", PublicIPv6: "2001:db8::8", EgressIP: "198.51.100.1"}, "203.0.113.8"},
		{"IPv6 before egress", storage.HostPresence{PublicIPv6: "2001:db8::8", EgressIP: "198.51.100.1"}, "2001:db8::8"},
		{"older agent", storage.HostPresence{PublicIP: "203.0.113.9", EgressIP: "198.51.100.1"}, "203.0.113.9"},
		{"egress", storage.HostPresence{EgressIP: "198.51.100.1"}, "198.51.100.1"},
		{"private egress", storage.HostPresence{EgressIP: "10.0.0.1"}, ""},
		{"loopback egress", storage.HostPresence{EgressIP: "127.0.0.1"}, ""},
	} {
		if got := hostPresencePublicIP(tc.host); got != tc.want {
			t.Errorf("%s: %q; want %q", tc.name, got, tc.want)
		}
	}
}
