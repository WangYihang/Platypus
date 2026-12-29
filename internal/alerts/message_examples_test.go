package alerts

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// examples has a message for each thing a JSON channel can be told of. The
// web UI shows them in the dialog of a channel.
const examples = "../../desktop/frontend/src/pages/alerts/messageExamples.json"

var update = flag.Bool("update", false, "write "+examples)

func exampleMessages() map[string]jsonBody {
	now := time.Date(2026, 12, 22, 5, 12, 9, 0, time.UTC)
	const host, name, id = "0197a1c2-5b1e-7c44-9d0e-3f6a2b8c9d10", "web-fra-01", "0197a1c3-0d2f-7a10-8f21-6c5d4e3b2a19"
	since := now.Add(-3 * time.Second).UnixMilli()
	base := message{
		delivery: id, project: &storage.Project{ID: "0197a1b0-7e61-7f0a-b2c3-d4e5f6071829", Name: "Production"},
		web: "https://platypus.example.com/projects/production", now: now,
		details: map[string]*HostDetails{host: NewHostDetails(&storage.Host{
			OS: "linux", Platform: "debian", PlatformVersion: "13.2", Arch: "amd64", KernelVersion: "6.12.57+deb13-amd64",
			CPUModel: "AMD EPYC 9354P 32-Core Processor", NumCPU: 4, MemTotalBytes: 8_326_279_168,
			PrimaryIP: "10.0.5.21", PublicIP: "203.0.113.21", PublicIPv4: "203.0.113.21", PrimaryMAC: "02:42:0a:00:05:15",
			BuildVersion: "2.0.0", FirstSeenAt: now.Add(-2 * time.Minute), LastSeenAt: now.Add(-3 * time.Second),
		}, []storage.HostTag{{Key: "env", Value: "prod"}, {Key: "web"}})},
	}
	out := map[string]jsonBody{}

	m := base
	m.total = map[string]int{storage.AlertEventOpened: 1}
	m.listed = []storage.NoticedAlert{{Event: storage.AlertEventOpened, Alert: &storage.Alert{
		ID: "0197a1c3-0b77-7d52-a1b2-c3d4e5f60718", RuleName: "Login after failed attempts", Kind: storage.AlertLoginAfterFailures, Severity: storage.SeverityCritical,
		Title:  "root logged in from 203.0.113.200 after 37 failed logins",
		HostID: host, Hostname: name, Count: 1, OpenedAt: since, LastSeenAt: since,
	}}}
	out["alerts"] = m.json()

	m = base
	m.hosts, m.hostsAll = []storage.NoticedHost{{ID: host, Name: name, Online: true, At: since}}, storage.HostCounts{Online: 1}
	details := *base.details[host]
	details.HostFacts = exampleHostFacts(now.Add(-3 * time.Second))
	m.details = map[string]*HostDetails{host: &details}
	out["host_events"] = m.json()

	m = base
	m.summary = exampleSummary(now)
	out["weekly_summary"] = m.json()

	about, alice := &storage.EventHost{ID: host, Name: name}, storage.EventActor{Type: "user", ID: "0197a1b1-22d3-7e4f-8a5b-6c7d8e9f0a1b", Name: "alice"}
	data := map[string]storage.EventData{
		storage.EventHostPending:            {Actor: storage.EventActor{Type: "agent", ID: "0197a1c2-4f00-7b3a-9c8d-7e6f5a4b3c2d"}, Host: about},
		storage.EventHostApproved:           {Actor: alice, Host: about},
		storage.EventBulkTaskEnded:          {Actor: alice, Task: &storage.EventTask{ID: id, Kind: "exec", Result: "partial", Hosts: map[string]int{"succeeded": 3, "failed": 1}}},
		storage.EventTerminalOpened:         {Actor: alice, Host: about},
		storage.EventPluginInstalled:        {Actor: alice, Host: about, Plugin: &storage.EventPlugin{ID: "com.platypus.sys-security", Version: "1.4.0"}},
		storage.EventPluginUpgraded:         {Actor: alice, Host: about, Plugin: &storage.EventPlugin{ID: "com.platypus.sys-security", Version: "1.4.0", FromVersion: "1.3.2"}},
		storage.EventEnrollmentTokenCreated: {Actor: alice, Token: &storage.EventToken{ID: id, Type: "enrollment_token"}},
		storage.EventInspectionEnded: {Actor: storage.EventActor{Type: "system"}, Inspection: &storage.EventInspection{
			ID: id, RunID: id, Name: "Baseline", Result: "finished", Hosts: 40, HostsFailed: 2, NewlyFailed: 1,
		}},
		storage.EventServerDiskLow: {Actor: storage.EventActor{Type: "system"}, Disk: &storage.EventDisk{Path: "/data", Level: "low", FreeBytes: 3 << 30, TotalBytes: 40 << 30}},
	}
	for _, e := range accountExamples() {
		if _, ok := data[e.event.Event]; !ok {
			data[e.event.Event] = e.event.EventData
		}
	}
	for _, event := range storage.ChannelEvents {
		m = base
		m.events = []storage.ChannelEvent{{ID: id, Event: event, At: since, EventData: data[event]}}
		if data[event].Account != nil {
			m.project, m.web, m.root, m.server = nil, "https://platypus.example.com/projects", "https://platypus.example.com/projects", true
			m.aboutAccount(nil)
		}
		out[event] = m.json()
	}
	return out
}

