package alerts

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// wordsFile has one message of each kind in both languages, to be read by
// people too.
const wordsFile = "testdata/messages.txt"

// said is a sentence of the server by its code, with the name and value of
// each of its values, in English and as it is stored.
type said func(code string, values ...string) (string, sentence.Text)

func readSaid(t *testing.T) said {
	raw, err := os.ReadFile("../../scripts/finding_texts/english.json")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]map[string]map[string]string
	if err := json.Unmarshal(raw, &texts); err != nil {
		t.Fatal(err)
	}
	return func(code string, values ...string) (string, sentence.Text) {
		english, s := texts["sentence"][code]["text"], sentence.Sentence{Code: code, Values: map[string]string{}}
		if code == "finding" {
			english = texts["finding"][values[1]]["title"]
		}
		if english == "" {
			t.Fatalf("the server has no sentence %s %v", code, values)
		}
		for i := 0; i < len(values); i += 2 {
			s.Values[values[i]] = values[i+1]
			shown := values[i+1]
			if values[i] == "finding" {
				shown = texts["finding"][shown]["title"]
			}
			english = strings.ReplaceAll(english, "{{"+values[i]+"}}", shown)
		}
		return english, sentence.Text{s}
	}
}

// alertExamples has the title, the detail and the reason of the end of an
// alert of each kind. A new kind needs one.
func alertExamples() map[string][3][]string {
	const at = "2026-12-22 05:12 UTC"
	return map[string][3][]string{
		storage.AlertSSHKeyAdded:        {{"ssh_key_new", "user", "deploy"}, {"ssh_key_accepted", "fingerprint", "SHA256:9f2c", "type", "ssh-ed25519"}, {"rule_off"}},
		storage.AlertLoginAfterFailures: {{"login_after_failures", "user", "root", "address", "203.0.113.200", "count", "37"}, {"login_at", "time", at}, {"rule_off"}},
		storage.AlertFindingNew:         {{"finding", "id", "ssh_audit.permit_empty_passwords"}, {"found_by_ssh_audit"}, {"finding_less_severe", "severity", "low"}},
		storage.AlertLoginFailures:      {{"logins_failed", "count", "64", "minutes", "10"}, {"busiest", "addresses", "203.0.113.9 (60), 203.0.113.12 (4)"}, {"rule_off"}},
		storage.AlertHostOffline:        {{"offline"}, {"last_seen", "time", at}, {"back_online"}},
		storage.AlertHostIndirect:       {{"indirect"}, {"indirect_through", "host", "gateway-01"}, {"direct_again"}},
		storage.AlertUsageHigh:          {{"disk_full", "disk", "/var", "percent", "93"}, {"usage_since", "limit", "90", "minutes", "15", "time", at}, {"down_to", "percent", "71"}},
		storage.AlertDiskFilling:        {{"disk_filling", "disk", "/var/lib/pgsql", "date", "2026-12-31"}, {"disk_growth", "percent", "87", "points", "2.1", "days", "17"}, {"disk_not_filling", "percent", "64"}},
		storage.AlertHostHealth:         {{"problem_of", "finding", "hardware.disk_unreadable_sectors", "name", "sda"}, {"problem_detail", "detail", "sda WD40EFRX: 12 sectors cannot be read (4 before)"}, {"finding_gone"}},
		storage.AlertServiceFailed:      {{"problems_new", "count", "4"}, {"and_more", "names", "nginx, redis, cron", "more", "1"}, {"problems_gone"}},
		storage.AlertBackupProblem:      {{"problem_of", "finding", "backups.backup_old", "name", "restic"}, {"problem_detail", "detail", "The last change of the newest, /backup/db.gz, was at 2026-12-19 05:12 UTC, more than 26 hours ago"}, {"problem_expected"}},
		storage.AlertVulnerabilityNew:   {{"vulnerability_new", "package", "openssl"}, {"vulnerability_ids", "names", "CVE-2026-28390, CVE-2026-28391"}, {"vulnerability_gone"}},
		storage.AlertOomKill:            {{"oom_in_service", "process", "java", "service", "app.service"}, {"oom_when", "time", at, "mb", "3072"}, {"oom_quiet"}},
		storage.AlertItemNew:            {{"item_new", "name", "0.0.0.0:8080/tcp"}, {"item_when", "from", "2026-12-22 04:00 UTC", "to", at}, {"rule_off"}},
		storage.AlertFileChanged:        {{"file_changed", "path", "/etc/ssh/sshd_config"}, {"file_when", "from", "2026-12-22 04:00 UTC", "to", at}, {"change_settled"}},
		storage.AlertMachineChanged:     {{"machine_changed"}, {"machine_when", "from", "2026-12-22 04:00 UTC", "to", at}, {"rule_off"}},
		storage.AlertScriptFailed:       {{"script_failed", "name", "Nightly cleanup", "failed", "2", "hosts", "40"}, {"script_failed_on", "hosts", "web-03, db-01"}, {"script_fine"}},
	}
}

