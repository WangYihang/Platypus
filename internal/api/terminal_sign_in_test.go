package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/user"
)

const (
	terminalCodePath     = "/api/v1/account/terminal-codes"
	terminalExchangePath = "/api/v1/auth/terminal-codes/exchange"
)

func terminalSignIn(t *testing.T, e *revocationEnv, session string) terminalSignInResponse {
	t.Helper()
	var code issueCLICodeResponse
	w := probeReqWithPath(e.engine, "POST", terminalCodePath, session, map[string]any{"name": "platypus-cli on laptop"})
	if err := json.Unmarshal(w.Body.Bytes(), &code); w.Code != http.StatusCreated || err != nil {
		t.Fatalf("issue: %d %s", w.Code, w.Body)
	}
	var in terminalSignInResponse
	w = probeReqWithPath(e.engine, "POST", terminalExchangePath, "", map[string]any{"code": code.Code})
	if err := json.Unmarshal(w.Body.Bytes(), &in); w.Code != http.StatusCreated || err != nil {
		t.Fatalf("exchange: %d %s", w.Code, w.Body)
	}
	e.expect(t, http.StatusUnauthorized, "POST", terminalExchangePath, "", map[string]any{"code": code.Code})
	return in
}

// Only a person gets a code for terminals, and one for a token is another.
func TestTerminalCode_ForAPerson(t *testing.T) {
	e := newRevocationEnv(t)
	u := e.seedUser(t, user.RoleAdmin)
	session := mintSessionForTest(t, e.db, u)
	e.expect(t, http.StatusForbidden, "POST", terminalCodePath, mintPATForTest(t, e.db, u, []string{optoken.ScopeHostsExec}), map[string]any{"name": "x"})
	e.expect(t, http.StatusBadRequest, "POST", terminalCodePath, session, map[string]any{"name": ""})
	e.expect(t, http.StatusUnauthorized, "POST", terminalExchangePath, "", map[string]any{"code": cliCode(t, e, session, map[string]any{"name": "x"})})

	w := probeReqWithPath(e.engine, "POST", terminalCodePath, session, map[string]any{"name": "x"})
	var code issueCLICodeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &code); err != nil {
		t.Fatal(err)
	}
	e.expect(t, http.StatusUnauthorized, "POST", cliExchangePath, "", map[string]any{"code": code.Code})
}

// It is a session of its user in the list, and all that ends sessions ends it.
func TestTerminalSignIn_Ends(t *testing.T) {
	for name, end := range map[string]func(e *revocationEnv, session string, in terminalSignInResponse){
		"signed out": func(e *revocationEnv, _ string, in terminalSignInResponse) {
			e.expect(t, http.StatusNoContent, "POST", "/api/v1/auth/logout", in.Token, nil)
		},
		"in the web UI": func(e *revocationEnv, session string, in terminalSignInResponse) {
			e.expect(t, http.StatusNoContent, "DELETE", "/api/v1/auth/sessions/"+in.TokenID, session, nil)
		},
		"a new password": func(e *revocationEnv, session string, _ terminalSignInResponse) {
			e.expect(t, http.StatusNoContent, "PATCH", "/api/v1/auth/password", session, map[string]any{"old_password": "old-password", "new_password": "another-long-Passw0rd"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRevocationEnv(t)
			u := e.seedUser(t, user.RoleAdmin)
			session := mintSessionForTest(t, e.db, u)
			in := terminalSignIn(t, e, session)
			if in.Username != u.Username || !optoken.ForTerminals(in.Token) {
				t.Errorf("answer = %+v", in)
			}
			w := probeReqWithPath(e.engine, "GET", "/api/v1/auth/sessions", session, nil)
			if body := w.Body.String(); !strings.Contains(body, `"name":"platypus-cli on laptop","for_terminals":true`) {
				t.Errorf("sessions: %s", body)
			}
			if p, _, err := e.verifier.VerifyForTerminals(t.Context(), in.Token, ""); p == nil || err != nil {
				t.Fatalf("before: %v, %v", p, err)
			}
			end(e, session, in)
			if p, _, _ := e.verifier.VerifyForTerminals(t.Context(), in.Token, ""); p != nil {
				t.Errorf("it still works: %+v", p)
			}
		})
	}
}

// A command line takes the terminal of the browser, and gives it back. The
// list has the title of the window, and says whose the terminal was last.
func TestKeptTerminal_FromTheCommandLine(t *testing.T) {
	s := openShared(t)
	s.term.send(websocket.MessageBinary, "0\x1b]2;make \u202erelease\a")
	s.listed(t, func(k operations.KeptTerminal) bool { return k.Title == "make release" && k.Mine && k.Host != "" })

	cli := s.signIn(t, optoken.TerminalsPrefix)
	p := s.comeBack(t, s.srv, cli, "page=cli&take=true")
	p.until("8\x1bc", "the screen")
	s.term.wantClosed(takenElsewhereCode, takenElsewhereReason)
	s.listed(t, func(k operations.KeptTerminal) bool { return !k.Mine })

	back := s.comeBack(t, s.srv, s.Token, "page=first&take=true")
	back.until("8\x1bc")
	p.wantClosed(takenElsewhereCode, takenElsewhereReason)
	path := "/api/v1/projects/" + s.ProjectID + "/terminals/" + s.id
	if code, _ := s.do(t, http.MethodDelete, cli, path); code != http.StatusNoContent {
		t.Errorf("end it: %d", code)
	}
	back.wantClosed(websocket.StatusNormalClosure, "closed")
}
