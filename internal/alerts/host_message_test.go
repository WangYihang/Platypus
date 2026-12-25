package alerts

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// hostsFile has messages about one host as they are sent, to be read by
// people too.
const hostsFile = "testdata/host_messages.txt"

var everySwitch = storage.ChannelSettings{SettingAddresses: "true", SettingPeople: "true", SettingNote: "true"}

// exampleFacts are of a host that went offline at 13:02 in Shanghai, and of
// one that came back at 12:37.
func exampleFacts() (now time.Time, offline, online *hostFacts) {
	now = time.Date(2026, 12, 25, 5, 3, 12, 0, time.UTC)
	gone, back := now.Add(-time.Minute), now.Add(-26*time.Minute)
	ms := int64(24)
	offline = &hostFacts{
		NoticedHost: storage.NoticedHost{ID: "h1", Name: "web-fra-01", At: gone.UnixMilli()},
		host: &storage.Host{
			ID: "h1", OS: "linux", Platform: "ubuntu", PlatformVersion: "24.04", Arch: "x86_64", KernelVersion: "6.8.0-49-generic", MachineType: "vm",
			ProductVendor: "Amazon EC2", ProductName: "c5.xlarge", NumCPU: 4, MemTotalBytes: 8 << 30, BuildVersion: "v2.3.0",
			BootTimeUnix: gone.Add(-41*24*time.Hour - time.Hour).Unix(), PrimaryIP: "10.0.3.21", PublicIPv4: "203.0.113.8",
		},
		usage: &hostUsage{
			at: gone, cpu: 23.4, load: 1.8, memory: 97.2, swap: 93, disks: map[string]float64{"/var": 100, "/": 41},
			memoryUsed: 8_350_000_000, memoryInstalled: 8 << 30,
		},
		oomKills: 2, services: []*storage.Problem{{Name: "nginx.service", Problem: "service_failed", SeenAt: gone.Add(-5 * time.Minute).Unix()}},
		open:    []storage.OpenAlerts{{Severity: "critical", N: 1, Taken: true, TakenByName: "lina"}, {Severity: "medium", N: 1}},
		steps:   []storage.HostStep{{At: gone.Add(-4 * time.Minute), Kind: storage.WorkTerminal, Username: "wanglei"}},
		tags:    []storage.HostTag{{Key: "env", Value: "prod"}, {Key: "role", Value: "web"}},
		note:    "Front end.\nWhen it is down, move the traffic to web-fra-02 first.",
		running: 6, readAt: gone.Add(-10 * time.Hour),
	}
	online = &hostFacts{
		NoticedHost: storage.NoticedHost{ID: "h2", Name: "db-ams-02", Online: true, At: back.UnixMilli()},
		host: &storage.Host{
			ID: "h2", OS: "linux", Platform: "ubuntu", PlatformVersion: "24.04", Arch: "x86_64", KernelVersion: "6.8.0-51-generic", MachineType: "bare_metal",
			ProductVendor: "Dell Inc.", ProductName: "PowerEdge R650", NumCPU: 8, MemTotalBytes: 32 << 30, BuildVersion: "v2.3.0",
			BootTimeUnix: back.Add(-time.Minute).Unix(), PublicIPv4: "198.51.100.23", LatencyMS: &ms,
		},
		before: &storage.HostBefore{
			LastSeenAt: back.Add(-6 * time.Minute), BootTimeUnix: back.Add(-1000 * time.Hour).Unix(), OS: "linux", Platform: "ubuntu", PlatformVersion: "24.04",
			KernelVersion: "6.8.0-49-generic", BuildVersion: "v2.3.0", PublicIPv4: "198.51.100.7", NumCPU: 8, MemTotalBytes: 32<<30 - 4<<20,
		},
		usage: &hostUsage{at: back, cpu: 8, load: math.NaN(), memory: 31, swap: math.NaN(), memoryUsed: 10_650_000_000, memoryInstalled: 32 << 30},
		steps: []storage.HostStep{
			{At: back.Add(-20 * time.Minute), Kind: storage.WorkTask, Script: "Warm the cache", Username: "", Automatic: true, TaskKind: "exec"},
			{At: back.Add(-9 * time.Minute), Kind: storage.WorkTask, TaskKind: "package_install", Username: "wanglei"},
		},
		tags: []storage.HostTag{{Key: "role", Value: "db"}}, updates: 3,
	}
	return now, offline, online
}

func aboutMessage(l translate.Language, now time.Time, settings storage.ChannelSettings, facts ...*hostFacts) message {
	m := message{
		language: l, now: now, zone: time.FixedZone("", 8*3600), project: &storage.Project{ID: "p", Name: "Production"}, channel: "Ops",
		web: "https://platypus.example.com/projects/production",
	}
	c := m.newClock()
	for _, f := range facts {
		m.hosts = append(m.hosts, f.NoticedHost)
		if f.Online {
			m.hostsAll.Online++
		} else {
			m.hostsAll.Offline++
		}
		m.hostsAbout = append(m.hostsAbout, m.about(c, f, settings))
	}
	return m
}

// What is said of a host in both languages, with everything allowed and with
// nothing.
func TestHostMessages(t *testing.T) {
	now, offline, online := exampleFacts()
	var b strings.Builder
	add := func(name string, m message) {
		fmt.Fprintf(&b, "## %s\n\n%s\n\n%s\n\n", name, m.title(), m.text(math.MaxInt, plain))
	}
	for _, l := range []translate.Language{translate.English, translate.Chinese} {
		add("offline, every switch on, "+string(l), aboutMessage(l, now, everySwitch, offline))
		add("back online, every switch on, "+string(l), aboutMessage(l, now, everySwitch, online))
		add("offline, "+string(l), aboutMessage(l, now, nil, offline))
		add("back online, "+string(l), aboutMessage(l, now, nil, online))
		phone := aboutMessage(l, now, nil, offline, online)
		phone.brief = true
		add("both on a phone, "+string(l), phone)
	}
	m := aboutMessage(translate.Chinese, now, everySwitch, offline)
	for _, as := range []struct {
		service string
		body    any
	}{{"Feishu", m.aboutFeishu()}, {"Slack", m.aboutSlack()}, {"Discord", m.aboutDiscord()}, {"WeCom", m.aboutWeCom()}, {"DingTalk", m.aboutDingTalk()}} {
		card, err := json.MarshalIndent(as.body, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", as.service, strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(card)))
	}
	fmt.Fprintf(&b, "## Telegram\n\n%s\n", m.aboutTelegram())
	if *update {
		if err := os.WriteFile(hostsFile, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile(hostsFile); err != nil || string(want) != b.String() {
		t.Errorf("%s is not what is sent (%v): go test ./internal/alerts -run HostMessages -update, and read the difference", hostsFile, err)
	}
}
