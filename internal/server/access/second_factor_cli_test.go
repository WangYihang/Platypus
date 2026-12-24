package access

import (
	"net/http"
	"testing"

	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The web UI makes a code for the command line, which gets a token for it.
func (u *factorUser) cliCode() string {
	u.t.Helper()
	a := u.send(http.MethodPost, "/account/cli-codes", u.session, map[string]any{"name": "cli", "scopes": []string{"projects:read"}})
	if a.Status != http.StatusCreated {
		u.t.Fatal(a)
	}
	return a.Code
}

func (u *factorUser) exchange(code string) answer {
	return u.send(http.MethodPost, "/auth/cli-codes/exchange", "", map[string]string{"code": code})
}

// The command line signs in without a code of its own, as the session had one,
// and its token does not reach the second factor.
func TestCommandLineOfSomebodyWithSecondFactor(t *testing.T) {
	u := newFactorUser(t)
	u.turnOn()
	u.session = u.login(u.code(0)).SessionToken
	cli := u.exchange(u.cliCode())
	if cli.Status != http.StatusCreated {
		t.Fatal(cli)
	}
	if w := u.do(http.MethodGet, "/api/v1/projects", cli.Token, ""); w.Code != http.StatusOK {
		t.Errorf("the token: %d %s", w.Code, w.Body)
	}
	limited := u.tokenFor(t, u.id(), storage.TokenProjects{IDs: []string{u.here.id}}, "projects:read")
	for _, token := range []string{cli.Token, limited} {
		for path, method := range map[string]string{
			"/account/second-factor": http.MethodGet, "/account/second-factor/new": http.MethodPost,
			"/account/second-factor/recovery-codes": http.MethodPost, "/account/second-factor/remove": http.MethodPost,
			"/account/cli-codes": http.MethodPost,
		} {
			if a := u.send(method, path, token, map[string]string{"code": u.recovery[0], "name": "x"}); !a.is(403, "session_required", "") {
				t.Errorf("%s with a token: %s", path, a)
			}
		}
	}
	if a := u.login(u.recovery[0]); a.Status != http.StatusOK || *a.Left != 9 {
		t.Errorf("a token used up a recovery code: %s", a)
	}
}

// A code for the command line gives no way around a second factor that is
// required, or that ended the session, since the code was made.
func TestCommandLineCodeEndsWithTheSession(t *testing.T) {
	u := newFactorUser(t)
	code := u.cliCode()
	u.requireSecondFactor(t, secondfactor.RequireEverybody)
	if a := u.exchange(code); !a.is(403, "second_factor_setup_required", "") {
		t.Errorf("required since: %s", a)
	}
	u.requireSecondFactor(t, secondfactor.RequireNobody)
	other := *u
	other.session = u.login("").SessionToken
	code = other.cliCode()
	u.turnOn()
	if a := u.exchange(code); !a.is(401, "unauthenticated", "") {
		t.Errorf("another session turned it on since: %s", a)
	}
	if pats, err := u.db.AuthTokens().ListPATsForUser(t.Context(), u.id(), true); err != nil || len(pats) != 0 {
		t.Errorf("tokens: %v, %v", pats, err)
	}
}
