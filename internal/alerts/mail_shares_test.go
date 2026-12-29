package alerts

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/translate"
)

// serverMail is a channel for mails of the server, with events.
func (r *receiver) serverMail(to string, events ...string) *storage.AlertChannel {
	r.Helper()
	settings := storage.ChannelSettings{settingRecipients: to}
	target, err := r.sender.CheckNew(r.Context(), ChannelEmail, settings)
	r.must(err)
	ch := &storage.AlertChannel{Name: "Mail", Kind: ChannelEmail, Target: target, Enabled: true, Language: translate.English, TimeZone: "UTC", Events: events}
	r.must(r.db.Alerts().CreateChannel(r.Context(), ch, settings, 20, "u-scale", r.now))
	return ch
}

func tenAddresses() string {
	out := make([]string, 10)
	for i := range out {
		out[i] = fmt.Sprintf("m%d@evil.example", i)
	}
	return strings.Join(out, ", ")
}

// Neither tests nor other messages, which take no confirmation, use up the mails
// that tell of accounts and rights, and those are no way around the limit.
func TestMailsAboutAccountsAreNotHeldUp(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	r.now = r.now.Truncate(time.Hour).Add(time.Hour)
	_, srv := r.email("project@example.com") // for its mail server
	r.sender.MailsPerHour = 40
	victim := r.serverMail("admin@example.com", storage.EventNewAdmin, storage.EventHostApproved)
	evil := r.serverMail(tenAddresses(), storage.EventHostApproved)
	to := func(who string) (n int) {
		for _, m := range srv.Mails() {
			if slices.ContainsFunc(m.To, func(a string) bool { return strings.Contains(a, who) }) {
				n++
			}
		}
		return n
	}

	tests := 0
	for range 20 {
		if r.sender.Test(t.Context(), evil, Tester{}) == nil {
			tests++
		}
	}
	if tests != 3 {
		t.Errorf("%d tests to 10 addresses went out", tests)
	}
	r.newAdmin("first")
	r.sent(time.Second)
	if to("admin@") != 1 {
		t.Fatalf("after the tests: %d mails", to("admin@"))
	}

	// Others reach the limit, and the channel waits for the hour to end.
	r.must(r.db.Alerts().ReserveMails(t.Context(), storage.Mails{N: 39, Limit: 40}, r.now))
	r.did(storage.Activity{Action: "host.approved"}, nil)
	r.must(r.db.Alerts().HoldChannel(t.Context(), victim.ID, "full", r.now.Truncate(time.Hour).Add(time.Hour), r.now))
	r.newAdmin("second")
	r.sent(time.Second)
	if to("admin@") != 2 {
		t.Fatalf("at the limit: %d mails", to("admin@"))
	}
	r.newAdmin("third") // one an hour
	r.sent(10 * time.Minute)
	if to("admin@") != 2 {
		t.Errorf("%d mails: no limit", to("admin@"))
	}
	if ch, err := r.db.Alerts().Channel(t.Context(), victim.ID); err != nil || !strings.Contains(ch.LastError, "(40, ") {
		t.Errorf("it names another limit: %+v, %v", ch, err)
	}
	r.must(r.db.Alerts().DeleteChannel(t.Context(), victim.ID, &storage.Silence{Change: storage.ChannelDeleted, By: "u-scale"}, r.now))
	r.sent(time.Second)
	mails := srv.Mails()
	if last := mails[len(mails)-1]; to("admin@") != 3 || !strings.Contains(parseMail(t, last.Data).text, "third") {
		t.Errorf("%d mails, and the last message: %s", to("admin@"), last.Data)
	}
}

// Together these messages have as many mails again as the limit.
func TestShareOfAccountMails(t *testing.T) {
	db := storagetest.OpenDB(t)
	repo, now := db.Alerts(), time.Unix(1_800_000_000, 0).Truncate(time.Hour)
	mails := storage.Mails{N: 10, Limit: 300}
	reserve := func(who string) bool { return repo.ReserveAccountMails(t.Context(), who, mails, now) == nil }
	for i := range 60 { // half of them from the count of all
		if !reserve(fmt.Sprint("channel ", i)) {
			t.Errorf("channel %d has none", i)
		}
	}
	if reserve("another") {
		t.Error("without a limit")
	}
	if now = now.Add(time.Hour); !reserve("another") {
		t.Error("none in the next hour")
	}
}

// With a low limit too, whoever makes all the other channels, before or after the
// one of the administrators, cannot use up what that one needs.
func TestManyMailChannelsLeaveEnough(t *testing.T) {
	for _, first := range []bool{true, false} {
		r := newReceiver(newWorldOf(t, 1, 1))
		r.now = r.now.Truncate(time.Hour).Add(time.Hour)
		_, srv := r.email("project@example.com") // for its mail server
		r.sender.MailsPerHour = 40
		if first {
			r.serverMail("admin@example.com", storage.EventNewAdmin)
		}
		for range storage.MostServerChannels - 1 {
			r.serverMail(tenAddresses(), storage.EventNewAdmin)
		}
		if !first {
			r.serverMail("admin@example.com", storage.EventNewAdmin)
		}
		for hour := range 4 {
			r.newAdmin(fmt.Sprint("mallory", hour))
			r.sent(time.Second)
			told := 0
			for _, m := range srv.Mails() {
				if strings.Contains(strings.Join(m.To, " "), "admin@") {
					told++
				}
			}
			if told != hour+1 {
				t.Errorf("made first: %v, hour %d: %d mails", first, hour, told)
			}
			r.now = r.now.Add(time.Hour)
		}
	}
}

