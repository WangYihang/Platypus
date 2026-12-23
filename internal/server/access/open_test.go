package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/user"
)

// The limit on sign-ins holds for parallel requests.
func TestParallelSignInsAreLimited(t *testing.T) {
	s := newAccessServer(t)
	user.SetPasswordHashCostForTest(t, 10) // slow enough that they overlap
	root := s.sessionOf(t, s.root.ID)
	if w := s.do(http.MethodPost, "/api/v1/users", root, `{"username":"dave","password":"right-password","role":"viewer","projects":[]}`); w.Code != http.StatusCreated {
		t.Fatal(w.Code, w.Body)
	}
	var checked atomic.Int64
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if s.do(http.MethodPost, "/api/v1/auth/login", "", `{"username":"dave","password":"wrong"}`).Code == http.StatusUnauthorized {
				checked.Add(1)
			}
		})
	}
	wg.Wait()
	if n := checked.Load(); n > 5 {
		t.Errorf("%d of 40 passwords were checked, want at most 5", n)
	}
}

// A bad cursor, a NUL or invalid UTF-8 is the caller's mistake. The
// NUL and UTF-8 cases of most routes fail on PostgreSQL only.
func TestUnreadableTextIsTheCallersMistake(t *testing.T) {
	s := newAccessServer(t)
	token := s.sessionOf(t, s.root.ID)
	check := func(name, path string) {
		t.Helper()
		if w := s.do(http.MethodGet, path, token, ""); w.Code == http.StatusInternalServerError {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for name := range parseRules(t, routeRules) {
		route, get := strings.CutPrefix(name, "GET ")
		if !get {
			continue
		}
		good := pathOf(t, route, s.here.id, s.here.objects)
		check(name+" cursor", good+"?cursor=nonsense")
		for _, bad := range []string{"a\x00b", "\xff"} {
			for _, q := range append([]string{"cursor"}, queryNames...) {
				check(name+" "+q, good+"?"+q+"="+url.QueryEscape(bad))
			}
			check(name+" path", routeParam.ReplaceAllStringFunc(route, func(string) string { return url.PathEscape(bad) }))
		}
	}
}

// Live events take a ticket, from whatever page: a web UI may show a second
// server.
func TestLiveEventsNeedATicket(t *testing.T) {
	s := newAccessServer(t)
	srv := httptest.NewServer(s.engine)
	defer srv.Close()
	for _, origin := range []string{srv.URL, "https://other.example"} {
		var ticket struct{ Ticket string }
		must(t, json.Unmarshal(s.do(http.MethodPost, "/api/v1/ws/ticket", s.sessionOf(t, s.root.ID), "").Body.Bytes(), &ticket))
		for query, want := range map[string]int{"?ticket=" + ticket.Ticket: http.StatusSwitchingProtocols, "": http.StatusUnauthorized} {
			c, resp, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/notify"+query,
				&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
			if c != nil {
				_ = c.CloseNow()
			}
			if resp == nil || resp.StatusCode != want {
				t.Errorf("origin %s, query %q: %v %v, want %d", origin, query, resp, err, want)
			}
		}
	}
}

// The description of every tool says that what it returns is data.
func TestToolsMarkForeignText(t *testing.T) {
	s := newAccessServer(t)
	var list struct {
		Tools []struct{ Name, Description string }
	}
	s.rpc(t, s.sessionOf(t, s.root.ID), "tools/list", map[string]any{}, &list)
	for _, tl := range list.Tools {
		if tl.Name != "list_projects" && !strings.Contains(tl.Description, "untrusted") {
			t.Errorf("%s does not say that its text is untrusted", tl.Name)
		}
	}
}
