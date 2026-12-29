package alerts

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// testOf is what a test of ch says in a language, and where its button leads.
func (r *receiver) testOf(ch *storage.AlertChannel, l translate.Language, by Tester) (text, href string) {
	r.Helper()
	ch.Language = l
	rules, err := r.db.Alerts().ChannelRules(r.Context(), ch.ID)
	r.must(err)
	m := message{test: &channelTest{by, ch, rules}, channel: ch.Name, language: l}
	r.must(r.sender.place(r.Context(), ch, &m))
	href, _ = m.link()
	return m.text(5_000, plain), href
}

func TestTestOfServerChannel(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := r.serverChannel(ChannelSlack, "high")
	r.tell(ch)
	r.rule(storage.AlertSSHKeyAdded) // is of a project, and no matter here
	for l, want := range map[translate.Language]string{
		translate.English: "Sent by admin. This channel receives: hosts going online and offline, alerts of high severity or worse.",
		translate.Chinese: "由 admin 发送。这个渠道会接收：主机上线和离线、严重程度“高”及以上的告警。",
	} {
		if text, href := r.testOf(ch, l, Tester{Name: "admin"}); text != want || href != "https://p.example/admin/channels" {
			t.Errorf("%s (%s), want %s", text, href, want)
		}
	}
}

func TestTestOfProjectChannel(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	project, err := r.db.Projects().GetByID(t.Context(), r.host.ProjectID)
	r.must(err)
	key, usage, off := r.rule(storage.AlertSSHKeyAdded), r.rule(storage.AlertUsageHigh), r.rule(storage.AlertOomKill)
	usage.Name = strings.Repeat("磁", 100)
	ch := r.ch(ChannelSlack, "", key, usage, off)
	off.Enabled = false
	r.must(r.db.Alerts().UpdateRule(t.Context(), off, nil, "u-scale", r.now))
	all := Tester{Kinds: []string{storage.AlertSSHKeyAdded, storage.AlertUsageHigh, storage.AlertOomKill}}
	cut := strings.Repeat("磁", ruleInTest-1) + "…"
	for what, c := range map[string]struct {
		l    translate.Language
		by   Tester
		want string
	}{
		"english":       {translate.English, all, "This channel of the project “" + project.Name + "” receives: alerts of the rules “New SSH key”, “" + cut + "”."},
		"chinese":       {translate.Chinese, all, "项目“" + project.Name + "”的这个渠道会接收：规则“新的 SSH 密钥”“" + cut + "”的告警。"},
		"not all rules": {translate.English, Tester{Kinds: all.Kinds[:1]}, "This channel of the project “" + project.Name + "” receives: alerts of the rules “New SSH key” and 1 more."},
		"no rules":      {translate.Chinese, Tester{}, "项目“" + project.Name + "”的这个渠道会接收：2 条规则的告警。"},
	} {
		if text, href := r.testOf(ch, c.l, c.by); text != c.want || href != "https://p.example/projects/"+project.Slug+"/alerts/channels" {
			t.Errorf("%s: %s (%s), want %s", what, text, href, c.want)
		}
	}
}

// What users named is no markup in any kind of channel, and all of the text
// arrives however long the names are.
func TestTestWithBadNames(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	name := func(s string) string { return "<b>@all</b> " + strings.Repeat(s, 88) }
	r.exec(`UPDATE projects SET name = ?`, name("项"))
	rules := []*storage.AlertRule{r.rule(storage.AlertSSHKeyAdded), r.rule(storage.AlertUsageHigh), r.rule(storage.AlertOomKill), r.rule(storage.AlertHostOffline)}
	by := Tester{Name: "admin"}
	for _, rule := range rules {
		rule.Name, rule.Enabled = name("😀"), true
		by.Kinds = append(by.Kinds, rule.Kind)
	}
	for _, kind := range ChannelKinds() {
		if kind == ChannelEmail {
			continue
		}
		r.answer = `{"errcode":0,"errmsg":"ok"}`
		if kind == ChannelFeishu {
			r.answer = ""
		}
		ch := r.ch(kind, "", rules...)
		if kind == ChannelTelegram {
			ch = r.telegram()
			for _, rule := range rules {
				r.must(r.db.Alerts().UpdateRule(t.Context(), rule, &[]string{ch.ID}, "u-scale", r.now))
			}
		}
		ch.Name, ch.Language, ch.HostEvents, ch.Events, ch.Summary.Every = name("渠"), translate.Chinese, true, storage.ChannelEvents, storage.EveryWeek
		r.must(r.sender.Test(t.Context(), ch, by))
		got := r.got[len(r.got)-1]
		raw := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&", `\u200b`, "\u200b").Replace(string(got.raw))
		if kind == ChannelJSON {
			if b := got.body; b.Event != "test" || !strings.HasSuffix(b.URL, "/alerts/channels") || strings.Contains(raw, "rule") || b.Alerts == nil {
				t.Errorf("json: %s", raw)
			}
			continue
		}
		if !strings.Contains(raw, "等 4 条规则的告警。") || !strings.Contains(raw, "/alerts/channels") {
			t.Errorf("%s does not say all: %s", kind, raw)
		}
		bad := map[string]string{ChannelSlack: "<b>", ChannelTelegram: "&lt;b&gt;@all&lt;/b&gt;", ChannelDiscord: "\\<b\\>@all", ChannelWeCom: "@all", ChannelDingTalk: "@all"}[kind]
		if kind == ChannelTelegram {
			if !strings.Contains(raw, bad) || strings.Contains(raw, "<b>@all") {
				t.Errorf("%s: %s", kind, raw)
			}
		} else if bad != "" && strings.Contains(raw, bad) {
			t.Errorf("%s has %s: %s", kind, bad, raw)
		}
	}
}

func TestTestByMail(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertSSHKeyAdded)
	rule.Name = "<i>Keys</i>"
	ch, srv := r.email("a@example.com", rule)
	r.must(r.sender.Test(t.Context(), ch, Tester{"admin", []string{rule.Kind}}))
	got := parseMail(t, srv.Mails()[0].Data)
	for _, want := range []string{"Sent by admin. This channel of the project", "alerts of the rule “<i>Keys</i>”.", "Open channel settings: https://p.example/projects/"} {
		if !strings.Contains(got.text, want) {
			t.Errorf("the text has not %q: %s", want, got.text)
		}
	}
	for _, want := range []string{"“&lt;i&gt;Keys&lt;/i&gt;”", `/alerts/channels"`, ">Open channel settings</a>"} {
		if !strings.Contains(got.html, want) {
			t.Errorf("the page has not %q: %s", want, got.html)
		}
	}
}
