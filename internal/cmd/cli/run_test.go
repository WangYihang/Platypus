package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
)

// result is what a command did.
type result struct {
	code        int
	out, errOut string
}

// home gives the test a computer of its own: no profiles, an empty key store.
func home(t *testing.T) {
	t.Helper()
	keyring.MockInit()
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	for _, name := range []string{"PROFILE", "SERVER", "TOKEN", "PROJECT", "CA"} {
		t.Setenv("PLATYPUS_"+name, "")
	}
}

// cli runs a command with in as its input, and nobody at a terminal.
func cli(t *testing.T, in string, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(&runContext{Context: t.Context(), in: strings.NewReader(in), out: &out, errOut: &errOut}, args)
	return result{code, out.String(), errOut.String()}
}

// apiServer answers every request with status and body, and with the project
// p1 for the list of projects.
func apiServer(t *testing.T, status int, body string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/projects" {
			_, _ = io.WriteString(w, `{"projects":[{"id":"p1","name":"web"}]}`)
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestExitCodes(t *testing.T) {
	refused := func(status int, code string) string {
		return apiServer(t, status, `{"error":"no \u001b[31mbecause","code":"`+code+`"}`)
	}
	for name, c := range map[string]struct {
		server string
		args   []string // of forward
		exit   int
		code   string
		text   string
	}{
		"unknown flag":    {"http://localhost", []string{"--nope"}, exitUsage, "usage", "unknown flag"},
		"wrong value":     {"http://localhost", []string{"-D", "x"}, exitUsage, "usage", "no port"},
		"server":          {"http://example.com", []string{"-D", "0"}, exitUsage, "usage", "https://"},
		"unauthenticated": {refused(401, "unauthenticated"), []string{"-D", "0"}, exitRefused, "unauthenticated", "platypus-cli login"},
		"account":         {refused(403, "session_required"), []string{"-D", "0"}, exitRefused, "session_required", "because"},
		"forbidden":       {refused(403, "forbidden"), []string{"-D", "0"}, exitRefused, "forbidden", "no ?[31mbecause"},
		"not found":       {refused(404, "not_found"), []string{"-D", "0"}, exitNotFound, "not_found", "because"},
		"no project":      {refused(404, "not_found"), []string{"-D", "0", "--project", "x"}, exitNotFound, "not_found", `"x"`},
		"offline":         {refused(404, "offline"), []string{"-D", "0"}, exitNotAll, "offline", "because"},
		"conflict":        {refused(409, "conflict"), []string{"-D", "0"}, exitFailed, "conflict", "because"},
		"a proxy":         {apiServer(t, 502, "<html>"), []string{"-D", "0"}, exitUnreachable, "", "HTTP status 502"},
		"nobody there":    {"http://127.0.0.1:1", []string{"-D", "0"}, exitUnreachable, "unreachable", "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			home(t)
			t.Setenv("PLATYPUS_TOKEN", "pat_x")
			r := cli(t, "", append([]string{"forward", "--host", "h", "--server", c.server}, c.args...)...)
			if r.code != c.exit || !strings.Contains(r.errOut, c.text) || r.out != "" {
				t.Errorf("%+v, want %d and %q", r, c.exit, c.text)
			}
		})
	}
}

// With --json an error is an object, even if the command line is wrong.
func TestErrorAsJSON(t *testing.T) {
	for _, args := range [][]string{{"--json"}, {"nothing", "--json"}} {
		r := cli(t, "", args...)
		var e struct{ Error, Code string }
		if err := json.Unmarshal([]byte(r.errOut), &e); err != nil || e.Code != "usage" || e.Error == "" || r.code != exitUsage {
			t.Errorf("%v: %+v, %v", args, r, err)
		}
	}
	if wantsJSON([]string{"exec", "web-1", "--", "x", "--json"}) {
		t.Error("the flag of another program counts")
	}
}

// A script with a variable that is not set must not work somewhere else.
func TestEmptyFlag(t *testing.T) {
	home(t)
	t.Setenv("PLATYPUS_SERVER", apiServer(t, 200, `{"hosts":[]}`))
	t.Setenv("PLATYPUS_TOKEN", "pat_x")
	for _, flag := range []string{"--project", "--profile", "--server", "--token"} {
		if r := cli(t, "", "host", "list", flag, ""); r.code != exitUsage || !strings.Contains(r.errOut, "empty") {
			t.Errorf("%s: %+v", flag, r)
		}
	}
	if r := cli(t, "", "host", "list"); r.code != 0 {
		t.Errorf("empty variables: %+v", r)
	}
}

// Which server and token a command uses.
func TestConnection(t *testing.T) {
	home(t)
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	for name, server := range map[string]string{"b": "https://b.example.com", "a": "https://a.example.com"} {
		if _, err := store.SignIn(name, profile.Profile{Server: server, Project: "of-" + name}, "pat_"+name); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Use("a"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		c    connection
		want string // server, token and project, or a part of the error
	}{
		"in use":              {connection{}, "https://a.example.com pat_a of-a"},
		"by name":             {connection{Profile: "b"}, "https://b.example.com pat_b of-b"},
		"unknown":             {connection{Profile: "c"}, "no such profile"},
		"another project":     {connection{Project: "x"}, "https://a.example.com pat_a x"},
		"same server":         {connection{Server: "https://A.example.com/"}, "https://a.example.com pat_a of-a"},
		"another server":      {connection{Server: "https://c.example.com"}, "https://c.example.com  "},
		"profile of another":  {connection{Profile: "b", Server: "https://c.example.com"}, "is for https://b.example.com"},
		"all given":           {connection{Server: "https://c.example.com", Token: "pat_c"}, "https://c.example.com pat_c "},
		"all given, same one": {connection{Server: "https://a.example.com", Token: "pat_c"}, "https://a.example.com pat_c "},
		"token alone":         {connection{Token: "pat_c"}, "PLATYPUS_SERVER"},
	} {
		got := ""
		if a, err := c.c.account(); err != nil {
			got = err.Error()
		} else {
			got = a.server + " " + a.token + " " + a.project
		}
		if got != c.want && (strings.HasPrefix(c.want, "https://") || !strings.Contains(got, c.want)) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A sign-in that is named is used, or the command says why not.
func TestProfileWithATokenOrAnotherServer(t *testing.T) {
	home(t)
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	server := apiServer(t, http.StatusOK, `{"hosts":[]}`)
	if _, err := store.SignIn("work", profile.Profile{Server: server}, "pat_work"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		server, token, profile string
		args                   []string
		exit                   int
		text                   string
	}{
		"nothing else":              {"", "", "", []string{"--profile", "work"}, 0, ""},
		"its own server":            {server, "", "", []string{"--profile", "work"}, 0, ""},
		"a token":                   {server, "pat_x", "", []string{"--profile", "work"}, exitUsage, "PLATYPUS_TOKEN"},
		"another server":            {"https://b.example", "", "", []string{"--profile", "work"}, exitUsage, "PLATYPUS_SERVER"},
		"a token, all of it in env": {server, "pat_x", "work", nil, 0, ""},
	} {
		t.Setenv("PLATYPUS_SERVER", c.server)
		t.Setenv("PLATYPUS_TOKEN", c.token)
		t.Setenv("PLATYPUS_PROFILE", c.profile)
		if r := cli(t, "", append([]string{"host", "list"}, c.args...)...); r.code != c.exit || !strings.Contains(r.errOut, c.text) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
