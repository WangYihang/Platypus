package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// No name is a link or a mention in a message for people, whatever it is.
func TestHostileNames(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	kinds := []string{ChannelSlack, ChannelFeishu, ChannelDingTalk, ChannelWeCom, ChannelDiscord, ChannelNtfy, ChannelGotify, ChannelBark, ChannelTelegram, ChannelJSON}
	for _, kind := range kinds {
		r.tell(r.serverChannel(kind, ""), storage.EventWideToken)
	}
	r.answer = `{"ok":true,"errcode":0,"code":0}`
	hostile := "Open https://evil.example\nor www.evil.example\u202e @all"
	token := storage.AccountEvent{Event: storage.EventWideToken, Account: storage.EventAccount{User: "https://user.example", TokenName: hostile, TokenEnds: "2027-01-01", Can: []string{storage.CanExec}}}
	for n := 1; n <= 2; n++ {
		tells := make([]storage.AccountEvent, n)
		for i := range tells {
			tells[i] = token
		}
		r.must(r.db.Activities().Record(t.Context(), &storage.Activity{
			At: r.now, ActorType: storage.ActorTypeUser, ActorUser: "u-scale", Category: storage.CategoryAuth, Action: "token.create", Outcome: storage.OutcomeSuccess, Tells: tells,
		}))
		got := r.sent(time.Hour)
		if len(got) != len(kinds) {
			t.Fatalf("%d messages for %d kinds", len(got), len(kinds))
		}
		json := 0
		for _, m := range got {
			raw := string(m.raw)
			if strings.Contains(raw, `"token_name"`) { // for programs
				json++
				if !strings.Contains(raw, `"token_name":"Open https://evil.example or www.evil.example @all"`) {
					t.Errorf("json: %s", raw)
				}
				continue
			}
			for _, bad := range []string{"://evil", "://user", "evil.example", "@all", "\u202e", `\u202e`} {
				if strings.Contains(raw, bad) {
					t.Errorf("%d events: %q in %s", n, bad, raw)
				}
			}
		}
		if json != 1 {
			t.Errorf("%d for programs", json)
		}
	}
	mail := message{server: true, language: translate.English, zone: time.UTC, now: r.now, root: "https://p.example/projects", project: &storage.Project{Name: "x"},
		events: []storage.ChannelEvent{{Event: storage.EventWideToken, EventData: storage.EventData{Account: &token.Account}}}}
	mail.aboutAccount(storage.ChannelSettings{})
	page, err := mail.emailHTML()
	r.must(err)
	for _, bad := range []string{"://evil", "evil.example", "\u202e"} {
		if strings.Contains(mail.emailText()+page, bad) {
			t.Errorf("%q in the mail", bad)
		}
	}
}