// goodbyes makes a channel that sends to path, and moves it so many times.
func (r *receiver) goodbyes(path string, times int) {
	r.Helper()
	ch := &storage.AlertChannel{Name: "Ops", Kind: ChannelJSON, Target: "h", Enabled: true, Language: translate.English, TimeZone: "UTC", Events: []string{storage.EventNewAdmin}}
	r.must(r.db.Alerts().CreateChannel(r.Context(), ch, storage.ChannelSettings{settingURL: r.url + path}, 20, "u-scale", r.now))
	for i := range times {
		r.must(r.db.Alerts().UpdateChannel(r.Context(), ch, storage.ChannelSettings{settingURL: fmt.Sprintf("%s%s-%d", r.url, path, i+1)}, "u-scale", r.now,
			&storage.Silence{Change: storage.ChannelNewAddress, By: "u-scale"}))
	}
}

func pathsOf(sent []request) (out []string) {
	for _, m := range sent {
		out = append(out, m.path)
	}
	slices.Sort(out)
	return out
}

// Addresses that never answer hold up no new last message, and of each channel
// the first address is told first.
func TestManyGoodbyes(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	r.sender.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	r.status = http.StatusBadGateway
	for i := range 6 {
		r.goodbyes(fmt.Sprintf("/evil%d", i), 3)
	}
	if got := pathsOf(r.sent(time.Second)); !slices.Equal(got, []string{"/ch/evil0", "/ch/evil1", "/ch/evil2", "/ch/evil3"}) {
		t.Errorf("first %v", got)
	}
	for range 5 {
		r.sent(time.Second)
	}
	r.now = r.now.Add(time.Hour) // all are due again
	r.goodbyes("/victim", 1)
	if got := pathsOf(r.sent(0)); len(got) != goodbyesAtOnce || !slices.Contains(got, "/ch/victim") {
		t.Errorf("then %v", got)
	}
}

// Last messages to addresses that do not answer never take the place of the
// channels: those are sent to first.
func TestChannelsGoBeforeGoodbyes(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	for i := range 6 {
		r.goodbyes(fmt.Sprintf("/evil%d", i), 1)
	}
	for range sendAtOnce - 6 { // the six that moved are channels too
		r.tell(r.serverChannel(ChannelJSON, ""), storage.EventNewAdmin)
	}
	r.newAdmin("mallory")
	var mu sync.Mutex
	var first []string
	all := make(chan struct{})
	r.arrives = func(path string) { // none is answered before all that go at once are here
		mu.Lock()
		if first = append(first, path); len(first) == sendAtOnce {
			close(all)
		}
		mu.Unlock()
		<-all
	}
	if n := len(r.sent(time.Second)); n != sendAtOnce+goodbyesAtOnce {
		t.Errorf("%d messages", n)
	}
	for _, path := range first[:sendAtOnce] {
		if strings.Contains(path, "evil") && !strings.HasSuffix(path, "-1") {
			t.Fatalf("a last message was among the first: %v", first)
		}
	}
}

// More changes than last messages are refused. A channel can still be deleted,
// and says so.
func TestGoodbyesOfAnHour(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	r.goodbyes("/ops", 5)
	page, _, err := r.db.Alerts().ChannelsPage(t.Context(), "", storage.PageOpts{Limit: 5})
	r.must(err)
	ch := page[0]
	left := func() int { return r.count(`SELECT COUNT(*) FROM server_state WHERE key LIKE 'goodbye:%'`) }
	move := func() error {
		return r.db.Alerts().UpdateChannel(t.Context(), ch, storage.ChannelSettings{settingURL: r.url + "/next"}, "u-scale", r.now, &storage.Silence{Change: storage.ChannelNewAddress, By: "u-scale"})
	}
	if limit, ok := errors.AsType[*storage.GoodbyeLimitError](move()); !ok || !limit.Until.After(r.now) || left() != 5 {
		t.Fatalf("the sixth: %v, %d last messages", limit, left())
	}
	if settings, err := r.db.Alerts().ChannelSettings(t.Context(), ch.ID); err != nil || settings[settingURL] != r.url+"/ops-5" {
		t.Errorf("it was changed: %v, %v", settings, err)
	}
	r.now = r.now.Add(time.Hour)
	r.must(move())
	for range 4 {
		r.must(move())
	}
	r.must(r.db.Alerts().DeleteChannel(t.Context(), ch.ID, &storage.Silence{Change: storage.ChannelDeleted, By: "u-scale"}, r.now))
	if left() != 11 {
		t.Errorf("%d last messages after it was deleted", left())
	}
}
