package alerts

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestPushRequests(t *testing.T) {
	for kind, want := range map[string]struct {
		path, header, secret string
		link                 func(map[string]any) any
		text                 string
	}{
		ChannelNtfy: {"/ch/", "", "", func(m map[string]any) any { return m["click"] }, "message"},
		ChannelGotify: {"/ch/message", "X-Gotify-Key", "x-token", func(m map[string]any) any {
			return m["extras"].(map[string]any)["client::notification"].(map[string]any)["click"].(map[string]any)["url"]
		}, "message"},
		ChannelBark: {"/ch/push", "", "", func(m map[string]any) any { return m["url"] }, "body"},
	} {
		r := newReceiver(newWorld(t, 1))
		rule := r.rule(storage.AlertFindingNew)
		r.ch(kind, "", rule)
		r.raise(rule, "[x](https://evil.example)")
		got := r.sent(time.Minute)
		if len(got) != 1 || got[0].path != want.path || got[0].header.Get(want.header) != want.secret {
			t.Fatalf("%s: %+v", kind, got)
		}
		var m map[string]any
		r.must(json.Unmarshal(got[0].raw, &m))
		if link, _ := want.link(m).(string); !strings.HasPrefix(link, "https://p.example/projects/") || !strings.HasSuffix(link, "/alerts/list") {
			t.Errorf("%s: link %q in %s", kind, link, got[0].raw)
		}
		if text, _ := m[want.text].(string); !strings.Contains(text, "[x](https://evil.example)") || !strings.HasPrefix(m["title"].(string), "1 new alert") {
			t.Errorf("%s: %s", kind, got[0].raw)
		}
		if kind == ChannelNtfy && m["topic"] != "x-topic" || kind == ChannelBark && m["device_key"] != "x-device_key" {
			t.Errorf("%s: %s", kind, got[0].raw)
		}
	}
}

func TestNtfyToken(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := &storage.AlertChannel{ProjectID: r.host.ProjectID, Name: "n", Kind: ChannelNtfy, Target: "h", Enabled: true}
	r.must(r.db.Alerts().CreateChannel(t.Context(), ch, storage.ChannelSettings{settingURL: r.url, settingTopic: "t", settingToken: "tk_x"}, 10, "u-scale", r.now))
	r.must(r.sender.Test(t.Context(), ch, Tester{}))
	if got := r.got[0].header.Get("Authorization"); got != "Bearer tk_x" {
		t.Fatalf("header %q", got)
	}
}

func TestPushPriority(t *testing.T) {
	msg := func(event string, severities ...string) message {
		m := message{}
		for _, s := range severities {
			m.listed = append(m.listed, storage.NoticedAlert{Event: event, Alert: &storage.Alert{Severity: s}})
		}
		return m
	}
	opened := storage.AlertEventOpened
	for name, c := range map[string]struct {
		m            message
		ntfy, gotify int
		bark         string
	}{
		"critical": {msg(opened, "critical", "low"), 5, 10, "critical"},
		"high":     {msg(opened, "high"), 4, 8, "timeSensitive"},
		"medium":   {msg(opened, "medium"), 3, 5, "active"},
		"low":      {msg(opened, "low"), 2, 2, "passive"},
		"over":     {msg(storage.AlertEventResolved, "critical"), 2, 2, "passive"},
		"taken":    {msg(storage.AlertEventTaken, "critical"), 2, 2, "passive"},
		"free":     {msg(storage.AlertEventReleased, "critical"), 5, 10, "critical"},
		"offline":  {message{hostsAll: storage.HostCounts{Offline: 1}}, 3, 5, "active"},
		"online":   {message{hostsAll: storage.HostCounts{Online: 1}}, 2, 2, "passive"},
		"test":     {message{test: &channelTest{}}, 3, 5, "active"},
	} {
		if n, g, b := ntfyPriority.of(c.m), gotifyPriority.of(c.m), barkLevel.of(c.m); n != c.ntfy || g != c.gotify || b != c.bark {
			t.Errorf("%s: %d, %d, %s", name, n, g, b)
		}
	}
}

