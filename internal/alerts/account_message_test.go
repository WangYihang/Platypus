package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

type accountExample struct {
	name  string
	event storage.ChannelEvent
}

// accountExamples has each message about accounts and rights. The first of an
// event is the one that the web UI shows.
func accountExamples() []accountExample {
	at := time.Date(2026, 12, 22, 5, 12, 6, 0, time.UTC).UnixMilli()
	alice := storage.EventActor{Type: "user", ID: "0197a1b1-22d3-7e4f-8a5b-6c7d8e9f0a1b", Name: "alice"}
	command := storage.EventActor{Type: "system"}
	from := &storage.EventNetwork{Country: "China", Province: "Zhejiang", Provider: "China Telecom", Address: "203.0.113.200"}
	var out []accountExample
	add := func(name, event string, by storage.EventActor, a storage.EventAccount) {
		a.ActivityID = 4182
		out = append(out, accountExample{name, storage.ChannelEvent{ID: "e", Event: event, At: at, EventData: storage.EventData{Actor: by, Account: &a}}})
	}
	add("new administrator", storage.EventNewAdmin, alice, storage.EventAccount{User: "bob"})
	add("new administrator by the command", storage.EventNewAdmin, command, storage.EventAccount{User: "bob"})
	add("a role with rights over the server", storage.EventNewAdmin, alice, storage.EventAccount{User: "bob", Role: "auditor"})
	add("a role in use got rights", storage.EventNewAdmin, alice, storage.EventAccount{Role: "ops", Users: []string{"bob", "lina"}, Count: 12})
	add("second factor removed", storage.EventProtectionRemoved, alice,
		storage.EventAccount{User: "bob", Removed: []string{storage.RemovedSecondFactor}, PasswordAlone: true})
	add("passkeys removed", storage.EventProtectionRemoved, command, storage.EventAccount{User: "bob", Removed: []string{storage.RemovedPasskeys}})
	add("a new password of an administrator", storage.EventProtectionRemoved, alice,
		storage.EventAccount{User: "bob", Removed: []string{storage.RemovedPassword, storage.RemovedPasskeys}, PasswordAlone: true})
	add("a new password by the command", storage.EventProtectionRemoved, command, storage.EventAccount{User: "bob", Removed: []string{storage.RemovedPassword}})
	add("second factor of administrators only", storage.EventProtectionRemoved, alice,
		storage.EventAccount{Removed: []string{storage.RemovedRequirement}, RequiredOf: "administrators"})
	add("second factor of nobody", storage.EventProtectionRemoved, alice,
		storage.EventAccount{Removed: []string{storage.RemovedRequirement}, RequiredOf: "nobody"})
	add("token with wide rights", storage.EventWideToken, alice,
		storage.EventAccount{User: "alice", TokenName: "deploy", TokenEnds: "2027-03-29", Can: []string{storage.CanManage, storage.CanExec}})
	add("token widened", storage.EventWideToken, alice,
		storage.EventAccount{User: "alice", TokenName: "deploy", TokenEnds: "2027-03-29", Changed: true, Can: []string{storage.CanExec}})
	add("new network", storage.EventNewNetwork, alice, storage.EventAccount{User: "alice", Method: "password_and_code", Days: 90, Network: from})
	add("new network that is not known", storage.EventNewNetwork, alice,
		storage.EventAccount{User: "alice", Method: "passkey", Days: 30, Network: &storage.EventNetwork{Address: "2001:db8::7"}})
	add("wrong passwords", storage.EventFailedSignIns, command, storage.EventAccount{User: "bob", Failures: 10, Network: from})
	add("wrong passwords, the last message of the day", storage.EventFailedSignIns, command, storage.EventAccount{User: "bob", Failures: 10, LastToday: true})
	add("wrong codes", storage.EventFailedSignIns, command, storage.EventAccount{User: "bob", Failures: 5, RightPassword: true, Network: from})
	add("right password, no code", storage.EventFailedSignIns, command, storage.EventAccount{User: "bob", Failures: 10, RightPassword: true, NoCode: true, Network: from})
	add("token that changes hosts", storage.EventWideToken, alice,
		storage.EventAccount{User: "alice", TokenName: "deploy", TokenEnds: "2027-03-29", Can: []string{storage.CanChange, storage.CanSecret}})
	add("new secret of a token", storage.EventWideToken, alice,
		storage.EventAccount{User: "alice", TokenName: "deploy", TokenEnds: "2027-03-29", Changed: true, NewSecret: true, Can: []string{storage.CanSecret}})
	add("token for several projects", storage.EventWideToken, alice,
		storage.EventAccount{User: "alice", TokenName: "deploy", TokenEnds: "2027-03-29", Can: []string{storage.CanExec, storage.CanChange, storage.CanSecret},
			InProjects: map[string]int{storage.CanExec: 3, storage.CanChange: 3, storage.CanSecret: 2}})
	for _, change := range []string{storage.ChannelDeleted, storage.ChannelTurnedOff, storage.ChannelNewAddress} {
		add("channel: "+change, storage.EventMessagesOff, alice, storage.EventAccount{Channel: "ops", Change: change})
	}
	add("channel: "+storage.ChannelTellsLess, storage.EventMessagesOff, alice,
		storage.EventAccount{Channel: "ops", Change: storage.ChannelTellsLess, Removed: []string{storage.EventNewAdmin, storage.EventWideToken}})
	return out
}

