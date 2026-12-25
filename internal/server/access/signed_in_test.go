package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// made is a token of this kind that the server never issued.
func made(t *testing.T, prefix string) string {
	t.Helper()
	_, _, _, token, err := optoken.Generate(prefix)
	must(t, err)
	return token
}

// endedTokens are the tokens and other headers of callers who are not signed in.
func (s *accessServer) endedTokens(t *testing.T) map[string]string {
	t.Helper()
	ctx, now := t.Context(), time.Now().UTC()
	idOf := func(token string) string { id, _, _ := strings.Cut(token, "."); return id }

	session, pat := s.session(t, "ended", string(user.RoleAdmin), "", ""), s.token(t, "u-ended", "hosts:read")
	must(t, s.db.AuthTokens().Revoke(ctx, idOf(session), "u-ended", "test", now))
	must(t, s.db.AuthTokens().Revoke(ctx, idOf(pat), "u-ended", "test", now))

	gone, goneToken := s.session(t, "gone", string(user.RoleAdmin), "", ""), s.token(t, "u-gone", "hosts:read")
	must(t, s.db.Users().Delete(ctx, "u-gone"))

	old := func(prefix string, store func(id string, hash []byte) error) string {
		id, _, hash, token, err := optoken.Generate(prefix)
		must(t, err)
		must(t, store(id, hash))
		return token
	}
	then := now.Add(-time.Hour)
	expired := old(optoken.UserSessionPrefix, func(id string, hash []byte) error {
		return s.db.AuthTokens().CreateSession(ctx, &storage.UserSession{TokenID: id, SecretHash: hash, UserID: s.root.ID, CreatedAt: then, ExpiresAt: then.Add(time.Minute), IdleExpiresAt: then.Add(time.Minute)})
	})
	idle := old(optoken.UserSessionPrefix, func(id string, hash []byte) error {
		return s.db.AuthTokens().CreateSession(ctx, &storage.UserSession{TokenID: id, SecretHash: hash, UserID: s.root.ID, CreatedAt: then, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: then.Add(time.Minute)})
	})
	expiredToken := old(optoken.PATPrefix, func(id string, hash []byte) error {
		return s.db.AuthTokens().CreatePAT(ctx, &storage.PAT{TokenID: id, SecretHash: hash, UserID: s.root.ID, Name: "expired", Scopes: []string{"hosts:read"}, ScopesEnforced: true, Projects: storage.TokenProjects{All: true}, CreatedAt: then, ExpiresAt: then.Add(time.Minute)})
	})
	live := s.sessionOf(t, s.root.ID)
	return map[string]string{
		"nothing": "", "no scheme": live, "another scheme": "Basic " + live, "an empty token": "Bearer ", "no token": "Bearer nonsense",
		"64 hex digits":        "Bearer " + strings.Repeat("0123456789abcdef", 4),
		"a session never made": "Bearer " + made(t, optoken.UserSessionPrefix), "an access token never made": "Bearer " + made(t, optoken.PATPrefix),
		"a wrong secret":      "Bearer " + idOf(live) + "." + strings.SplitN(made(t, optoken.UserSessionPrefix), ".", 2)[1],
		"an enrollment token": "Bearer " + made(t, optoken.EnrollmentTokenPrefix), "an install token": "Bearer " + made(t, optoken.InstallPrefix),
		"a session that was ended": "Bearer " + session, "an access token that was revoked": "Bearer " + pat,
		"the session of a deleted user": "Bearer " + gone, "the access token of a deleted user": "Bearer " + goneToken,
		"an expired session": "Bearer " + expired, "a session not used for long": "Bearer " + idle, "an expired access token": "Bearer " + expiredToken,
	}
}

// notify opens the live events with this Authorization header or ticket.
func notify(t *testing.T, srv *httptest.Server, header, ticket string) int {
	t.Helper()
	at := "ws" + strings.TrimPrefix(srv.URL, "http") + "/notify"
	if ticket != "" {
		at += "?ticket=" + ticket
	}
	c, resp, err := websocket.Dial(t.Context(), at, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {header}}}) //nolint:bodyclose // it has none
	if c != nil {
		_ = c.CloseNow()
	}
	if resp == nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

// No route that asks for a sign-in answers somebody who is not signed in,
// whatever they send, and the live events do not open.
func TestNobodyGetsInWithoutASignIn(t *testing.T) {
	s := newAccessServer(t)
	srv := httptest.NewServer(s.engine)
	defer srv.Close()
	rules := parseRules(t, routeRules)
	for who, header := range s.endedTokens(t) {
		tried := 0
		for name, need := range rules {
			if need == needNothing || need == needAgentCert {
				continue
			}
			tried++
			method, route, _ := strings.Cut(name, " ")
			body := ""
			if method != http.MethodGet && method != http.MethodDelete {
				body = "{}"
			}
			if w := s.doWith(method, pathOf(t, route, s.here.id, s.here.objects), "", body, http.Header{"Authorization": {header}}); w.Code != http.StatusUnauthorized {
				t.Errorf("%s with %s: %d %s", name, who, w.Code, w.Body)
			}
		}
		if tried < 300 {
			t.Fatalf("only %d routes tried", tried)
		}
		if code := notify(t, srv, header, ""); code != http.StatusUnauthorized {
			t.Errorf("/notify with %s: %d", who, code)
		}
	}
	if code := notify(t, srv, "", strings.Repeat("0123456789abcdef", 4)); code != http.StatusUnauthorized {
		t.Errorf("/notify with a ticket never made: %d", code)
	}
}

