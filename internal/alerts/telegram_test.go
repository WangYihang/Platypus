package alerts

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

const botToken = "123456789:AAE_secret-secret-secret"

// telegram is a channel to a fake Bot API, which is the receiver.
func (r *receiver) telegram(rules ...*storage.AlertRule) *storage.AlertChannel {
	r.Helper()
	r.answer = `{"ok":true,"result":{}}`
	ch := &storage.AlertChannel{ProjectID: r.host.ProjectID, Name: "tg", Kind: ChannelTelegram, Target: "-100123", Enabled: true}
	r.must(r.db.Alerts().CreateChannel(r.Context(), ch, storage.ChannelSettings{settingBotToken: botToken, settingChatID: "-100123", settingTopicID: "7"}, 10, "u-scale", r.now))
	for _, rule := range rules {
		r.exec(`INSERT INTO alert_rule_channels (rule_id, channel_id) VALUES (?, ?)`, rule.ID, ch.ID)
	}
	return ch
}

func TestChannelKindsHaveTheirHosts(t *testing.T) {
	kinds := slices.DeleteFunc(ChannelKinds(), func(k string) bool { return k == ChannelEmail }) // goes to the mail server
	if hosts := slices.Sorted(maps.Keys(notify.ServiceHosts)); !slices.Equal(hosts, kinds) {
		t.Fatalf("notify.ServiceHosts has %v, the kinds are %v", hosts, ChannelKinds())
	}
}

func TestTelegramMessage(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.telegram(rule)
	// The address of the fake is internal: it is the operator's choice.
	r.sender.client = notify.NewWebhookClient(notify.Allowed{})
	r.raise(rule, "</pre><a href='https://evil.example'>x</a> @everyone")
	got := r.sent(time.Minute)
	if len(got) != 1 || got[0].path != "/bot"+botToken+"/sendMessage" {
		t.Fatalf("%d messages: %+v", len(got), got)
	}
	var m telegramMessage
	r.must(json.Unmarshal(got[0].raw, &m))
	if m.ChatID != "-100123" || m.TopicID != 7 || m.ParseMode != "HTML" || !m.Preview.Disabled {
		t.Fatalf("message %s", got[0].raw)
	}
	head, rest, _ := strings.Cut(m.Text, "<pre>")
	list, link, _ := strings.Cut(rest, "</pre>")
	if !strings.HasPrefix(head, "<b>1 new alert in ") || strings.ContainsAny(list, "<>") || !strings.Contains(list, "&lt;/pre&gt;&lt;a href=") ||
		!strings.HasPrefix(link, "\nhttps://p.example/projects/") {
		t.Fatalf("text %s", m.Text)
	}
	long := message{project: &storage.Project{Name: "p"}, listed: many(maxListed), total: map[string]int{storage.AlertEventOpened: 3000}}.telegram()
	if len(long) > 4096 || !strings.Contains(long, "3000 in all") {
		t.Fatalf("%d bytes, ends %q", len(long), long[len(long)-80:])
	}
}

func TestTelegramRefusals(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := r.telegram()
	for _, c := range []struct {
		status int
		answer string
		want   string
		retry  bool
	}{
		{401, `{"ok":false,"error_code":401,"description":"Unauthorized"}`, "does not know the bot token", false},
		{404, `{"ok":false,"error_code":404,"description":"Not Found"}`, "does not know the bot token", false},
		{400, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`, "check the chat id", false},
		{400, `{"ok":false,"error_code":400,"description":"Bad Request: message thread not found"}`, "no such topic", false},
		{400, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":-100777}}`, "-100777", false},
		{403, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, "may not write", false},
		{400, `{"ok":false,"error_code":400,"description":"Bad Request: secret"}`, "with code 400", false},
		{502, `{"ok":false,"error_code":502,"description":"Bad Gateway"}`, "with code 502", true},
		{200, `secret`, "not that of Telegram", false},
		{500, `secret`, "HTTP 500", true},
		{302, ``, "a redirect", false},
	} {
		r.status, r.answer = c.status, c.answer
		err := r.sender.Test(t.Context(), ch, Tester{})
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") || err.(*notify.SendError).Retry != c.retry {
			t.Errorf("HTTP %d %s: %v, want %q", c.status, c.answer, err, c.want)
		}
	}
	// Nor does an error of the connection have the token in it.
	r.sender.TelegramAPI = "http://127.0.0.1:1"
	if err := r.sender.Test(t.Context(), ch, Tester{}); err == nil || err.Error() != "the receiver refused the connection" {
		t.Errorf("no connection: %v", err)
	}
	r.sender.TelegramAPI = "https://no-such-host.invalid"
	if err := r.sender.Test(t.Context(), ch, Tester{}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("no name: %v", err)
	}
}

