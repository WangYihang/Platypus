//go:build !windows

package cli

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

const keptOnServer = `{"terminals":[
	{"id":"8f3c21d0-1","project_id":"p1","host":"web-1","shell":"/bin/bash","title":"make release","started_at_ms":1,"mine":true},
	{"id":"8f41aa00-2","project_id":"p2","host":"db-2","container":"pg","shell":"bash","started_at_ms":2,"detached_at_ms":3}]}`

// keptServer knows the sign-in ptm_x and gives ptm_new, of the user of it. Its
// calls are what it was asked with these.
func keptServer(t *testing.T, user string) (calls *[]string) {
	t.Helper()
	home(t)
	calls = new([]string)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/auth/terminal-codes/exchange":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"token":"ptm_new","username":"` + user + `"}`))
			return
		case strings.HasPrefix(token, "pat_"):
		case token != "ptm_x" && token != "ptm_new":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"no","code":"unauthenticated"}`))
			return
		}
		if r.URL.Path == "/api/v1/terminals" {
			_, _ = w.Write([]byte(keptOnServer))
			return
		}
		*calls = append(*calls, token+" "+r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(s.Close)
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SignIn("work", profile.Profile{Server: s.URL, User: "lina", Made: true}, "pat_x"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetTerminals("work", "ptm_x"); err != nil {
		t.Fatal(err)
	}
	return calls
}

// answering runs a command in a terminal and types line when it asks.
func answering(t *testing.T, question, line string, args ...string) (int, string) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "x") // no browser
	it := startInTerminal(t, args...)
	it.errOut.find(t, question)
	it.typeLine(t, line)
	return it.exit(t), it.errOut.String()
}

func TestKeptTerminals(t *testing.T) {
	calls := keptServer(t, "lina")
	if out := ok(t, "terminal", "list"); !strings.Contains(out, "8f3c21d0  web-1") || !strings.Contains(out, "make release") || !strings.Contains(out, "no, since") {
		t.Errorf("list:\n%s", out)
	}
	if rows := decode[[]api.KeptTerminal](t, ok(t, "terminal", "list", "--json")); len(rows) != 2 || !rows[0].Mine {
		t.Errorf("%+v", rows)
	}
	for id, code := range map[string]int{"8f": exitUsage, "9": exitNotFound, "": exitNotFound, "8f41": 0} {
		if r := cli(t, "", "terminal", "end", id); r.code != code {
			t.Errorf("end %q: %+v", id, r)
		}
	}
	if len(*calls) != 1 || (*calls)[0] != "ptm_x DELETE /api/v1/projects/p2/terminals/8f41aa00-2" {
		t.Errorf("calls: %q", *calls)
	}
	if got := complete(t, "terminal", "attach", "8f3"); len(got) != 1 || got[0] != "8f3c21d0" {
		t.Errorf("completion: %q", got)
	}
}

// Signing out ends the terminals that were last used here, so it asks a person.
func TestLogoutEndsTerminals(t *testing.T) {
	calls := keptServer(t, "lina")
	if code, said := answering(t, `Sign out\?`, "n", "logout"); code != exitFailed || len(*calls) != 0 || !strings.Contains(said, "1 terminal is still open") || !strings.Contains(said, "8f3c21d0 on web-1") {
		t.Errorf("no: %d, %s, %q", code, said, *calls)
	}
	ok(t, "logout") // nobody is there to ask
	if strings.Join(*calls, " ") != "ptm_x POST /api/v1/auth/logout pat_x POST /api/v1/auth/logout" {
		t.Errorf("calls: %q", *calls)
	}
}

// Only a person signs in for terminals, and only as the user of the profile.
func TestSignInForTerminals(t *testing.T) {
	for user, want := range map[string]struct {
		code   int
		kept   string
		signed int // out
	}{"lina": {0, "ptm_new", 0}, "wei": {exitRefused, "ptm_over", 1}} {
		calls := keptServer(t, user)
		store, err := profile.Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.SetTerminals("work", "ptm_over"); err != nil {
			t.Fatal(err)
		}
		if r := cli(t, "", "terminal", "list"); r.code != exitRefused || !strings.Contains(r.errOut, "sign-in of their own") {
			t.Errorf("a script: %+v", r)
		}
		p, _ := store.Get("work")
		code, said := answering(t, `web UI of`, hostOf(p.Server)+"/c0de", "terminal", "list")
		if token, _ := store.TerminalsToken("work"); code != want.code || token != want.kept || len(*calls) != want.signed || !strings.Contains(said, "/account/cli?for=terminals&name=") {
			t.Errorf("%s: %d, kept %s, %q\n%s", user, code, token, *calls, said)
		}
	}
	t.Setenv("PLATYPUS_TOKEN", "pat_y")
	t.Setenv("PLATYPUS_SERVER", "http://localhost:1")
	if code, said := answering(t, "sign-in", "", "terminal", "list"); code != exitRefused {
		t.Errorf("with a token: %d %s", code, said)
	}
}

// One shell: opened here and left, taken by the browser and taken back, and
// still there after a connection that broke.
func TestServerKeptTerminal(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	s.endTerminals(t)               // of a run that failed
	t.Setenv("SSH_CONNECTION", "x") // no browser
	before := s.recordings(t)
	it := startInTerminal(t, "terminal", s.host.Name, "--shell", "/bin/bash", "--keep")
	it.errOut.find(t, `Code from`)
	it.typeLine(t, s.code(t, "terminal-codes", `{"name":"platypus-cli in a test"}`))
	id := it.errOut.find(t, `Terminal (\w+) on `)
	it.typeLine(t, `here=1; printf '\033]2;a %s\007\033[?1049h' title; echo opened-$((40+2))`)
	it.out.find(t, `opened-42`)
	_, _ = it.screen.WriteString("\x1d\x1d\x1d")
	if code := it.exit(t); code != 0 || !strings.Contains(it.errOut.String(), "it goes on. To come back: platypus-cli terminal attach "+id) {
		t.Fatalf("left: %d, %s", code, it.errOut.String())
	}
	it.out.find(t, `\x1b\[\?1049l`) // the window is on its first screen again
	kept := decode[[]api.KeptTerminal](t, ok(t, "terminal", "list", "--json"))
	if len(kept) != 1 || !strings.HasPrefix(kept[0].ID, id) || kept[0].Host != s.host.Name || kept[0].DetachedAtMs == 0 || !kept[0].Mine {
		t.Fatalf("%+v", kept)
	}

	attached := func() *inTerminal {
		t.Helper()
		it := startInTerminal(t, "terminal", "attach", id)
		it.out.find(t, `opened-42`)
		return it
	}
	it = attached()
	browser, err := s.client.AttachTerminal(t.Context(), kept[0].ProjectID, kept[0].ID, 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	if code := it.exit(t); code != exitTaken || !strings.Contains(it.errOut.String(), "To take it back: platypus-cli terminal attach "+id) {
		t.Errorf("taken: %d, %s", code, it.errOut.String())
	}
	it = attached()
	var taken *platypus.TerminalError
	if _, err := io.Copy(io.Discard, browser); !errors.As(err, &taken) || taken.Code != endTaken {
		t.Errorf("the browser: %v", err)
	}
	it.stop()
	it.exit(t)
	it = attached()
	it.typeLine(t, "exit $((here+6))")
	if code := it.exit(t); code != 7 {
		t.Errorf("exit: %d, %s", code, it.errOut.String())
	}
	if r := cli(t, "", "terminal", "list"); r.code != 0 || !strings.Contains(r.errOut, "No open terminals.") {
		t.Errorf("list: %+v", r)
	}
	if n := s.recordings(t); n != before+1 {
		t.Errorf("%d recordings of it", n-before)
	}
	ok(t, "logout")
}

func (s *realServer) recordings(t *testing.T) int64 {
	t.Helper()
	project, err := s.client.ProjectID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.client.API().ListRecordings(t.Context(), project, nil)
	if err != nil {
		t.Fatal(err)
	}
	return page.Total
}

func (s *realServer) endTerminals(t *testing.T) {
	t.Helper()
	open, err := s.client.API().ListTerminals(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range open.Terminals {
		if err := s.client.API().CloseTerminal(t.Context(), x.ProjectID, x.ID); err != nil {
			t.Fatal(err)
		}
	}
}
