package alerts

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func botText(t *testing.T, raw []byte) string {
	t.Helper()
	var m struct {
		Type string `json:"msgtype"`
		Text struct {
			Content string `json:"content"`
		} `json:"text"`
	}
	if err := json.Unmarshal(raw, &m); err != nil || m.Type != "text" {
		t.Fatalf("message %s: %v", raw, err)
	}
	return m.Text.Content
}

func TestGroupBotMessage(t *testing.T) {
	for kind, start := range map[string]string{ChannelWeCom: "1 new alert in ", ChannelDingTalk: "Platypus: 1 new alert in "} {
		r := newReceiver(newWorld(t, 1))
		r.answer = `{"errcode":"0","errmsg":"ok"}`
		rule := r.rule(storage.AlertFindingNew)
		r.ch(kind, "", rule)
		r.raise(rule, "<@all> **x** @all")
		got := r.sent(time.Minute)
		if len(got) != 1 {
			t.Fatalf("%s: %d messages", kind, len(got))
		}
		text := botText(t, got[0].raw)
		if !strings.HasPrefix(text, start) || strings.Contains(text, "@all") || !strings.Contains(text, "**x**") || !strings.Contains(text, "\nhttps://p.example/projects/") {
			t.Errorf("%s: %s", kind, text)
		}
		if got[0].query.Has("sign") {
			t.Errorf("%s: signed without a key", kind)
		}
	}
}

func TestWeComMessageFits(t *testing.T) {
	alert := func(title string) message {
		return message{
			project: &storage.Project{Name: strings.Repeat("项", 900)}, web: "https://p.example/projects/x",
			listed: []storage.NoticedAlert{{Alert: &storage.Alert{HostID: "h", Title: title}}}, total: map[string]int{storage.AlertEventOpened: 1},
		}
	}
	for name, m := range map[string]message{
		"many": {project: &storage.Project{Name: "p"}, listed: many(maxListed), total: map[string]int{storage.AlertEventOpened: 3000}},
		"long": alert(strings.Repeat("警@", 2000)),
	} {
		text := m.wecom()
		if len(text) > wecomBytes || len(text) < wecomBytes/2 || !strings.HasSuffix(text, "/alerts/list") {
			t.Errorf("%s: %d bytes: %s", name, len(text), text)
		}
		if name == "many" && !strings.Contains(text, "3000 in all") || name == "long" && (!strings.Contains(text, "警@\u200b…") || strings.Contains(text, "more")) {
			t.Errorf("%s does not say what it leaves out: %s", name, text)
		}
	}
}

func TestDingTalkSignature(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.answer = `{"errcode":0}`
	ch := r.ch(ChannelDingTalk, "SECkey")
	r.exec(`UPDATE alert_channels SET name = 'x' WHERE id = ?`, ch.ID)
	r.must(r.sender.Test(t.Context(), ch, Tester{}))
	q := r.got[0].query
	mac := hmac.New(sha256.New, []byte("SECkey"))
	fmt.Fprintf(mac, "%d\nSECkey", r.now.UnixMilli())
	if q.Get("timestamp") != strconv.FormatInt(r.now.UnixMilli(), 10) || q.Get("sign") != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("query %v", q)
	}
	signed := dingtalkURL(storage.ChannelSettings{settingURL: "https://d.example/robot/send?access_token=a%2Bb", settingSigningKey: "k"}, r.now)
	if !strings.Contains(signed, "access_token=a%2Bb&") {
		t.Fatalf("the token changed: %s", signed)
	}
}

func TestGroupBotRefusals(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	chans := map[string]*storage.AlertChannel{ChannelWeCom: r.ch(ChannelWeCom, ""), ChannelDingTalk: r.ch(ChannelDingTalk, "k")}
	for _, c := range []struct {
		kind, answer, want string
		wait               time.Duration
		retry              bool
	}{
		{ChannelWeCom, `{"errcode":93000,"errmsg":"secret"}`, "code 93000: the URL is wrong", 0, false},
		{ChannelWeCom, `{"errcode":45009,"errmsg":"secret"}`, "code 45009: its rate limit", time.Minute, true},
		{ChannelWeCom, `{"errcode":-1}`, "code -1", 0, true},
		{ChannelWeCom, `{"errcode":12345,"errmsg":"secret"}`, "code 12345", 0, false},
		{ChannelWeCom, `{"ok":true}`, "not that of a group bot", 0, false},
		{ChannelWeCom, `secret`, "not that of a group bot", 0, false},
		{ChannelDingTalk, `{"errcode":310000,"errmsg":"keywords not in content"}`, `make "Platypus" one of its keywords`, 0, false},
		{ChannelDingTalk, `{"errcode":"310000","errmsg":"sign not match"}`, "check the signing key", 0, false},
		{ChannelDingTalk, `{"errcode":310000,"errmsg":"invalid timestamp"}`, "clock", 0, false},
		{ChannelDingTalk, `{"errcode":310000,"errmsg":"ip 192.0.2.1 not in whitelist"}`, "IP address of the Platypus server", 0, false},
		{ChannelDingTalk, `{"errcode":310000,"errmsg":"secret"}`, "code 310000: a security setting", 0, false},
		{ChannelDingTalk, `{"errcode":410100,"errmsg":"secret"}`, "code 410100: its rate limit", 10 * time.Minute, true},
		{ChannelDingTalk, `{"errcode":400101,"errmsg":"secret"}`, "code 400101: the URL is wrong", 0, false},
	} {
		r.answer = c.answer
		err := r.sender.Test(t.Context(), chans[c.kind], Tester{})
		failed, _ := err.(*notify.SendError)
		if failed == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") || failed.Wait != c.wait || failed.Retry != c.retry {
			t.Errorf("%s %s: %v, want %q", c.kind, c.answer, err, c.want)
		}
	}
}

// A burst stays within the 20 messages a minute, and each alert is told.
func TestGroupBotBurst(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.answer = `{"errcode":0}`
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelDingTalk, "", rule)
	told, counted := 0, regexp.MustCompile(`(\d+) new alert`)
	for minute := range 4 {
		sent := 0
		for i := range 6 {
			if minute < 2 {
				for n := range 10 {
					r.raise(rule, fmt.Sprintf("finding %d-%d-%d", minute, i, n))
				}
			}
			for _, got := range r.sent(10 * time.Second) {
				sent++
				n, _ := strconv.Atoi(counted.FindStringSubmatch(botText(t, got.raw))[1])
				told += n
			}
		}
		if sent > 20 {
			t.Fatalf("%d messages in a minute", sent)
		}
	}
	if told != 120 {
		t.Fatalf("told %d of 120 alerts", told)
	}
}
