package access

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/storage"
)

// goodbyes are the last messages that wait, the oldest first.
func (s *toldScene) goodbyes(t *testing.T) (all []*storage.Goodbye) {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), `SELECT value FROM server_state WHERE key LIKE 'goodbye:%' ORDER BY key`)
	must(t, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var raw string
		g := &storage.Goodbye{}
		must(t, rows.Scan(&raw))
		must(t, json.Unmarshal([]byte(raw), g))
		all = append(all, g)
	}
	must(t, rows.Err())
	return all
}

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
		return s.goodbyes(t)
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

// One answer is not enough to use up the last messages of an hour: a change that
// would leave none is refused. An administrator can still delete the channel.
func TestTooManyChangesOfAChannel(t *testing.T) {
	s := newToldScene(t)
	channels, _, err := s.db.Alerts().ChannelsPage(t.Context(), "", storage.PageOpts{Limit: 5})
	must(t, err)
	path, receipt := "/api/v1/admin/alert_channels/"+channels[0].ID, s.justConfirmed(s.owner)
	key := func(i int) string { return fmt.Sprintf(`{"settings":{"signing_key":"key number %d"}}`, i) }
	for i := range 5 {
		if w := s.doWith(http.MethodPatch, path, s.owner, key(i), receipt); w.Code != http.StatusOK {
			t.Fatalf("%d: %d %s", i, w.Code, w.Body)
		}
	}
	for _, body := range []string{key(5), `{"enabled":false}`} {
		w := s.doWith(http.MethodPatch, path, s.owner, body, receipt)
		if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "wait, or delete the channel") {
			t.Errorf("%s: %d %v %s", body, w.Code, w.Header(), w.Body)
		}
	}
	if w := s.doWith(http.MethodPatch, path, s.owner, `{"name":"Other"}`, nil); w.Code != http.StatusOK {
		t.Errorf("a name: %d %s", w.Code, w.Body)
	}
	if w := s.doWith(http.MethodDelete, path, s.owner, "", receipt); w.Code != http.StatusOK || len(s.goodbyes(t)) != 6 {
		t.Errorf("delete: %d %s, %d last messages", w.Code, w.Body, len(s.goodbyes(t)))
	}
}
