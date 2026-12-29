package access

import (
	"errors"
	"net/http"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A sign-in for terminals ends with the passkey behind it, whoever removes that.
// The device may be signed out already.
func TestRemovedPasskeyEndsItsTerminals(t *testing.T) {
	s := newPasskeyServer(t)
	lee, root := s.session(t, "lee", "viewer", "", ""), s.sessionOf(t, s.root.ID)
	links := &linkScene{accessServer: s}
	withPasskeys := `{"password":"` + accountPassword + `","remove_passkeys":true}`
	works := func(token string) bool {
		return s.do(http.MethodGet, "/api/v1/terminals", token, "").Code == http.StatusOK
	}
	for how, remove := range map[string]func(id string) (code int, answer string){
		"their own": func(id string) (int, string) {
			w := s.do(http.MethodPost, "/api/v1/account/passkeys/"+id+"/remove", lee, `{"account_password":"`+accountPassword+`"}`)
			return w.Code, w.Body.String()
		},
		"an administrator": func(string) (int, string) {
			w := s.do(http.MethodPost, "/api/v1/users/u-lee/passkeys/remove", root, `{}`)
			return w.Code, w.Body.String()
		},
		"a password reset": func(string) (int, string) {
			w := s.do(http.MethodPatch, "/api/v1/users/u-lee", root, withPasskeys)
			return w.Code, w.Body.String()
		},
		"a link for a new password": func(string) (int, string) {
			secret := links.made(t, root, "/users/u-lee/password-link", `{"remove_passkeys":true}`)
			return links.use("/password", secret, `,"password":"`+accountPassword+`"`)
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
			if code, answer := remove(id); code != http.StatusOK && code != http.StatusNoContent {
				t.Fatalf("remove: %d %s", code, answer)
			}
			if _, err := s.db.Passkeys().Get(t.Context(), id); !errors.Is(err, storage.ErrNotFound) {
				t.Errorf("the passkey: %v", err)
			}
			if works(terminals) {
				t.Error("the command line is still signed in")
			}
		})
	}
}
