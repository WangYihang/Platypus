package alerts

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// newAdmin writes an event that every channel for it is to tell.
func (r *receiver) newAdmin(name string) {
	r.Helper()
	r.must(r.db.Activities().Record(r.Context(), &storage.Activity{
		At: r.now, ActorType: storage.ActorTypeUser, ActorUser: "u-scale", Category: storage.CategoryAuth, Action: "user.create", Outcome: storage.OutcomeSuccess,
		Tells: []storage.AccountEvent{{Event: storage.EventNewAdmin, Account: storage.EventAccount{User: name}}},
	}))
}

// A channel that stops to tell says so where it sent until now, with what it had
// yet to tell, also when it does not exist any more.
func TestGoodbye(t *testing.T) {
	for change, do := range map[string]func(r *receiver, ch *storage.AlertChannel, how *storage.Silence){
		storage.ChannelDeleted: func(r *receiver, ch *storage.AlertChannel, how *storage.Silence) {
			r.must(r.db.Alerts().DeleteChannel(r.Context(), ch.ID, how, r.now))
		},
		storage.ChannelTurnedOff: func(r *receiver, ch *storage.AlertChannel, how *storage.Silence) {
			ch.Enabled = false
			r.must(r.db.Alerts().UpdateChannel(r.Context(), ch, nil, "u-scale", r.now, how))
		},
		storage.ChannelTellsLess: func(r *receiver, ch *storage.AlertChannel, how *storage.Silence) {
			ch.Events, how.Removed = []string{storage.EventWideToken}, []string{storage.EventNewAdmin}
			r.must(r.db.Alerts().UpdateChannel(r.Context(), ch, nil, "u-scale", r.now, how))
		},
		storage.ChannelNewAddress: func(r *receiver, ch *storage.AlertChannel, how *storage.Silence) {
			r.must(r.db.Alerts().UpdateChannel(r.Context(), ch, storage.ChannelSettings{settingURL: r.url + "/new"}, "u-scale", r.now, how))
		},
	} {
		t.Run(change, func(t *testing.T) {
			r := newReceiver(newWorldOf(t, 1, 1))
			ch := r.serverChannel(ChannelJSON, "")
			r.tell(ch, storage.EventNewAdmin, storage.EventWideToken)
			r.newAdmin("mallory")
			do(r, ch, &storage.Silence{Change: change, By: "u-scale"})
			r.newAdmin("later")
			var last []request
			for _, m := range r.sent(time.Hour) {
				if m.body.Events[0].Event == storage.EventMessagesOff {
					last = append(last, m)
				}
			}
			if len(last) != 1 || names(last[0]) != storage.EventMessagesOff+" "+storage.EventNewAdmin {
				t.Fatalf("last messages: %+v", last)
			}
			if raw := string(last[0].raw); !strings.Contains(raw, "mallory") || strings.Contains(raw, "later") || !strings.Contains(raw, `"change":"`+change+`"`) || last[0].path == "/ch/new" {
				t.Errorf("%s: %s", last[0].path, raw)
			}
			for _, m := range r.sent(24 * time.Hour) {
				if strings.Contains(string(m.raw), storage.EventMessagesOff) {
					t.Errorf("again: %s", m.raw)
				}
			}
			if n := r.count(`SELECT COUNT(*) FROM server_state WHERE key LIKE 'goodbye:%'`); n != 0 {
				t.Errorf("%d are left", n)
			}
		})
	}
}

// An address that does not answer is tried as often as for any message.
func TestGoodbyeToADeadAddress(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	ch := r.serverChannel(ChannelJSON, "")
	r.tell(ch, storage.EventNewAdmin)
	r.status, r.sender.logger = http.StatusBadGateway, slog.New(slog.NewTextHandler(io.Discard, nil))
	r.must(r.db.Alerts().DeleteChannel(t.Context(), ch.ID, &storage.Silence{Change: storage.ChannelDeleted, By: "u-scale"}, r.now))
	tries := 0
	for range 40 {
		tries += len(r.sent(time.Hour))
	}
	if tries != storage.DeliveryAttempts {
		t.Errorf("%d attempts", tries)
	}
	if n := r.count(`SELECT COUNT(*) FROM server_state WHERE key LIKE 'goodbye:%'`); n != 0 {
		t.Errorf("%d are left", n)
	}
}
