package access

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/signin"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

var (
	errHookNo   = &signin.Refused{Msg: "said no"}
	errHookDown = errors.New("a table is gone")
)

// useHooks has an edition answer, until the test ends.
func useHooks(t *testing.T, h signin.Hooks) {
	t.Helper()
	signin.Use(h)
	t.Cleanup(func() { signin.Use(signin.Hooks{}) })
}

// expect wants the status and the text in the answer, and no detail of a failure.
func (s *accessServer) expect(t *testing.T, what string, code int, text, method, path, token, body string, headers http.Header) {
	t.Helper()
	w := s.doWith(method, path, token, body, headers)
	if w.Code != code || !strings.Contains(w.Body.String(), text) {
		t.Errorf("%s: %d %s, want %d %q", what, w.Code, w.Body, code, text)
	}
	if strings.Contains(w.Body.String(), errHookDown.Error()) {
		t.Errorf("%s: the answer has the cause: %s", what, w.Body)
	}
}

func TestSignInAccess(t *testing.T) {
	s := newAccessServer(t)
	s.session(t, "lee", "viewer", "", "")
	const login = `{"username":"lee","password":"` + accountPassword + `"}`
	for _, c := range []struct {
		name    string
		answer  error
		login   int
		text    string
		request int
	}{
		{"yes", nil, http.StatusOK, "session_token", http.StatusOK},
		{"no", errHookNo, http.StatusForbidden, "said no", http.StatusUnauthorized},
		{"no answer", errHookDown, http.StatusInternalServerError, "", http.StatusUnauthorized},
	} {
		useHooks(t, signin.Hooks{Access: func(_ context.Context, _ *storage.DB, id string) error {
			if id != "u-lee" {
				return nil
			}
			return c.answer
		}})
		s.expect(t, c.name+", sign-in", c.login, c.text, http.MethodPost, "/api/v1/auth/login", "", login, nil)
		s.expect(t, c.name+", session", c.request, "", http.MethodGet, "/api/v1/auth/sessions", s.sessionOf(t, "u-lee"), "", nil)
		s.expect(t, c.name+", access token", c.request, "", http.MethodGet, "/api/v1/projects", s.token(t, "u-lee", "projects:read"), "", nil)
		s.expect(t, c.name+", somebody else", http.StatusOK, "", http.MethodGet, "/api/v1/auth/sessions", s.sessionOf(t, s.root.ID), "", nil)
	}
}

func TestSecondFactorElsewhere(t *testing.T) {
	s := newAccessServer(t)
	s.requireSecondFactor(t, secondfactor.RequireEverybody)
	for name, c := range map[string]struct {
		done bool
		err  error
		code int
	}{
		"not asked": {false, nil, http.StatusForbidden},
		"asked":     {true, nil, http.StatusOK},
		"no answer": {true, errHookDown, http.StatusUnauthorized},
	} {
		useHooks(t, signin.Hooks{FactorDone: func(context.Context, *storage.DB, string) (bool, error) { return c.done, c.err }})
		s.expect(t, name, c.code, "", http.MethodGet, "/api/v1/users", s.sessionOf(t, s.root.ID), "", nil)
	}
}

func TestProofInsteadOfPassword(t *testing.T) {
	s := newAccessServer(t)
	s.session(t, "lee", "viewer", "", "")
	session, with := s.sessionOf(t, s.root.ID), http.Header{"X-Platypus-Sign-In-Proof": {"fresh"}}
	change := func(what string, code int, text, token, body string) {
		t.Helper()
		s.expect(t, what, code, text, http.MethodPatch, "/api/v1/users/u-lee", token, body, with)
	}
	change("without an edition", http.StatusForbidden, "confirmation_required", session, `{"role":"admin"}`)

	var answer error
	useHooks(t, signin.Hooks{Confirm: func(_ context.Context, _ *storage.DB, userID, sessionID, proof string) error {
		if userID != s.root.ID || !strings.HasPrefix(session, sessionID+".") || proof != "fresh" {
			t.Errorf("asked about %s, %s, %s", userID, sessionID, proof)
		}
		return answer
	}})
	answer = errHookNo
	change("no", http.StatusForbidden, "confirmation_required", session, `{"role":"admin"}`)
	answer = errHookDown
	change("no answer", http.StatusInternalServerError, "", session, `{"role":"admin"}`)
	answer = nil
	change("an access token", http.StatusForbidden, "", s.token(t, s.root.ID, s.permissions(t)...), `{"role":"admin"}`)
	change("yes", http.StatusOK, "", session, `{"role":"admin"}`)
	if log := s.activities(t); !strings.Contains(log, "confirmed_with") || strings.Contains(log, "fresh") {
		t.Errorf("the activity log: %s", log)
	}
	secret := s.giveSecondFactor(t, s.root.ID)
	change("yes, without the code", http.StatusForbidden, "confirmation_required", session, `{"role":"viewer"}`)
	change("yes, with the code", http.StatusOK, "", session, `{"role":"viewer",`+proof("", codeOf(t, secret, 0))+`}`)
}

func TestBeforeUserChange(t *testing.T) {
	s := newAccessServer(t)
	s.session(t, "lee", "admin", "", "")
	session, sure := s.sessionOf(t, s.root.ID), proof(accountPassword, "")
	var answer error
	var asked []user.Role
	useHooks(t, signin.Hooks{UserChange: func(ctx context.Context, w *storage.WriteReader, id string, to user.Role) error {
		if role, err := w.UserRole(ctx, id); id != "u-lee" || role == "" || err != nil {
			t.Errorf("asked about %s: %v %v", id, role, err)
		}
		asked = append(asked, to)
		return answer
	}})
	try := func(what string, code int, text string) {
		t.Helper()
		s.expect(t, what+", role", code, text, http.MethodPatch, "/api/v1/users/u-lee", session, `{"role":"viewer",`+sure+`}`, nil)
		if u, err := s.db.Users().GetByID(t.Context(), "u-lee"); err != nil || (code != http.StatusOK && u.Role != user.RoleAdmin) {
			t.Errorf("%s: %+v %v", what, u, err)
		}
		deleted := map[int]int{http.StatusOK: http.StatusNoContent}[code]
		s.expect(t, what+", deletion", cmp.Or(deleted, code), text, http.MethodDelete, "/api/v1/users/u-lee", session, `{`+sure+`}`, nil)
	}
	answer = errHookNo
	try("no", http.StatusConflict, "said no")
	answer = errHookDown
	try("no answer", http.StatusInternalServerError, "")
	answer = nil
	try("yes", http.StatusOK, "")
	if _, err := s.db.Users().GetByID(t.Context(), "u-lee"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("not deleted: %v", err)
	}
	if len(asked) < 6 || asked[len(asked)-1] != "" || asked[len(asked)-2] != user.RoleViewer {
		t.Errorf("asked for %q", asked)
	}
}