// The token goes to the server that is set and to no other.
func TestTelegramFollowsNoRedirect(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := r.telegram()
	asked := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	defer other.Close()
	for _, status := range []int{301, 302, 303, 307, 308} {
		api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			http.Redirect(rw, req, other.URL+req.URL.Path, status)
		}))
		r.sender.TelegramAPI = api.URL
		if err := r.sender.Test(t.Context(), ch, Tester{}); err == nil || !strings.Contains(err.Error(), "redirect") {
			t.Errorf("HTTP %d: %v", status, err)
		}
		api.Close()
	}
	if asked > 0 {
		t.Fatalf("followed %d times", asked)
	}
}

// A receiver that asks for a pause gets it, also from newer messages.
func TestChannelWait(t *testing.T) {
	for _, kind := range []string{ChannelTelegram, ChannelSlack} {
		r := newReceiver(newWorld(t, 1))
		rule := r.rule(storage.AlertFindingNew)
		if kind == ChannelTelegram {
			r.telegram(rule)
			r.answer = `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 600","parameters":{"retry_after":600}}`
		} else {
			r.ch(kind, "", rule)
			r.retryAfter = "600"
		}
		r.status = http.StatusTooManyRequests
		r.raise(rule, "a")
		if got := r.sent(time.Minute); len(got) != 1 {
			t.Fatalf("%s: %d messages", kind, len(got))
		}
		r.status, r.answer = http.StatusOK, `{"ok":true}`
		r.raise(rule, "b")
		if got := r.sent(9 * time.Minute); len(got) != 0 {
			t.Fatalf("%s: sent before the pause was over", kind)
		}
		if got := append(r.sent(time.Minute), r.sent(time.Minute)...); len(got) != 2 {
			t.Fatalf("%s: %d messages after the pause, want both", kind, len(got))
		}
	}
}

func TestTelegramSettings(t *testing.T) {
	w := NewChannels(nil, notify.NewWebhookClient(notify.Allowed{}), "", nil)
	good := func(change storage.ChannelSettings) storage.ChannelSettings {
		s := storage.ChannelSettings{settingBotToken: " " + botToken, settingChatID: "@ops_alerts"}
		maps.Copy(s, change)
		return s
	}
	if target, err := w.CheckNew(t.Context(), ChannelTelegram, good(nil)); err != nil || target != "@ops_alerts" {
		t.Fatalf("%q, %v", target, err)
	}
	for _, bad := range []storage.ChannelSettings{
		{settingBotToken: ""}, {settingBotToken: "123:secret/../x"}, {settingBotToken: botToken + "/getUpdates?"}, {settingChatID: ""},
		{settingChatID: "ops"}, {settingChatID: "0"}, {settingTopicID: "-1"}, {settingURL: "https://8.8.8.8"},
	} {
		if _, err := w.CheckNew(t.Context(), ChannelTelegram, good(bad)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if target, err := w.CheckChange(t.Context(), ChannelTelegram, storage.ChannelSettings{settingTopicID: ""}); err != nil || target != "" {
		t.Fatalf("a topic removed: %q, %v", target, err)
	}
}
