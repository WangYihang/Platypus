package alerts

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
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
	mails := storage.Mails{N: 10, Limit: 40}
	reserve := func(who string) bool { return repo.ReserveAccountMails(t.Context(), who, mails, now) == nil }
	for i := range 8 { // four of them from the count of all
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

// Addresses that never answer hold up neither the channels nor a new last
// message, and many changes of the address leave the first ones.
func TestManyGoodbyes(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	r.sender.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	r.status = http.StatusBadGateway
	bye := func(path string, times int) {
		ch := &storage.AlertChannel{Name: "Ops", Kind: ChannelJSON, Target: "h", Enabled: true, Language: translate.English, TimeZone: "UTC", Events: []string{storage.EventNewAdmin}}
		r.must(r.db.Alerts().CreateChannel(t.Context(), ch, storage.ChannelSettings{settingURL: r.url + path}, 20, "u-scale", r.now))
		for i := range times {
			r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, storage.ChannelSettings{settingURL: fmt.Sprintf("%s%s-%d", r.url, path, i+1)}, "u-scale", r.now,
				&storage.Silence{Change: storage.ChannelNewAddress, By: "u-scale"}))
		}
	}
	for i := range 3 {
		bye(fmt.Sprintf("/evil%d", i), 8)
	}
	if n := r.count(`SELECT COUNT(*) FROM server_state WHERE key LIKE 'goodbye:%'`); n != 15 {
		t.Errorf("%d last messages of 24 changes", n)
	}
	paths := func(sent []request) (out []string) {
		for _, m := range sent {
			out = append(out, m.path)
		}
		slices.Sort(out)
		return out
	}
	if got := paths(r.sent(time.Second)); !slices.Equal(got, []string{"/ch/evil0", "/ch/evil0-1", "/ch/evil0-2", "/ch/evil0-3"}) {
		t.Errorf("first %v", got)
	}
	for range 3 {
		r.sent(time.Second)
	}
	r.now = r.now.Add(time.Hour) // all are due again
	bye("/victim", 1)
	if got := paths(r.sent(0)); len(got) != 4 || !slices.Contains(got, "/ch/victim") {
		t.Errorf("then %v", got)
	}
}
