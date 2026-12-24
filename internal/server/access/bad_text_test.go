package access

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/user"
)

// The User-Agent of a sign-in is stored with the session, whatever bytes it has.
func TestSignInWithAnyUserAgent(t *testing.T) {
	s := newAccessServer(t)
	const password = "Corr3ct-horse-battery"
	hash, err := user.HashPassword(password)
	must(t, err)
	_, err = s.db.ExecContext(t.Context(), `UPDATE users SET password_hash = ? WHERE id = ?`, hash, s.root.ID)
	must(t, err)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"root","password":"`+password+`"}`))
	r.Header.Set("User-Agent", "a\xffb")
	w := httptest.NewRecorder()
	if s.engine.ServeHTTP(w, r); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	sessions, err := s.db.AuthTokens().ListSessionsForUser(t.Context(), s.root.ID)
	must(t, err)
	for _, session := range sessions {
		if session.UserAgent == "a\uFFFDb" {
			return
		}
	}
	t.Error("no session with the cleaned User-Agent")
}

// Both databases refuse a NUL in a name alike: with 400, and nothing is made.
func TestNULInANameIsRefused(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	for path, body := range map[string]string{
		"/api/v1/projects":    `{"name":"a\u0000","slug":"nul"}`,
		"/api/v1/users":       `{"username":"a\u0000","password":"Corr3ct-horse","role":"viewer"}`,
		"/api/v1/account/pat": `{"name":"a\u0000","scopes":["hosts:read"]}`,
		"/api/v1/auth/login":  `{"username":"a\u0000","password":"x"}`,
		"/api/v1/mcp":         `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"a\u0000"}}`,
	} {
		if w := s.do(http.MethodPost, path, root, body); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "holds a NUL") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}