type oneMessage struct {
	name string
	message
}

func bothExamples(t *testing.T) []oneMessage {
	say, texts := readSaid(t), alertExamples()
	now := time.Date(2026, 12, 22, 5, 12, 9, 0, time.UTC)
	ms := now.UnixMilli()
	var out []oneMessage
	add := func(name string, m message) {
		m.project, m.channel, m.web, m.now = &storage.Project{ID: "p", Name: "Production"}, "Ops", "https://platypus.example.com/projects/production", now
		out = append(out, oneMessage{name, m})
	}
	alert := func(kind, event, host string) storage.NoticedAlert {
		e := texts[kind]
		if e[0] == nil {
			t.Fatalf("alertExamples has none of %s", kind)
		}
		k := KindOf(kind)
		a := &storage.Alert{RuleID: kind, RuleName: k.Title, Kind: kind, Severity: k.Severity, HostID: host, Hostname: host, State: storage.AlertOpen, FinishedAt: ms}
		a.Title, a.Texts.Title = say(e[0][0], e[0][1:]...)
		a.Detail, a.Texts.Detail = say(e[1][0], e[1][1:]...)
		if event == storage.AlertEventResolved {
			a.State = storage.AlertResolved
			a.ResolvedReason, a.Texts.ResolvedReason = say(e[2][0], e[2][1:]...)
		}
		return storage.NoticedAlert{Event: event, Alert: a}
	}
	many := func(change func(i int, a *storage.NoticedAlert), kind, event string) message {
		m := message{total: map[string]int{event: 5}}
		for i := range 5 {
			a := alert(kind, event, fmt.Sprintf("web-%02d", i+1))
			change(i, &a)
			m.listed = append(m.listed, a)
		}
		return m
	}
	same := func(int, *storage.NoticedAlert) {}
	for _, k := range Kinds {
		host := "web-01"
		if k.NoHost {
			host = ""
		}
		const opened, resolved = storage.AlertEventOpened, storage.AlertEventResolved
		add("alert "+k.Name, message{total: map[string]int{opened: 1, resolved: 1},
			listed: []storage.NoticedAlert{alert(k.Name, opened, host), alert(k.Name, resolved, host)}})
	}
	add("many hosts offline", many(same, storage.AlertHostOffline, storage.AlertEventOpened))
	add("many hosts back online", many(same, storage.AlertHostOffline, storage.AlertEventResolved))
	add("many hosts, other numbers", many(func(i int, a *storage.NoticedAlert) {
		percent := fmt.Sprint(91 + i)
		a.Title, a.Texts.Title = say("disk_full", "disk", "/var", "percent", percent)
	}, storage.AlertUsageHigh, storage.AlertEventOpened))
	add("many hosts, told late", many(func(_ int, a *storage.NoticedAlert) { a.State = storage.AlertResolved }, storage.AlertVulnerabilityNew, storage.AlertEventOpened))
	late := alert(storage.AlertOomKill, storage.AlertEventOpened, "web-01")
	late.State = storage.AlertResolved
	add("alert told late", message{total: map[string]int{storage.AlertEventOpened: 1}, listed: []storage.NoticedAlert{late}})
	const taken, released = storage.AlertEventTaken, storage.AlertEventReleased
	has := func(name string, a storage.NoticedAlert) storage.NoticedAlert {
		a.TakenBy, a.TakenByName = "u", name
		return a
	}
	add("alert with somebody on it", message{total: map[string]int{storage.AlertEventOpened: 1},
		listed: []storage.NoticedAlert{has("lina", alert(storage.AlertUsageHigh, storage.AlertEventOpened, "web-01"))}})
	add("alerts taken", message{total: map[string]int{taken: 2}, listed: []storage.NoticedAlert{
		has("lina", alert(storage.AlertUsageHigh, taken, "web-01")), has("", alert(storage.AlertServiceFailed, taken, "web-02"))}})
	add("alert given back", message{total: map[string]int{released: 1}, listed: []storage.NoticedAlert{alert(storage.AlertUsageHigh, released, "web-01")}})
	add("many hosts taken", many(func(_ int, a *storage.NoticedAlert) { *a = has("lina", *a) }, storage.AlertHostOffline, taken))
	add("many hosts given back", many(same, storage.AlertHostOffline, released))
	add("alerts deleted since", message{})

	hosts := []storage.NoticedHost{{ID: "1", Name: "web-01", Online: true, At: ms}, {ID: "2", Name: "web-02", At: ms}, {ID: "3", Name: "web-03", At: ms - 9e5, ChangedAt: ms}}
	add("hosts", message{hosts: hosts, hostsAll: storage.HostCounts{Online: 1, Offline: 2}})
	hosts = nil
	for i := range 12 {
		hosts = append(hosts, storage.NoticedHost{ID: fmt.Sprint(i), Name: fmt.Sprintf("web-%02d", i+1), At: ms, ChangedAt: ms})
	}
	add("many hosts, back by now", message{hosts: hosts, hostsAll: storage.HostCounts{Offline: 12}})
	add("more than were read", message{hosts: hosts, hostsAll: storage.HostCounts{Offline: 6000}})

	add("of two projects", message{
		projects: map[string]*storage.Project{"p": {Name: "Shop"}, "q": {Name: "Lab"}}, total: map[string]int{storage.AlertEventOpened: 1},
		listed: []storage.NoticedAlert{func() storage.NoticedAlert {
			a := alert(storage.AlertUsageHigh, storage.AlertEventOpened, "web-01")
			a.ProjectID = "p"
			return a
		}()},
		hosts: []storage.NoticedHost{{ID: "1", ProjectID: "p", Name: "web-02", At: ms}, {ID: "2", ProjectID: "q", Name: "ci-01", Online: true, At: ms}}, hostsAll: storage.HostCounts{Online: 1, Offline: 1},
	})

	web, alice := &storage.EventHost{ID: "h", Name: "web-01"}, storage.EventActor{Type: "user", Name: "alice"}
	events := map[string][]storage.EventData{
		storage.EventHostPending:  {{Host: web}, {Host: web, Conflict: true}},
		storage.EventHostApproved: {{Host: web, Actor: alice}, {Host: web, Automatic: true}},
		storage.EventBulkTaskEnded: {
			{Actor: alice, Task: &storage.EventTask{Kind: "exec", Result: "partial", Hosts: map[string]int{"succeeded": 3, "failed": 1}}},
			{Actor: alice, Task: &storage.EventTask{Kind: "agent_upgrade", Result: "succeeded", Hosts: map[string]int{"succeeded": 40}}},
		},
		storage.EventTerminalOpened:  {{Actor: alice, Host: web}},
		storage.EventPluginInstalled: {{Actor: alice, Host: web, Plugin: &storage.EventPlugin{ID: "com.platypus.sys-security", Version: "1.4.0"}}},
		storage.EventPluginUpgraded:  {{Actor: alice, Host: web, Plugin: &storage.EventPlugin{ID: "com.platypus.sys-security", Version: "1.4.0", FromVersion: "1.3.2"}}},
		storage.EventEnrollmentTokenCreated: {
			{Actor: alice, Token: &storage.EventToken{ID: "0197a1c3", Type: "enrollment_token"}}, {Actor: alice, Token: &storage.EventToken{ID: "0197a1c4", Type: "install_command"}},
		},
		storage.EventInspectionEnded: {
			{Inspection: &storage.EventInspection{Name: "Baseline", Result: "finished", Hosts: 40, HostsFailed: 2, NewlyFailed: 1, Fixed: 3}},
			{Inspection: &storage.EventInspection{Name: "Baseline", Result: "failed", Hosts: 12, HostsFailed: 2}},
		},
		storage.EventServerDiskLow: {
			{Disk: &storage.EventDisk{Path: "/data", Level: "low", FreeBytes: 3 << 30, TotalBytes: 40 << 30}},
			{Disk: &storage.EventDisk{Path: "/data", Level: "critical", FreeBytes: 180 << 20, TotalBytes: 40 << 30}},
		},
	}
	for _, e := range accountExamples() {
		add("one event, "+e.name, message{events: []storage.ChannelEvent{e.event}})
		events[e.event.Event] = append(events[e.event.Event], e.event.EventData)
	}
	for _, event := range storage.ChannelEvents {
		m := message{}
		for _, data := range events[event] {
			m.events = append(m.events, storage.ChannelEvent{Event: event, At: ms, EventData: data})
		}
		if len(m.events) == 0 {
			t.Fatalf("no example of the event %s", event)
		}
		add("event "+event, m)
	}
	add("weekly summary", message{summary: exampleSummary(now)})
	quiet := storage.WeeklySummary{From: now.Add(-week), To: now, TimeZone: "Asia/Shanghai", Hosts: 18}
	add("weekly summary, nothing to do", message{summary: &quiet})
	over := quiet
	over.Alerts = storage.WeekAlerts{Opened: 1, BySeverity: map[string]int{"high": 1}, MostFrequent: &storage.WeekRule{Name: "My rule", Kind: storage.AlertUsageHigh, Count: 1}}
	add("weekly summary, all alerts over", message{summary: &over})
	add("weekly summary, no hosts", message{summary: &storage.WeeklySummary{From: quiet.From, To: now, TimeZone: "UTC"}})
	add("weekly summary, only its counts", message{summary: exampleSummary(now), brief: true})
	tried := func(name string, server bool, ch storage.AlertChannel, kinds ...string) {
		test := &channelTest{by: Tester{"alice", kinds}, channel: &ch}
		for _, kind := range kinds {
			test.rules = append(test.rules, &storage.AlertRule{Kind: kind, Name: KindOf(kind).Title})
		}
		add(name, message{test: test, server: server})
	}
	tried("test, server", true, storage.AlertChannel{Enabled: true, HostEvents: true, LeastSeverity: "high"})
	tried("test, server, everything", true, storage.AlertChannel{Enabled: true, HostEvents: true, LeastSeverity: "info", Events: storage.ChannelEvents})
	tried("test, server, only the worst", true, storage.AlertChannel{Enabled: true, LeastSeverity: "critical", Events: []string{storage.EventServerDiskLow}})
	tried("test, server, receives nothing", true, storage.AlertChannel{Enabled: true})
	tried("test, project", false, storage.AlertChannel{Enabled: true, HostEvents: true, Events: []string{storage.EventTerminalOpened}, Summary: storage.Schedule{Every: storage.EveryWeek}},
		storage.AlertHostOffline, storage.AlertUsageHigh, storage.AlertServiceFailed, storage.AlertOomKill, storage.AlertDiskFilling)
	tried("test, project, two rules", false, storage.AlertChannel{Enabled: true}, storage.AlertHostOffline, storage.AlertUsageHigh)
	tried("test, project, one rule", false, storage.AlertChannel{Enabled: true}, storage.AlertHostOffline)
	tried("test, project, receives nothing", false, storage.AlertChannel{Enabled: true})
	tried("test, project, off", false, storage.AlertChannel{HostEvents: true})
	return out
}