func TestPushRefusals(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.answer = `{"code":1,"error":"secret"}`
	for _, c := range []struct {
		kind   string
		status int
		want   string
		retry  bool
	}{
		{ChannelNtfy, http.StatusForbidden, "HTTP 403: it refused the token, or wants one", false},
		{ChannelGotify, http.StatusUnauthorized, "HTTP 401: it refused the token", false},
		{ChannelBark, http.StatusBadRequest, "HTTP 400: check the device key", false},
		{ChannelNtfy, http.StatusTooManyRequests, "HTTP 429", true},
		{ChannelDiscord, http.StatusNotFound, "HTTP 404", false},
	} {
		r.status = c.status
		err := r.sender.Test(t.Context(), r.ch(c.kind, ""), Tester{})
		failed, _ := err.(*notify.SendError)
		if failed == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") || failed.Retry != c.retry {
			t.Errorf("%s: %v, want %q", c.kind, err, c.want)
		}
	}
}

func TestPushSettings(t *testing.T) {
	w := NewChannels(nil, notify.NewWebhookClient(notify.Allowed{}), "", nil)
	const public = "https://8.8.8.8"
	for i, c := range []struct {
		kind     string
		settings storage.ChannelSettings
		ok       bool
	}{
		{ChannelNtfy, storage.ChannelSettings{settingURL: public + "/", settingTopic: "ops_1-a"}, true},
		{ChannelNtfy, storage.ChannelSettings{settingURL: public + "/ops", settingTopic: "ops"}, false},
		{ChannelNtfy, storage.ChannelSettings{settingURL: public, settingTopic: "a/b"}, false},
		{ChannelNtfy, storage.ChannelSettings{settingURL: public}, false},
		{ChannelNtfy, storage.ChannelSettings{settingURL: public, settingTopic: "a", settingToken: "x\r\ny: z"}, false},
		{ChannelNtfy, storage.ChannelSettings{settingURL: "https://10.0.0.1", settingTopic: "a"}, false},
		{ChannelGotify, storage.ChannelSettings{settingURL: public + "/gotify", settingToken: "A.b"}, true},
		{ChannelGotify, storage.ChannelSettings{settingURL: public}, false},
		{ChannelBark, storage.ChannelSettings{settingURL: public, settingDeviceKey: "abc"}, true},
		{ChannelBark, storage.ChannelSettings{settingURL: public, settingDeviceKey: "a b"}, false},
	} {
		if target, err := w.CheckNew(t.Context(), c.kind, c.settings); (err == nil) != c.ok || c.ok && target != "8.8.8.8" {
			t.Errorf("%d %s: %q, %v", i, c.kind, target, err)
		}
	}
}

func TestDiscordMessage(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelDiscord, "", rule)
	r.raise(rule, "```\n@everyone [x](https://evil.example)")
	var m struct {
		Content string `json:"content"`
		Allowed struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	r.must(json.Unmarshal(r.sent(time.Minute)[0].raw, &m))
	if strings.Count(m.Content, "```") != 2 || m.Allowed.Parse == nil || len(m.Allowed.Parse) != 0 || !strings.Contains(m.Content, "\n```\nhttps://p.example/projects/") {
		t.Fatalf("%+v", m)
	}
	if block := strings.Split(m.Content, "```")[1]; !strings.Contains(block, "[x](https://evil.example)") {
		t.Fatalf("the name is not in the block: %s", m.Content)
	}
	long := message{project: &storage.Project{Name: strings.Repeat("*", 400)}, listed: many(maxListed), total: map[string]int{storage.AlertEventOpened: 3000}}.discord()
	if len(long) > discordChars || !strings.Contains(long, "3000 in all") || strings.Count(long, "```") != 2 {
		t.Fatalf("%d bytes: %s", len(long), long)
	}
	for raw, want := range map[string]string{
		"https://discord.com/api/webhooks/1/t":                   "https://discord.com/api/webhooks/1/t",
		"https://discord.com/api/webhooks/1/t/slack?thread_id=5": "https://discord.com/api/webhooks/1/t?thread_id=5",
	} {
		if got := discordURL(raw); got != want {
			t.Errorf("%s became %s", raw, got)
		}
	}
}
