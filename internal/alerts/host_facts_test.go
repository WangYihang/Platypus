package alerts

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// knownHost has something in every table that a message reads, as of the
// world's time.
func (r *receiver) knownHost(id string) {
	r.Helper()
	ctx, project, now := r.Context(), r.host.ProjectID, r.now
	agent := "agent-of-it"
	r.exec(`UPDATE hosts SET agent_id = ?, platform = 'ubuntu', platform_version = '24.04', kernel_version = '6.8.0-49', boot_time_unix = ?, num_cpu = 4, mem_total_bytes = ?, public_ipv4 = '198.51.100.7' WHERE id = ?`,
		agent, now.Add(-72*time.Hour).Unix(), int64(8<<30), id)
	value := func(v float64) *storage.UsageValue { return &storage.UsageValue{Avg: v, Max: v} }
	u := storage.UsageRow{HostID: id, HostUsage: storage.HostUsage{At: now, Disks: map[string]float64{"/var": 100, "/": 40}}}
	u.Values[storage.UsageCPU], u.Values[storage.UsageMemory], u.Values[storage.UsageLoad] = value(23), value(97), value(1.8)
	r.must(r.db.HostUsage().Insert(ctx, storage.UsageMinutes, []storage.UsageRow{u}))
	r.must(r.db.OomKills().Insert(ctx, []storage.OomKill{{HostID: id, ID: "boot:1", At: now.Add(-time.Minute), Received: now, Process: "java"}}))
	r.must(r.db.HostAnnotations().SetTag(ctx, id, project, "env", "prod", "u-scale", now.Unix()))
	r.must(r.db.HostAnnotations().SetNote(ctx, id, project, "Ask lina first", "u-scale", now.Unix()))
	r.must(r.db.Activities().Record(ctx, &storage.Activity{
		At: now.Add(-5 * time.Minute), ProjectID: &project, ActorType: storage.ActorTypeUser, ActorUser: "u-scale", Category: storage.CategorySession,
		Action: "shell.open", TargetType: "agent", TargetID: agent, Outcome: storage.OutcomeSuccess,
	}))
	r.must(r.db.Containers().Save(ctx, &storage.HostSnapshot{HostID: id, ProjectID: project, CollectedAtUnix: now.Unix(), Payload: []byte("{}")},
		[]*storage.Container{{Runtime: "docker", ID: "1", Name: "web", State: "running"}, {Runtime: "docker", ID: "2", Name: "old", State: "exited"}}, nil, nil))
}

func TestHostMessageHasWhatIsKnown(t *testing.T) {
	r, json, ids := hostWorld(t, 1)
	r.must(r.db.Alerts().DeleteChannel(t.Context(), json.ID, nil, r.now))
	r.answer = `{"code":0}`
	ch := r.ch(ChannelFeishu, "")
	ch.HostEvents, ch.Language, ch.TimeZone = true, translate.Chinese, "Asia/Shanghai"
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, everySwitch, "u-scale", r.now, nil))
	r.knownHost(ids[0])

	want := func(what string, got []request, parts ...string) {
		t.Helper()
		if len(got) != 1 {
			t.Fatalf("%s: %d messages", what, len(got))
		}
		for _, part := range parts {
			if !strings.Contains(string(got[0].raw), part) {
				t.Errorf("%s: no %q in %s", what, part, got[0].raw)
			}
		}
	}
	want("offline", r.after(2*time.Minute), " 离线", "UTC+8", "磁盘 /var 已满", "97%", "1 个进程因内存不足", "负载 1.8 / 4 核", "env=prod", "1 个运行中", "打开了终端", "内核 6.8.0-49", "3 天", "198.51.100.7", "Ask lina first")

	r.exec(`UPDATE hosts SET kernel_version = '6.8.0-51', boot_time_unix = ?, public_ipv4 = '198.51.100.23' WHERE id = ?`, r.now.Unix(), ids[0])
	want("online", r.after(3*time.Minute, ids...), " 恢复在线", "离线 5 分钟", "主机已重启", "6.8.0-49 → 6.8.0-51", "198.51.100.7 → 198.51.100.23", "打开了终端")
}