// Everybody who is signed in gets the version of the server and a ticket for
// the live events, whatever else they may do. An access token that is bound to
// an address gets in from there only.
func TestSignedInCallersOfTheSharedRoutes(t *testing.T) {
	s := newAccessServer(t)
	srv := httptest.NewServer(s.engine)
	defer srv.Close()
	callers := map[string]string{"nobody's project": s.session(t, "alone", "viewer", "", ""), "an admin": s.sessionOf(t, s.root.ID), "an access token": s.token(t, "u-alone", "hosts:read")}
	for _, c := range s.builtinCallers(t) {
		callers[c.name] = c.token
	}
	for who, token := range callers {
		if w := s.do(http.MethodGet, "/api/v1/info", token, ""); w.Code != http.StatusOK {
			t.Errorf("/info as %s: %d %s", who, w.Code, w.Body)
		}
		var ticket struct{ Ticket string }
		must(t, json.Unmarshal(s.do(http.MethodPost, "/api/v1/ws/ticket", token, "").Body.Bytes(), &ticket))
		if code := notify(t, srv, "", ticket.Ticket); code != http.StatusSwitchingProtocols {
			t.Errorf("/notify with the ticket of %s: %d", who, code)
		}
		if code := notify(t, srv, "", ticket.Ticket); code != http.StatusUnauthorized {
			t.Errorf("/notify with the used ticket of %s: %d", who, code)
		}
		if code := notify(t, srv, "Bearer "+token, ""); code != http.StatusSwitchingProtocols {
			t.Errorf("/notify as %s: %d", who, code)
		}
	}
	id, _, hash, token, err := optoken.Generate(optoken.PATPrefix)
	must(t, err)
	now := time.Now().UTC()
	must(t, s.db.AuthTokens().CreatePAT(t.Context(), &storage.PAT{TokenID: id, SecretHash: hash, UserID: s.root.ID, Name: "elsewhere", Scopes: []string{"hosts:read"}, ScopesEnforced: true,
		Projects: storage.TokenProjects{All: true}, Addresses: []string{"203.0.113.7"}, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	for _, route := range []string{"GET /api/v1/info", "POST /api/v1/ws/ticket"} {
		method, path, _ := strings.Cut(route, " ")
		if w := s.do(method, path, token, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s with a token for another address: %d %s", route, w.Code, w.Body)
		}
	}
}

// The secret of the first start makes the first user and signs nobody in,
// neither before that nor after. The account it makes does.
func TestTheFirstSecretOnlyMakesTheFirstUser(t *testing.T) {
	s, secret := emptyServer(t)
	srv := httptest.NewServer(s.engine)
	defer srv.Close()
	useless := func(when string) {
		t.Helper()
		if w := s.do(http.MethodPost, "/api/v1/auth/token", "", `{"secret":"`+secret+`"}`); w.Code < 400 || strings.Contains(w.Body.String(), `"token"`) {
			t.Errorf("%s, /auth/token: %d %s", when, w.Code, w.Body)
		}
		for _, route := range []string{"GET /api/v1/info", "POST /api/v1/ws/ticket", "GET /api/v1/projects", "GET /api/v1/users"} {
			method, path, _ := strings.Cut(route, " ")
			if w := s.do(method, path, secret, ""); w.Code != http.StatusUnauthorized {
				t.Errorf("%s, %s with the secret: %d %s", when, route, w.Code, w.Body)
			}
		}
		if code := notify(t, srv, "Bearer "+secret, ""); code != http.StatusUnauthorized {
			t.Errorf("%s, /notify with the secret: %d", when, code)
		}
	}
	useless("before the first user")
	first := func(secret string) *httptest.ResponseRecorder {
		return s.do(http.MethodPost, "/api/v1/auth/bootstrap", "", `{"secret":"`+secret+`","username":"alice","password":"long enough"}`)
	}
	if w := first("wrong"); w.Code != http.StatusUnauthorized {
		t.Errorf("a wrong secret: %d %s", w.Code, w.Body)
	}
	w := first(secret)
	if w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body)
	}
	useless("after the first user")
	if w := first(secret); w.Code < 400 {
		t.Errorf("a second first user: %d %s", w.Code, w.Body)
	}
	var in struct {
		Token string `json:"session_token"`
	}
	must(t, json.Unmarshal(s.do(http.MethodPost, "/api/v1/auth/login", "", `{"username":"alice","password":"long enough"}`).Body.Bytes(), &in))
	if w := s.do(http.MethodGet, "/api/v1/users", in.Token, ""); w.Code != http.StatusOK {
		t.Errorf("the first user: %d %s", w.Code, w.Body)
	}
}
