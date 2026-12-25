package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

const (
	cliCodePath     = "/api/v1/account/cli-codes"
	cliExchangePath = "/api/v1/auth/cli-codes/exchange"
)

func cliCode(t *testing.T, e *revocationEnv, session string, body map[string]any) string {
	t.Helper()
	w := probeReqWithPath(e.engine, "POST", cliCodePath, session, body)
	var issued issueCLICodeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &issued); w.Code != http.StatusCreated || err != nil || issued.Code == "" {
		t.Fatalf("issue: %d %s", w.Code, w.Body.String())
	}
	if left := time.Until(issued.ExpiresAt); left <= 0 || left > time.Minute {
		t.Errorf("the code ends in %v", left)
	}
	return issued.Code
}

func TestCLICode_GivesATokenOnce(t *testing.T) {
	e := newRevocationEnv(t)
	u := e.seedUser(t, user.RoleAdmin)
	session := mintSessionForTest(t, e.db, u)
	code := cliCode(t, e, session, map[string]any{"name": "platypus-cli on laptop", "scopes": []string{"hosts:read"}, "ttl_seconds": 3600})

	w := probeReqWithPath(e.engine, "POST", cliExchangePath, "", map[string]any{"code": code})
	var got exchangeCLICodeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusCreated || err != nil {
		t.Fatalf("exchange: %d %s", w.Code, w.Body.String())
	}
	if got.Username != u.Username || got.Name != "platypus-cli on laptop" || !slices.Equal(got.Scopes, []string{"hosts:read"}) || time.Until(got.ExpiresAt) > time.Hour {
		t.Errorf("answer = %+v", got)
	}
	pat, err := e.db.AuthTokens().GetPAT(testCtx(), got.TokenID)
	if err != nil || pat.UserID != u.ID || !pat.ScopesEnforced {
		t.Errorf("token = %+v, %v", pat, err)
	}
	e.expect(t, http.StatusUnauthorized, "POST", cliExchangePath, "", map[string]any{"code": code})

	// It is an ordinary token: it makes neither a code nor a token, and logout ends it.
	e.expect(t, http.StatusForbidden, "POST", cliCodePath, got.Token, map[string]any{"name": "x"})
	e.expect(t, http.StatusNoContent, "POST", "/api/v1/auth/logout", got.Token, nil)
	e.expect(t, http.StatusUnauthorized, "GET", "/api/v1/account/pat", got.Token, nil)

	rows, _, err := e.db.Activities().List(testCtx(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"pat.issue"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Outcome == storage.OutcomeSuccess && (row.ActorUser != u.ID || row.TargetID != got.TokenID) {
			t.Errorf("row = %+v", row)
		}
		if strings.Contains(row.Meta+row.Error, code) {
			t.Errorf("the code is in the activity log: %+v", row)
		}
	}
}

// What the token may have is checked again when the code is used.
func TestCLICode_EndsWithTheAccess(t *testing.T) {
	want := map[string]any{"name": "cli", "scopes": []string{"admin:users"}}
	for name, tc := range map[string]struct {
		change func(e *revocationEnv, u *user.User, session string)
		status int
	}{
		"signed out": {func(e *revocationEnv, _ *user.User, session string) {
			e.expect(t, http.StatusNoContent, "POST", "/api/v1/auth/logout", session, nil)
		}, http.StatusUnauthorized},
		"signed out on another replica": {func(e *revocationEnv, u *user.User, session string) {
			if err := e.db.AuthTokens().Revoke(testCtx(), tokenIDOf(t, session), u.ID, "", time.Now()); err != nil {
				t.Fatal(err)
			}
		}, http.StatusUnauthorized},
		"no longer an administrator": {func(e *revocationEnv, u *user.User, _ string) {
			if err := e.db.Users().UpdateRole(testCtx(), u.ID, user.RoleViewer, nil); err != nil {
				t.Fatal(err)
			}
		}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRevocationEnv(t)
			e.seedUser(t, user.RoleAdmin) // the server keeps one
			u := e.seedUser(t, user.RoleAdmin)
			session := mintSessionForTest(t, e.db, u)
			code := cliCode(t, e, session, want)
			tc.change(e, u, session)
			e.expect(t, tc.status, "POST", cliExchangePath, "", map[string]any{"code": code})
			if pats, err := e.db.AuthTokens().ListPATsForUser(testCtx(), u.ID, true); err != nil || len(pats) != 0 {
				t.Errorf("tokens = %v, %v", pats, err)
			}
		})
	}
}

func TestCLICode_Refusals(t *testing.T) {
	e := newRevocationEnv(t)
	session := mintSessionForTest(t, e.db, e.seedUser(t, user.RoleViewer))
	e.expect(t, http.StatusUnauthorized, "POST", cliCodePath, "", map[string]any{"name": "x"})
	e.expect(t, http.StatusBadRequest, "POST", cliCodePath, session, map[string]any{"name": ""})
	e.expect(t, http.StatusForbidden, "POST", cliCodePath, session, map[string]any{"name": "x", "scopes": []string{"admin:users"}})
	e.expect(t, http.StatusBadRequest, "POST", cliExchangePath, "", map[string]any{})
	// A ticket for a WebSocket is no code.
	e.expect(t, http.StatusUnauthorized, "POST", cliExchangePath, "", map[string]any{"code": e.auth.IssueWSTicketFor(&Principal{UserID: "u"})})
	for range loginRateMaxFailures - 1 {
		e.expect(t, http.StatusUnauthorized, "POST", cliExchangePath, "", map[string]any{"code": "wrong"})
	}
	e.expect(t, http.StatusTooManyRequests, "POST", cliExchangePath, "", map[string]any{"code": "wrong"})
	// Others sign in from there as before.
	e.expect(t, http.StatusUnauthorized, "POST", "/api/v1/auth/login", "", map[string]any{"username": "a", "password": "b"})
}