// A host whose boot time was not known before was not restarted for all we know,
// as every Linux host after the upgrade to 2.12.0.
func TestHostMessageFirstBootTime(t *testing.T) {
	r, ch, ids := hostWorld(t, 1)
	r.knownHost(ids[0])
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, storage.ChannelSettings{SettingHostDetails: "true"}, "u-scale", r.now, nil))
	r.exec(`UPDATE hosts SET boot_time_unix = NULL WHERE id = ?`, ids[0])
	r.after(2 * time.Minute)
	r.exec(`UPDATE hosts SET boot_time_unix = ? WHERE id = ?`, r.now.Unix(), ids[0])
	got := r.after(3*time.Minute, ids...)
	if len(got) != 1 || got[0].body.Hosts[0].Details == nil || got[0].body.Hosts[0].Details.RestartedAt != nil {
		t.Fatalf("online: %v", raws(got))
	}
}

// The channels of one event have the same facts, and one that cannot be
// read in time only leaves a message shorter.
func TestHostFactsOnceAndInTime(t *testing.T) {
	r, _, ids := hostWorld(t, 1)
	r.knownHost(ids[0])
	h := storage.NoticedHost{ID: ids[0], Name: "web", At: r.now.UnixMilli()}
	first := r.sender.facts(t.Context(), h)
	if first == nil || first.usage == nil || r.sender.facts(t.Context(), h) != first {
		t.Fatalf("not read once: %+v", first)
	}
	r.now = r.now.Add(factsKept)
	if again := r.sender.facts(t.Context(), h); again == nil || again == first {
		t.Fatal("kept for ever")
	}
	late, cancel := context.WithCancel(t.Context())
	cancel()
	h.At++
	r.sender.logger = slog.New(slog.DiscardHandler)
	if r.sender.facts(late, h) != nil || r.sender.facts(t.Context(), h) == nil {
		t.Fatal("a host that could not be read is to be tried again")
	}
}

// What a host sends is one line of text in every kind of message.
func TestHostCannotForgeAMessage(t *testing.T) {
	now, f, _ := exampleFacts()
	const evil = "x\n\n<at id=all></at>**b**[l](https://evil.example)</pre>@all\u202e`"
	f.Name, f.note, f.tags = evil, evil, []storage.HostTag{{Key: evil, Value: evil}}
	f.host.KernelVersion, f.host.ProductName, f.usage.disks = evil, evil, map[string]float64{evil: 99}
	f.services[0].Name, f.steps[0].Username = evil, evil
	honest := aboutMessage(translate.English, now, everySwitch, func() *hostFacts { _, f, _ := exampleFacts(); return f }())
	m := aboutMessage(translate.English, now, everySwitch, f)
	if got, want := strings.Count(m.text(1<<20, plain), "\n"), strings.Count(honest.text(1<<20, plain), "\n"); got != want {
		t.Errorf("%d lines instead of %d:\n%s", got, want, m.text(1<<20, plain))
	}
	card := strings.Join(m.aboutFeishu().Sections, "\n")
	if strings.Contains(card, "<at") || strings.Contains(card, "[l]") || strings.Contains(card, "**b") || strings.Contains(card, "://") {
		t.Errorf("Feishu: %s", card)
	}
	markdown := map[string]string{"DingTalk": m.dingtalk(m.hostsAbout)}
	for _, b := range m.aboutSlack() {
		if text, ok := b["text"].(map[string]any); ok && text["verbatim"] == true { // then only <…> is a link
			markdown["Slack"] += strings.ReplaceAll(text["text"].(string), "://", "")
		}
	}
	for _, e := range m.aboutDiscord() {
		markdown["Discord"] = e.Title + e.Description
		for _, f := range e.Fields {
			markdown["Discord"] += f.Name + f.Value
		}
	}
	for service, text := range markdown {
		if text == "" || strings.Contains(text, "://evil") || strings.Contains(text, "@all") || strings.Contains(text, "**b**") || service != "Discord" && strings.Contains(text, "<at") {
			t.Errorf("%s: %s", service, text)
		}
	}
	if raw, err := json.Marshal(m.aboutWeCom()); err != nil || strings.Contains(string(raw), "@all") {
		t.Errorf("WeCom: %v %s", err, raw)
	}
	// Telegram makes no links in <pre>.
	head, rest, _ := strings.Cut(m.aboutTelegram(), "<pre>")
	bars, tail, _ := strings.Cut(rest, "</pre>")
	if text := head + tail; strings.Contains(text+bars, "<at") || strings.Contains(text, "@all") || strings.Contains(text, "://") || strings.Contains(tail, "</pre>") {
		t.Errorf("Telegram: %s", m.aboutTelegram())
	}
	if page, err := m.emailHTML(); err != nil || strings.Contains(page, "<at") {
		t.Errorf("mail: %v %s", err, page)
	}
}