// One event says what to do, in the words of the design; the address is there
// only where the channel wants it, for every kind.
func TestAccountMessage(t *testing.T) {
	for _, e := range accountExamples() {
		for _, l := range []translate.Language{translate.English, translate.Chinese} {
			for _, with := range []bool{false, true} {
				settings := storage.ChannelSettings{}
				if with {
					settings[SettingAddresses] = "true"
				}
				m := message{server: true, language: l, zone: time.UTC, now: time.UnixMilli(e.event.At).UTC(), root: "https://p.example/projects",
					project: &storage.Project{Name: wholeServer.In(l)}, web: "https://p.example/projects", events: []storage.ChannelEvent{e.event}}
				m.aboutAccount(settings)
				if m.account == nil {
					t.Fatalf("%s: no message of its own", e.name)
				}
				if href, label := m.link(); href != "https://p.example/admin/activity?entry=4182" || label != viewActivity.In(l) {
					t.Errorf("%s: %s %s", e.name, href, label)
				}
				text := m.title() + "\n" + m.text(5_000, plain)
				if strings.Contains(text, "%!") || strings.Contains(text, "\n\n") {
					t.Errorf("%s: %s", e.name, text)
				}
				n := e.event.Account.Network
				if n != nil && strings.Contains(text, n.Address) != with {
					t.Errorf("%s, addresses %v: %s", e.name, with, text)
				}
				if got := m.json().Events[0].Account.Network; n != nil && (got.Address != "") != with {
					t.Errorf("%s, addresses %v: json has %+v", e.name, with, got)
				}
				if n != nil && n.Address == "" {
					t.Fatalf("%s: the event itself was changed", e.name)
				}
				if card := m.account.feishu("x"); (card.Colour == "red") != (e.event.Event == storage.EventNewAdmin || e.event.Event == storage.EventMessagesOff || e.event.Account.RightPassword) {
					t.Errorf("%s is %s", e.name, card.Colour)
				}
			}
		}
	}
}

// Each kind of channel gets the title, what to do and the link, and several
// events are one message.
func TestAccountMessageToEachKind(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	kinds := []string{ChannelJSON, ChannelSlack, ChannelFeishu, ChannelDingTalk, ChannelWeCom}
	for _, kind := range kinds {
		r.tell(r.serverChannel(kind, ""), storage.EventNewAdmin, storage.EventProtectionRemoved)
	}
	other := r.serverChannel(ChannelJSON, "") // is told of nothing
	r.tell(other)
	note := func(tells ...storage.AccountEvent) {
		t.Helper()
		r.must(r.db.Activities().Record(t.Context(), &storage.Activity{
			At: r.now, ActorType: storage.ActorTypeUser, ActorUser: "u-scale", Category: storage.CategoryAuth, Action: "user.update", Outcome: storage.OutcomeSuccess, Tells: tells,
		}))
	}
	admin := storage.AccountEvent{Event: storage.EventNewAdmin, Account: storage.EventAccount{User: "bob"}}
	note(admin)
	got := r.sent(time.Second)
	if len(got) != len(kinds) {
		t.Fatalf("%d messages for %d channels", len(got), len(kinds))
	}
	for _, g := range got {
		for _, want := range []string{"bob is now an administrator", "/admin/activity?entry="} {
			if raw := string(g.raw); !strings.Contains(raw, want) {
				t.Errorf("no %q in %s", want, raw)
			}
		}
	}
	note(admin, storage.AccountEvent{Event: storage.EventProtectionRemoved, Account: storage.EventAccount{User: "lina", Removed: []string{storage.RemovedSecondFactor}}})
	r.now = r.now.Add(time.Hour)
	got = r.sent(time.Second)
	if len(got) != len(kinds) {
		t.Fatalf("%d messages for %d channels", len(got), len(kinds))
	}
	for _, g := range got {
		if raw := string(g.raw); !strings.Contains(raw, "2 events about accounts and rights") {
			t.Errorf("several: %s", raw)
		}
	}
}

// An address is a choice of each channel, of those for programs too.
func TestAccountAddressOnlyWhereChosen(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	for _, kind := range []string{ChannelJSON, ChannelSlack} {
		for on, value := range map[string]string{"with": "true", "without": ""} {
			settings := storage.ChannelSettings{settingURL: r.url}
			if value != "" {
				settings[SettingAddresses] = value
			}
			_, err := (&Channels{}).CheckChange(t.Context(), kind, storage.ChannelSettings{SettingAddresses: value})
			r.must(err)
			ch := &storage.AlertChannel{Name: on, Kind: kind, Target: "h", Enabled: true, Language: translate.English, TimeZone: "UTC", Events: []string{storage.EventNewNetwork}}
			r.must(r.db.Alerts().CreateChannel(t.Context(), ch, settings, 20, "u-scale", r.now))
		}
	}
	r.must(r.db.Activities().Record(t.Context(), &storage.Activity{
		At: r.now, ActorType: storage.ActorTypeUser, ActorUser: "u-scale", Category: storage.CategoryAuth, Action: "user.login", Outcome: storage.OutcomeSuccess,
		Tells: []storage.AccountEvent{{Event: storage.EventNewNetwork, Account: storage.EventAccount{User: "alice", Method: "password", Days: 90, Network: &storage.EventNetwork{Address: "203.0.113.200"}}}},
	}))
	got, with := r.sent(time.Second), 0
	for _, g := range got {
		if strings.Contains(string(g.raw), "203.0.113.200") {
			with++
		}
	}
	if len(got) != 4 || with != 2 {
		t.Errorf("%d messages, %d with the address", len(got), with)
	}
}
