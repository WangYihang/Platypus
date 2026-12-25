package access

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// from is do, by a client at the address.
func (s *accessServer) from(address, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	r.RemoteAddr = address
	r.Header.Set("Accept", "application/json, text/event-stream")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.engine.ServeHTTP(w, r)
	return w
}

func (s *accessServer) allowFrom(t *testing.T, token string, addresses ...string) {
	t.Helper()
	list, err := json.Marshal(addresses)
	must(t, err)
	if len(addresses) > 0 {
		list = []byte(`,"addresses":` + string(list))
	} else {
		list = nil
	}
	w := s.do(http.MethodPut, "/api/v1/account/pat/"+tokenIDOf(t, token), s.sessionOf(t, s.root.ID),
		`{"version":1,"kind":"token","name":"n","projects":"all","permissions":["hosts:read","projects:read"]`+string(list)+`}`)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

const (
	office    = "203.0.113.9:4000"
	elsewhere = "198.51.100.1:4000"
)

// Every way in with a token asks for its address, before anything else.
func TestTokenFromSomeAddresses(t *testing.T) {
	s := newAccessServer(t)
	token := s.token(t, s.root.ID, "hosts:read", "projects:read")
	read := func(address string) int { return s.from(address, http.MethodGet, "/api/v1/projects", token, "").Code }
	if read(elsewhere) != http.StatusOK { // it is in the cache now
		t.Fatal("without addresses it works from anywhere")
	}
	s.allowFrom(t, token, "203.0.113.0/24")
	if a, b := read(office), read(elsewhere); a != http.StatusOK || b != http.StatusForbidden {
		t.Fatalf("office %d, elsewhere %d", a, b)
	}

	for _, name := range routeOrder(parseRules(t, routeRules)) {
		method, route, _ := strings.Cut(name, " ")
		path := strings.NewReplacer(":pid", s.here.id, ":", "").Replace(route)
		if s.from(elsewhere, method, path, "", "").Code != http.StatusUnauthorized {
			continue // it takes no token
		}
		if strings.HasPrefix(route, "/api/v1/tunnels/") || strings.HasPrefix(route, "/api/v2/") {
			continue // nor one of a user
		}
		w := s.from(elsewhere, method, path, token, "")
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "from 198.51.100.1") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	// A header is only believed from a proxy that the server was told of.
	r := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	r.RemoteAddr = elsewhere
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	w := httptest.NewRecorder()
	if s.engine.ServeHTTP(w, r); w.Code != http.StatusForbidden {
		t.Errorf("X-Forwarded-For was believed: %d", w.Code)
	}

	// A refused try is no use; without the secret nobody learns the reason.
	id := tokenIDOf(t, token)
	s.waitForUse(t, id, "203.0.113.9")
	if w := s.from(elsewhere, http.MethodGet, "/api/v1/projects", id+".aaaaaaaaaaaaaaaaaaaa", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a wrong secret: %d %s", w.Code, w.Body)
	}

	ticket := func() string {
		var out struct{ Ticket string }
		must(t, json.Unmarshal(s.from(office, http.MethodPost, "/api/v1/ws/ticket", token, "").Body.Bytes(), &out))
		return out.Ticket
	}
	if w := s.from(elsewhere, http.MethodGet, "/notify?ticket="+ticket(), "", ""); w.Code != http.StatusForbidden {
		t.Errorf("its ticket from elsewhere: %d %s", w.Code, w.Body)
	}
	if w := s.from(office, http.MethodGet, "/notify?ticket="+ticket(), "", ""); w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized {
		t.Errorf("its ticket from there: %d %s", w.Code, w.Body)
	}

	s.allowFrom(t, token)
	if read(elsewhere) != http.StatusOK {
		t.Error("the limit was taken off")
	}
}

// Behind a proxy the header that it wrote counts, and nothing else.
func TestTokenAddressBehindProxy(t *testing.T) {
	const proxy, mine, other = "10.1.1.1", "203.0.113.9", "198.51.100.1"
	s := newAccessServerOn(t, storagetest.OpenDB(t), t.TempDir(), &config.Options{TrustedProxies: []string{proxy}})
	token := s.token(t, s.root.ID, "hosts:read", "projects:read")
	s.allowFrom(t, token, "203.0.113.0/24")
	for _, c := range []struct {
		forwarded []string
		real      string
		code      int
	}{
		{[]string{mine}, "", http.StatusOK},
		{[]string{"::ffff:" + mine}, "", http.StatusOK},
		{nil, mine, http.StatusOK},
		{nil, "", http.StatusForbidden},
		{[]string{mine + ", " + other}, "", http.StatusForbidden},
		{[]string{mine, other}, "", http.StatusForbidden},
		{[]string{other + ":5555"}, mine, http.StatusForbidden},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
		r.RemoteAddr = proxy + ":4000"
		r.Header.Set("Authorization", "Bearer "+token)
		for _, f := range c.forwarded {
			r.Header.Add("X-Forwarded-For", f)
		}
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		w := httptest.NewRecorder()
		if s.engine.ServeHTTP(w, r); w.Code != c.code {
			t.Errorf("%+v: %d %s", c, w.Code, w.Body)
		}
	}
}

// The form offers the address that the server sees: a document can have it.
func TestSeenAddressCanBeUsed(t *testing.T) {
	s := newAccessServerOn(t, storagetest.OpenDB(t), t.TempDir(), &config.Options{TrustedProxies: []string{"10.1.1.1"}})
	for forwarded, want := range map[string]string{
		"::ffff:203.0.113.9": `"203.0.113.9","seen_range":"203.0.113.9"`,
		"2001:DB8:0::7":      `"2001:db8::7","seen_range":"2001:db8::/64"`,
		"::1":                `"::1","seen_range":"::1"`,
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/access/check", strings.NewReader(`{}`))
		r.RemoteAddr = "10.1.1.1:4000"
		r.Header.Set("Authorization", "Bearer "+s.sessionOf(t, s.root.ID))
		r.Header.Set("X-Forwarded-For", forwarded)
		w := httptest.NewRecorder()
		if s.engine.ServeHTTP(w, r); !strings.Contains(w.Body.String(), `"seen_address":`+want) {
			t.Errorf("%s: %d %s", forwarded, w.Code, w.Body)
		}
	}
}

// waitForUse waits until the last use of the token is noted, from address.
func (s *accessServer) waitForUse(t *testing.T, id, address string) {
	t.Helper()
	var p *storage.PAT
	for range 100 {
		var err error
		p, err = s.db.AuthTokens().GetPAT(t.Context(), id)
		must(t, err)
		if p.LastUsedIP == address {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("last used from %q, want %q", p.LastUsedIP, address)
}

func TestCheckTokenAddresses(t *testing.T) {
	s := newAccessServer(t)
	session, token := s.sessionOf(t, s.root.ID), s.token(t, s.root.ID, "hosts:read")
	s.allowFrom(t, token, "203.0.113.0/24", "::1")
	check := func(query, addresses string) (out struct {
		Problems []struct{ Path, Code, Suggestion string }
		Added    []string `json:"addresses_added"`
		Removed  []string `json:"addresses_removed"`
		Seen     string   `json:"seen_address"`
	}) {
		t.Helper()
		w := s.from(elsewhere, http.MethodPost, "/api/v1/access/check"+query, session,
			`{"version":1,"kind":"token","name":"n","projects":"all","permissions":["hosts:read"]`+addresses+`}`)
		must(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	change := "?token=" + tokenIDOf(t, token)
	for _, c := range []struct {
		query, addresses string
		added, removed   []string
	}{
		{"", ``, []string{"anywhere"}, nil},
		{"", `,"addresses":["::1"]`, []string{"::1"}, nil},
		{change, ``, []string{"anywhere"}, []string{"203.0.113.0/24", "::1"}},
		{change, `,"addresses":["::1","203.0.114.0/24"]`, []string{"203.0.114.0/24"}, []string{"203.0.113.0/24"}},
	} {
		out := check(c.query, c.addresses)
		if len(out.Problems) > 0 || !slices.Equal(out.Added, c.added) || !slices.Equal(out.Removed, c.removed) || out.Seen != "198.51.100.1" {
			t.Errorf("%s%s: %+v", c.query, c.addresses, out)
		}
	}
	out := check("", `,"addresses":["203.0.113.7/24"]`)
	if len(out.Problems) != 1 || out.Problems[0].Code != "bad_address" || out.Problems[0].Suggestion != "203.0.113.0/24" || len(out.Added) > 0 {
		t.Errorf("a wrong range, or taken for anywhere: %+v", out)
	}
}

// The code of a tunnel stands for the token it was opened with.
func TestTunnelFromSomeAddresses(t *testing.T) {
	a := newAgentServer(t)
	s := &tunnelScene{agentAt: a, tunnelAt: a, changeAt: a}
	s.open(t, true)
	code, body := s.refused()
	var second struct{ ID, Code string }
	must(t, json.Unmarshal([]byte(body), &second))
	if code != http.StatusCreated {
		t.Fatalf("%d %s", code, body)
	}
	s.do(t, http.MethodPut, "/api/v1/account/pat/"+tokenIDOf(t, s.member), a.sessionOf(t, "u-member"),
		`{"version":1,"kind":"token","name":"n","projects":"all","permissions":["tunnels:open"],"addresses":["203.0.113.0/24"]}`)
	if w := a.from(elsewhere, http.MethodGet, "/api/v1/tunnels/"+second.ID+"/ws", second.Code, ""); w.Code != http.StatusForbidden {
		t.Errorf("%d %s", w.Code, w.Body)
	}

}

// Whoever has a token and tries it from elsewhere may have stolen it: its owner
// finds one row for each address and hour.
func TestWrongAddressIsRecorded(t *testing.T) {
	const other = "198.51.100.77:4000"
	s := newAccessServer(t)
	token := s.token(t, s.root.ID, "hosts:read")
	id := tokenIDOf(t, token)
	s.allowFrom(t, token, "203.0.113.0/24")
	try := func(from, secret string) { s.from(from, http.MethodGet, "/api/v1/projects", secret, "") }
	try(elsewhere, id+".aaaaaaaaaaaaaaaaaaaa") // not its secret
	try(elsewhere, token)
	try(office, token) // now it is in the cache
	try(elsewhere, token)
	try(other, token)
	rows, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{storage.ActionWrongAddress}})
	must(t, err)
	got := map[string]int64{}
	for _, r := range rows {
		if r.ActorTokenID != id || r.ActorUser != s.root.ID || r.Outcome != storage.OutcomeDenied {
			t.Errorf("%+v", r)
		}
		got[r.ActorIP] = r.Count
	}
	if want := map[string]int64{"198.51.100.1": 2, "198.51.100.77": 1}; len(rows) != 2 || !maps.Equal(got, want) {
		t.Errorf("%d rows, %v, want %v", len(rows), got, want)
	}
}

// Another address shows at once, not only when the cache forgot the token.
func TestLastUsedFromAnotherAddress(t *testing.T) {
	s := newAccessServer(t)
	token := s.token(t, s.root.ID, "hosts:read")
	for _, from := range []string{office, elsewhere} {
		s.from(from, http.MethodGet, "/api/v1/projects", token, "")
		s.waitForUse(t, tokenIDOf(t, token), strings.TrimSuffix(from, from[strings.LastIndex(from, ":"):]))
	}
}