// Every message says the same in both languages, and says it as in wordsFile.
func TestWordsInBothLanguages(t *testing.T) {
	var b strings.Builder
	for _, e := range bothExamples(t) {
		fmt.Fprintf(&b, "## %s\n", e.name)
		said := map[string]bool{}
		for _, l := range []translate.Language{translate.English, translate.Chinese} {
			m := e.message
			m.language = l
			m.aboutAccount(nil)
			_, label := m.link()
			text := m.text(5_000, plain)
			fmt.Fprintf(&b, "\n%s\n%s\n(%s)\n", m.title(), text, label)
			for _, line := range append(strings.Split(text, "\n"), m.title(), label) {
				if line != "" && said[line] && !strings.HasPrefix(line, m.web) {
					t.Errorf("%s: not translated: %s", e.name, line)
				}
			}
			for _, line := range append(strings.Split(text, "\n"), m.title(), label) {
				said[line] = true
			}
		}
		b.WriteString("\n")
	}
	b.WriteString("## a mail that is late\n")
	for _, l := range []translate.Language{translate.English, translate.Chinese} {
		m := bothExamples(t)[0].message
		m.language = l
		m.late = mailLate.In(l, utc(m.now.Add(-time.Hour)))
		b.WriteString("\n" + m.emailText())
	}
	got := b.String()
	if strings.Contains(got, "%!") {
		t.Error("a format has other values than it gets")
	}
	if *update {
		if err := os.WriteFile(wordsFile, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile(wordsFile); err != nil || string(want) != got {
		t.Errorf("%s is not what is sent (%v): go test ./internal/alerts -run WordsInBoth -update, and read the difference", wordsFile, err)
	}
}
