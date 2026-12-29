package access

import (
	"net/http"
	"testing"
)

// A sign-in for terminals ends with the passkey behind it, whoever removes that.
// The device may be signed out already.
func TestRemovedPasskeyEndsItsTerminals(t *testing.T) {
	s := newPasskeyServer(t)
	lee, root := s.session(t, "lee", "viewer", "", ""), s.sessionOf(t, s.root.ID)
	works := func(token string) bool {
		return s.do(http.MethodGet, "/api/v1/terminals", token, "").Code == http.StatusOK
	}
	for how, remove := range map[string]func(id string) (method, path, token string, body any){
		"their own": func(id string) (string, string, string, any) {
			return http.MethodPost, "/account/passkeys/" + id + "/remove", lee, map[string]string{"account_password": accountPassword}
		},
		"an administrator": func(string) (string, string, string, any) {
			return http.MethodPost, "/users/u-lee/passkeys/remove", root, struct{}{}
		},
	} {
		t.Run(how, func(t *testing.T) {
			lee = s.sessionOf(t, "u-lee")
			of := newAuthenticator(t)
			id := s.addPasskey(t, lee, of)
			_, session := s.signInWith(t, of)
			terminals := s.terminalSignIn(t, session)
			if w := s.do(http.MethodPost, "/api/v1/auth/logout", session, ""); w.Code != http.StatusNoContent || !works(terminals) {
				t.Fatalf("signing out in the browser: %d, and the command line works: %v", w.Code, works(terminals))
			}
			method, path, token, body := remove(id)
			if code, answer := s.send(t, method, path, token, body); code != http.StatusNoContent {
				t.Fatalf("remove: %d %s", code, answer)
			}
			if works(terminals) {
				t.Error("the command line is still signed in")
			}
		})
	}
}
