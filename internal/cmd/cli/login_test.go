package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
)

// signInServer gives the token made for a code, and keeps which were revoked.
func signInServer(t *testing.T, made string, projects int) (address string, revoked *[]string) {
	t.Helper()
	revoked = new([]string)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/cli-codes/exchange":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"token":"`+made+`"}`)
		case "/api/v1/projects":
			w.WriteHeader(projects)
			_, _ = io.WriteString(w, `{"projects":[],"code":"internal"}`)
		case "/api/v1/auth/logout":
			*revoked = append(*revoked, r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL, revoked
}

// No token stays valid that this computer does not know any more.
func TestLoginLeavesNoToken(t *testing.T) {
	home(t)
	broken, revoked := signInServer(t, "pat_new", http.StatusInternalServerError)
	if r := cli(t, broken[len("http://"):]+"/code\n", "login", broken); r.code == 0 || !slices.Equal(*revoked, []string{"Bearer pat_new"}) {
		t.Errorf("a sign-in that failed: %+v, revoked %q", r, *revoked)
	}

	old, revokedOld := signInServer(t, "", http.StatusOK)
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SignIn("work", profile.Profile{Server: old, Made: true}, "pat_old"); err != nil {
		t.Fatal(err)
	}
	next, revokedNext := signInServer(t, "pat_next", http.StatusOK)
	if r := cli(t, next[len("http://"):]+"/code\n", "login", next, "--profile", "work"); r.code != 0 || !slices.Equal(*revokedOld, []string{"Bearer pat_old"}) || len(*revokedNext) != 0 {
		t.Errorf("the profile of another server: %+v, revoked %q and %q", r, *revokedOld, *revokedNext)
	}
}
