package access

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/optoken"
)

// ofTerminals are the routes that a command line may use which is signed in for
// terminals only.
var ofTerminals = []string{
	"GET /api/v1/terminals",
	"DELETE /api/v1/projects/:pid/terminals/:id",
	"GET /api/v1/projects/:pid/terminals/:id/ws",
	"GET /api/v1/projects/:pid/agents/:agent_id/terminal/ws",
	"POST /api/v1/auth/logout",
}

// terminalSignIn signs a command line in as the user of session does.
func (s *accessServer) terminalSignIn(t *testing.T, session string) string {
	t.Helper()
	var code struct{ Code string }
	w := s.do(http.MethodPost, "/api/v1/account/terminal-codes", session, `{"name":"platypus-cli on laptop"}`)
	must(t, json.Unmarshal(w.Body.Bytes(), &code))
	var in struct{ Token string }
	w = s.do(http.MethodPost, "/api/v1/auth/terminal-codes/exchange", "", `{"code":"`+code.Code+`"}`)
	must(t, json.Unmarshal(w.Body.Bytes(), &in))
	if !optoken.ForTerminals(in.Token) {
		t.Fatalf("sign in: %d %s", w.Code, w.Body)
	}
	return in.Token
}

// On every other route of the server the sign-in for terminals of somebody who
// may do everything is worth as much as none.
func TestTerminalSignIn_OpensNothingElse(t *testing.T) {
	s := newAccessServer(t)
	token := s.terminalSignIn(t, s.sessionOf(t, s.root.ID))
	seen := 0
	for _, r := range s.engine.Routes() {
		name := r.Method + " " + r.Path
		with := s.answer(t, name, s.here.id, s.here.objects, token)
		if slices.Contains(ofTerminals, name) {
			seen++
			if with.Code == http.StatusUnauthorized {
				t.Errorf("%s: %d %s", name, with.Code, with.Body)
			}
			if name == ofTerminals[len(ofTerminals)-1] {
				token = s.terminalSignIn(t, s.sessionOf(t, s.root.ID))
			}
			continue
		}
		if without := s.answer(t, name, s.here.id, s.here.objects, ""); with.Code != http.StatusUnauthorized && with.Code != without.Code {
			t.Errorf("%s: %d with it, %d without: %s", name, with.Code, without.Code, with.Body)
		}
	}
	if seen != len(ofTerminals) {
		t.Errorf("%d of its %d routes are there", seen, len(ofTerminals))
	}
	// Nor does it open a shell that ends with its connection.
	path := pathOf(t, strings.TrimPrefix(ofTerminals[3], "GET "), s.here.id, s.here.objects)
	if w := s.do(http.MethodGet, path, token, ""); w.Code < 400 {
		t.Errorf("without keep: %d %s", w.Code, w.Body)
	}
}