// Without room the least important goes first; what is bad stays.
func TestHostMessageFits(t *testing.T) {
	now, f, _ := exampleFacts()
	m := aboutMessage(translate.English, now, nil, f)
	short := m.text(500, plain)
	if len(short) > 500 || strings.Contains(short, "System: ") || !strings.Contains(short, "Disk /var is full") || !strings.Contains(short, "opened") {
		t.Errorf("%d bytes: %s", len(short), short)
	}
}

// Telegram may refuse a button that leads to a private address.
func TestTelegramWithoutButtons(t *testing.T) {
	var got []telegramMessage
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		var m telegramMessage
		_ = json.NewDecoder(req.Body).Decode(&m)
		if got = append(got, m); m.Buttons != nil {
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = rw.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: BUTTON_URL_INVALID"}`))
			return
		}
		_, _ = rw.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	now, f, _ := exampleFacts()
	w := NewChannels(nil, notify.NewWebhookClient(notify.Allowed{}), "", nil)
	w.TelegramAPI = srv.URL
	err := sendTelegram(t.Context(), w, storage.ChannelSettings{settingBotToken: botToken, settingChatID: "1"}, aboutMessage(translate.English, now, nil, f))
	if err != nil || len(got) != 2 || !strings.HasSuffix(got[1].Text, "/hosts/h1") {
		t.Fatalf("%v, %+v", err, got)
	}
}

// A webhook has the same as numbers, with the same switches.
func TestHostFactsInJSON(t *testing.T) {
	r, ch, ids := hostWorld(t, 1)
	r.knownHost(ids[0])
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, storage.ChannelSettings{SettingHostDetails: "true"}, "u-scale", r.now, nil))
	got := r.after(2 * time.Minute)
	if len(got) != 1 || got[0].body.Hosts[0].Details == nil {
		t.Fatalf("%v", raws(got))
	}
	d := got[0].body.Hosts[0].Details
	if d.HostFacts == nil || d.Usage == nil || d.Usage.Disks["/var"] != 100 || d.OOMKills != 1 || d.Containers == nil || d.Containers.Running != 1 ||
		len(d.Before) != 1 || d.Before[0].Kind != storage.WorkTerminal || d.Before[0].User != "" || d.Note != "" {
		t.Fatalf("offline: %s", got[0].raw)
	}
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, everySwitchOfJSON, "u-scale", r.now, nil))
	r.exec(`UPDATE hosts SET kernel_version = '6.8.0-51', boot_time_unix = ? WHERE id = ?`, r.now.Unix(), ids[0])
	got = r.after(3*time.Minute, ids...)
	d = got[0].body.Hosts[0].Details
	if d.OfflineFrom == nil || d.RestartedAt == nil || len(d.Changes) != 1 || d.Changes[0] != (JSONChange{"kernel_version", "6.8.0-49", "6.8.0-51"}) ||
		d.Before[0].User == "" || d.Note != "Ask lina first" {
		t.Fatalf("online: %s", got[0].raw)
	}
}

var everySwitchOfJSON = storage.ChannelSettings{SettingPeople: "true", SettingNote: "true"}