func exampleHostFacts(back time.Time) *HostFacts {
	gone, booted := back.Add(-6*time.Minute), back.Add(-40*time.Second)
	cpu, load, memory := 8.2, 0.4, 31.5
	return &HostFacts{
		OfflineFrom: &gone, RestartedAt: &booted,
		Usage:           &JSONUsage{At: back, CPU: &cpu, Load: &load, Memory: &memory, Disks: map[string]float64{"/": 41, "/var": 96}},
		Services:        []FailedService{{Name: "nginx.service", SeenAt: back}},
		OpenAlerts:      []JSONOpen{{Severity: storage.SeverityHigh, Count: 1, Taken: true}},
		Changes:         []JSONChange{{"kernel_version", "6.12.48+deb13-amd64", "6.12.57+deb13-amd64"}},
		Before:          []JSONStep{{At: gone.Add(-3 * time.Minute), Kind: storage.WorkTask, Task: "package_install"}},
		SecurityUpdates: 3,
	}
}

func exampleSummary(now time.Time) *storage.WeeklySummary {
	seen := now.Add(-46 * time.Hour)
	host := func(name string) storage.SummaryHost {
		return storage.SummaryHost{ID: "0197a1c2-5b1e-7c44-9d0e-3f6a2b8c9d10", Name: name}
	}
	db, web, ams, sjc, mail, files := host("db-fra-01"), host("web-fra-01"), host("web-ams-01"), host("db-sjc-01"), host("mail-fra-01"), host("files-ams-01")
	mes := host("mes-01")
	db.Disk, db.Percent, db.FullOn, web.Disk, web.Percent = "/var", 96, "2026-12-24", "/", 91
	mes.Disk, mes.Percent, mes.FullOn = "/var/lib/pgsql", 87, "2026-12-28"
	ams.Updates, sjc.Updates, mail.Updates = 23, 18, 1
	files.LastSeenAt = &seen
	return &storage.WeeklySummary{
		From: now.Add(-week), To: now, TimeZone: "Asia/Shanghai", Hosts: 18,
		DisksNearlyFull: storage.SummaryHosts{Count: 2, First: []storage.SummaryHost{db, web}},
		DisksFilling:    storage.SummaryHosts{Count: 1, First: []storage.SummaryHost{mes}},
		SecurityUpdates: storage.SummaryHosts{Count: 5, First: []storage.SummaryHost{ams, sjc, mail}},
		Alerts: storage.WeekAlerts{
			Opened: 14, Active: 3, BySeverity: map[string]int{"critical": 1, "high": 5, "medium": 8},
			MostFrequent: &storage.WeekRule{Name: "High usage", Kind: storage.AlertUsageHigh, Count: 6},
		},
		Offline:     storage.SummaryHosts{Count: 1, First: []storage.SummaryHost{files}},
		WithoutData: storage.SummaryHosts{Count: 2, First: []storage.SummaryHost{host("build-mac-01"), host("ci-ams-03")}},
	}
}

// The examples in the web UI and in the guides are what is really sent.
func TestMessageExamples(t *testing.T) {
	want, err := json.MarshalIndent(exampleMessages(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if *update {
		if err := os.WriteFile(examples, want, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(examples); err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is not what is sent (%v): go test ./internal/alerts -run MessageExamples -update", examples, err)
	}
	host, err := json.MarshalIndent(exampleMessages()["host_events"], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for _, guide := range []string{"../../docs/alert-webhook.md", "../../docs/zh/alert-webhook.md"} {
		if text, err := os.ReadFile(guide); err != nil || !strings.Contains(string(text), string(host)) {
			t.Errorf("%s (%v) has not this message:\n%s", guide, err, host)
		}
	}
}
