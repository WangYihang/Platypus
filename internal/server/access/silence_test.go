package access

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Who has a stolen session or a token cannot first turn the messages off that
// would tell of them.
func TestSilencingAChannelTakesProof(t *testing.T) {
	s := newToldScene(t)
	token := s.token(t, s.root.ID, "admin:settings", "activity:read")
	path := func() string {
		channels, _, err := s.db.Alerts().ChannelsPage(t.Context(), "", storage.PageOpts{Limit: 50})
		must(t, err)
		return "/api/v1/admin/alert_channels/" + channels[0].ID
	}
	call := func(method, as, body, receipt string) (int, string) {
		w := s.doWith(method, path(), as, body, http.Header{confirmation.Header: {receipt}})
		return w.Code, w.Body.String()
	}
	goodbyes := func() []*storage.Goodbye {
		all, err := s.db.Alerts().DueGoodbyes(t.Context(), time.Now().Add(time.Hour))
		must(t, err)
		return all
	}
	for what, c := range map[string]struct{ method, body string }{
		"off":            {http.MethodPatch, `{"enabled":false}`},
		"no events":      {http.MethodPatch, `{"events":[]}`},
		"one event less": {http.MethodPatch, `{"events":["account.new_admin","account.protection_removed","account.wide_token","account.new_network"]}`},
		"an address":     {http.MethodPatch, `{"settings":{"url":"https://evil.example"}}`},
		"delete":         {http.MethodDelete, ""},
	} {
		if code, body := call(c.method, s.owner, c.body, ""); code != http.StatusForbidden || !strings.Contains(body, "confirmation_required") {
			t.Errorf("%s in a session: %d %s", what, code, body)
		}
		if code, body := call(c.method, token, c.body, ""); code != http.StatusForbidden || !strings.Contains(body, "session_required") {
			t.Errorf("%s with a token: %d %s", what, code, body)
		}
	}
	if n := len(goodbyes()); n != 0 {
		t.Errorf("%d last messages of changes that were refused", n)
	}
	for _, as := range []string{s.owner, token} {
		for _, body := range []string{`{"name":"Other"}`, `{"settings":{"url":"https://x.example"}}`, `{"enabled":true}`, `{"least_severity":"critical"}`} {
			if code, said := call(http.MethodPatch, as, body, ""); code != http.StatusOK {
				t.Errorf("%s: %d %s", body, code, said)
			}
		}
	}

	receipt := s.justConfirmed(s.owner).Get(confirmation.Header)
	for i, c := range []struct{ method, body, change string }{
		{http.MethodPatch, `{"settings":{"url":"https://new.example"}}`, storage.ChannelNewAddress},
		{http.MethodPatch, `{"events":["account.new_admin"]}`, storage.ChannelTellsLess},
		{http.MethodPatch, `{"enabled":false}`, storage.ChannelTurnedOff},
	} {
		if code, body := call(c.method, s.owner, c.body, receipt); code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.body, code, body)
		}
		all := goodbyes()
		if len(all) != i+1 {
			t.Fatalf("%s: %d last messages", c.body, len(all))
		}
		told, err := all[i].Told()
		must(t, err)
		if a := told[0]; a.Event != storage.EventMessagesOff || a.Actor.Name != "root" || a.Account.Change != c.change || a.Account.Channel != "Other" {
			t.Errorf("%s: %+v %+v", c.body, a, a.Account)
		}
	}
	// One that is off tells nothing, so a token may delete it.
	if code, body := call(http.MethodDelete, token, "", ""); code != http.StatusOK || len(goodbyes()) != 3 {
		t.Errorf("%d %s, %d last messages", code, body, len(goodbyes()))
	}
	// A channel without these events takes no proof.
	w := s.do(http.MethodPost, "/api/v1/admin/alert_channels", s.owner, `{"kind":"json","name":"new","events":["server.disk_low"],"settings":{"url":"https://hooks.example.com/x"}}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if code, body := call(http.MethodPatch, s.owner, `{"events":[],"enabled":false}`, ""); code != http.StatusOK || len(goodbyes()) != 3 {
		t.Errorf("%d %s", code, body)
	}
}
