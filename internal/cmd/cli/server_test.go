package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// realServer is a server with one agent on this computer: `task test --
// python` starts them and runs the tests that need them.
type realServer struct {
	address, ca, session string
	client               *platypus.Client // of the administrator
	host                 *platypus.Host
}

func useServer(t *testing.T) *realServer {
	t.Helper()
	s := &realServer{address: os.Getenv("PLATYPUS_URL"), ca: os.Getenv("PLATYPUS_CA"), session: os.Getenv("PLATYPUS_SESSION")}
	if s.address == "" {
		t.Skip("PLATYPUS_URL is not set: task test -- python")
	}
	home(t)
	ca, err := os.ReadFile(s.ca)
	if err != nil {
		t.Fatal(err)
	}
	if s.client, err = platypus.New(platypus.WithServer(s.address, s.session), platypus.WithCA(ca)); err != nil {
		t.Fatal(err)
	}
	for h, err := range s.client.Hosts(t.Context(), platypus.Filter{Status: "online"}) {
		if err != nil {
			t.Fatal(err)
		}
		s.host = h
	}
	if s.host == nil {
		t.Fatal("no host is online")
	}
	return s
}

// code gets a code from the page of the web UI for the command line.
func (s *realServer) code(t *testing.T, kind, wanted string) string {
	t.Helper()
	_, code := s.make(t, kind, wanted)
	return hostOf(s.address) + "/" + code
}

// make is the web UI making a token or a code: it says first who the user is.
func (s *realServer) make(t *testing.T, kind, wanted string) (token, code string) {
	t.Helper()
	ca, err := os.ReadFile(s.ca)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := newTransport(ca)
	if err != nil {
		t.Fatal(err)
	}
	var answer struct{ Confirmation, Token, Code string }
	ask := func(path, body string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.address+"/api/v1/account/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+s.session)
		req.Header.Set("X-Platypus-Confirmation", answer.Confirmation)
		res, err := (&http.Client{Transport: tr}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if err := json.NewDecoder(res.Body).Decode(&answer); err != nil || res.StatusCode >= 300 {
			t.Fatalf("%s: %d, %v", path, res.StatusCode, err)
		}
	}
	ask("confirm", `{"account_password":"`+os.Getenv("PLATYPUS_PASSWORD")+`"}`)
	ask(kind, wanted)
	return answer.Token, answer.Code
}

// signIn signs the CLI in, as a user does with the page of the web UI.
func (s *realServer) signIn(t *testing.T, args ...string) result {
	t.Helper()
	code := s.code(t, "cli-codes", `{"name":"platypus-cli in a test","scopes":["hosts:read","alerts:ack","inventory:read","hosts:exec","files:read","files:write","tunnels:open","plugins:manage"]}`)
	r := cli(t, code+"\n", append([]string{"login", s.address, "--ca", s.ca}, args...)...)
	if r.code != 0 {
		t.Fatalf("login: %+v", r)
	}
	return r
}

// tokens is how many tokens of signIn still work.
func (s *realServer) tokens(t *testing.T) int {
	t.Helper()
	n := 0
	res, err := s.client.API().ListPATs(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range res.Tokens {
		if !x.Revoked && x.Name == "platypus-cli in a test" {
			n++
		}
	}
	return n
}

func ok(t *testing.T, args ...string) string {
	t.Helper()
	r := cli(t, "", args...)
	if r.code != 0 {
		t.Fatalf("%v: %+v", args, r)
	}
	return r.out
}

func decode[T any](t *testing.T, text string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return v
}

func TestServerSignIn(t *testing.T) {
	s := useServer(t)
	before := s.tokens(t)
	r := s.signIn(t)
	if !strings.Contains(r.errOut, "as admin until") || !strings.Contains(r.errOut, "(the only one)") || r.out != "" {
		t.Errorf("login: %+v", r)
	}
	if out := ok(t, "status"); !strings.Contains(out, "admin") || !strings.Contains(out, "in the key store") {
		t.Errorf("status: %s", out)
	}
	s.signIn(t) // the token of the first sign-in ends
	if n := s.tokens(t); n != before+1 {
		t.Errorf("%d tokens, want %d", n, before+1)
	}
	s.signIn(t, "--profile", "second")
	list := decode[[]profileView](t, ok(t, "profile", "list", "--json"))
	if len(list) != 2 || !list[1].InUse || list[1].Name != "second" {
		t.Errorf("profiles: %+v", list)
	}
	ok(t, "profile", "use", list[0].Name)
	ok(t, "logout")
	ok(t, "logout", "--profile", "second")
	if n := s.tokens(t); n != before {
		t.Errorf("%d tokens after logout, want %d", n, before)
	}
	if r := cli(t, "", "status", "--json"); r.code != exitRefused || !strings.Contains(r.errOut, "unauthenticated") {
		t.Errorf("status after logout: %+v", r)
	}
	if r := cli(t, hostOf(s.address)+"/wrong\n", "login", s.address, "--ca", s.ca); r.code != exitRefused || !strings.Contains(r.errOut, "the code is wrong") {
		t.Errorf("a wrong code: %+v", r)
	}
	if r := cli(t, hostOf(s.address)+"/x\n", "login", s.address); r.code != exitUnreachable || !strings.Contains(r.errOut, "--ca") {
		t.Errorf("a certificate that is not trusted: %+v", r)
	}
}

// Without a key store, and with a token that was made in the web UI.
func TestServerSignInWithAToken(t *testing.T) {
	s := useServer(t)
	keyring.MockInitWithError(os.ErrPermission)
	token, _ := s.make(t, "pat", `{"name":"a token","scopes":["hosts:read"]}`)
	r := cli(t, token+"\n", "login", s.address, "--ca", s.ca, "--token-stdin")
	if r.code != 0 || !strings.Contains(r.errOut, "no key store") {
		t.Fatalf("login: %+v", r)
	}
	ok(t, "host", "list")
	if r := cli(t, "", "forward", "-D", "0", "--host", s.host.Name); r.code != exitRefused || !strings.Contains(r.errOut, "tunnels:open") {
		t.Errorf("without the permission: %+v", r)
	}
	if r := cli(t, "", "logout"); r.code != 0 || !strings.Contains(r.errOut, "still valid") {
		t.Errorf("logout: %+v", r)
	}
	id, _, _ := strings.Cut(token, ".")
	if _, err := s.client.API().GetPAT(t.Context(), id); err != nil {
		t.Errorf("the token: %v", err)
	}
}

func TestServerProjectsAndHosts(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	projects := decode[[]api.ProjectResponse](t, ok(t, "project", "list", "--json"))
	if len(projects) != 1 || projects[0].ID == "" {
		t.Fatalf("projects: %+v", projects)
	}
	ok(t, "project", "use", projects[0].Name)
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if p, err := store.Get(store.Current()); err != nil || p.Project != projects[0].ID || p.ProjectName != projects[0].Name {
		t.Errorf("profile: %+v, %v", p, err)
	}
	if r := cli(t, "", "project", "use", "nothing"); r.code != exitNotFound {
		t.Errorf("no project: %+v", r)
	}

	if out := ok(t, "host", "list", "--status", "online"); !strings.HasPrefix(out, "NAME") || !strings.Contains(out, s.host.Name) {
		t.Errorf("hosts: %s", out)
	}
	hosts := decode[[]api.HostResponse](t, ok(t, "host", "list", "--json", "-q", s.host.Name))
	if len(hosts) != 1 || hosts[0].ID != s.host.ID {
		t.Errorf("hosts: %+v", hosts)
	}
	if out := ok(t, "host", "list", "--json", "--tag", "no-such-tag"); strings.TrimSpace(out) != "[]" {
		t.Errorf("no hosts: %s", out)
	}
	if h := decode[api.HostResponse](t, ok(t, "host", "show", s.host.Name, "--json")); h.ID != s.host.ID || h.KernelVersion == "" {
		t.Errorf("host: %+v", h)
	}
	if out := ok(t, "host", "show", s.host.ID); !strings.Contains(out, s.host.AgentID) {
		t.Errorf("host: %s", out)
	}
	if r := cli(t, "", "host", "show", "nobody", "--json"); r.code != exitNotFound || !strings.Contains(r.errOut, "not_found") {
		t.Errorf("no host: %+v", r)
	}
}

func TestServerAlertsAndProblems(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	for _, args := range [][]string{
		{"alert", "list", "--state", "all", "--host", s.host.Name, "--json"},
		{"problem", "list", "--host", s.host.Name, "--severity", "critical,high", "--json"},
	} {
		decode[[]map[string]any](t, ok(t, args...))
	}
	ok(t, "alert", "list")
	ok(t, "problem", "list")
	for _, args := range [][]string{{"alert", "show", "nothing"}, {"alert", "ack", "nothing"}, {"alert", "take", "nothing"}, {"alert", "take", "--release", "nothing"}} {
		if r := cli(t, "", args...); r.code != exitNotFound {
			t.Errorf("%v: %+v", args, r)
		}
	}
}

func TestServerExec(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	name := s.host.Name
	for what, c := range map[string]struct {
		args        []string
		code        int
		out, errOut string // parts
	}{
		"one host":          {[]string{name, "--", "sh", "-c", "echo out; echo err >&2; exit 7"}, 7, "out\n", "err\n"},
		"a shell":           {[]string{name, "--shell", "--", "echo a | tr a b"}, 0, "b\n", ""},
		"flags of its own":  {[]string{name, "--", "echo", "--json", "--"}, 0, "--json --\n", ""},
		"no such program":   {[]string{name, "--", "/no/such"}, exitNotRun, "", "could not run"},
		"no such host":      {[]string{"nobody", "--", "true"}, exitNotRun, "", "not found"},
		"every host":        {[]string{"--all", "--yes", "--", "echo", "hi"}, 0, name + " | hi\n", "1 succeeded."},
		"it fails on some":  {[]string{"--all", "--yes", "--shell", "--", "echo x; exit 3"}, exitNotAll, name + " | x\n", "exit code 3"},
		"nobody to ask":     {[]string{"--all", "--", "true"}, exitUsage, "", "--yes: Run on 1 host of Default (" + hostOf(s.address) + "): true?"},
		"no host has it":    {[]string{"--tag", "no-such-tag", "--yes", "--", "true"}, exitNotFound, "", "none matches"},
		"an empty tag":      {[]string{"--tag", "role=", "--yes", "--", "true"}, exitUsage, "", "no value"},
		"no command":        {[]string{name}, exitUsage, "", "two dashes"},
		"raw of many":       {[]string{"--all", "--raw", "--", "true"}, exitUsage, "", "--raw is for"},
		"raw as JSON":       {[]string{name, "--json", "--raw", "--", "true"}, exitUsage, "", "--raw is for"},
		"no hosts":          {[]string{"--", "true"}, exitUsage, "", "no hosts"},
		"hosts and a tag":   {[]string{name, "--all", "--", "true"}, exitUsage, "", "in one way"},
		"the same host two": {[]string{name, s.host.ID, "--", "echo", "\x1b[31mred"}, 0, name + " | [31mred\n", "1 succeeded."},
	} {
		r := cli(t, "", append([]string{"exec"}, c.args...)...)
		if r.code != c.code || !strings.Contains(r.out, c.out) || c.out == "" && r.out != "" || !strings.Contains(r.errOut, c.errOut) {
			t.Errorf("%s: %+v", what, r)
		}
	}
	if out := ok(t, "exec", name, "--raw", "--shell", "--", `printf 'a\000\377\n'`); out != "a\x00\xff\n" {
		t.Errorf("every byte: %q", out)
	}
	if r := cli(t, "", "exec", name, "--shell", "--", `printf 'a\377\n'`); r.code != 0 || !strings.Contains(r.errOut, "--raw") {
		t.Errorf("bytes that are no text: %+v", r)
	}
	for _, raw := range [][]string{nil, {"--raw"}} {
		r := cli(t, "", append(append([]string{"exec", name}, raw...), "--shell", "--", "head -c 3000000 /dev/zero | tr '\\0' a")...)
		if r.code != exitNotRun || len(r.out) != 900<<10 || !strings.Contains(r.errOut, "900 KiB") || !strings.Contains(r.errOut, "cp") {
			t.Errorf("too long: %d, %d bytes, %s", r.code, len(r.out), r.errOut)
		}
	}
	got := decode[[]execResult](t, ok(t, "exec", name, "--json", "--", "echo", "hi"))
	if len(got) != 1 || got[0].Stdout != "hi\n" || got[0].State != "succeeded" || got[0].HostID != s.host.ID {
		t.Errorf("as JSON: %+v", got)
	}
}

func TestServerTasks(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	id := strings.TrimSpace(ok(t, "exec", "--all", "--yes", "--detach", "--shell", "--", "sleep 1; echo done; exit 4"))
	if r := cli(t, "", "task", "follow", id, "--json"); r.code != exitNotAll || decode[[]execResult](t, r.out)[0].ExitCode != 4 {
		t.Errorf("follow: %+v", r)
	}
	if got := decode[api.BulkTaskView](t, ok(t, "task", "show", id, "--json")); got.ID != id || got.State != "finished" || got.Selector != "all" {
		t.Errorf("show: %+v", got)
	}
	if out := ok(t, "task", "show", id); !strings.Contains(out, "1 failed") {
		t.Errorf("show: %s", out)
	}
	if r := cli(t, "", "task", "retry", id); r.code != exitNotAll || !strings.Contains(r.out, " | done") {
		t.Errorf("retry: %+v", r)
	}
	again := strings.TrimSpace(ok(t, "task", "retry", id, "--detach"))
	ok(t, "task", "cancel", again)
	if out := ok(t, "task", "list"); !strings.Contains(out, again) || !strings.Contains(out, id) {
		t.Errorf("list: %s", out)
	}
}

// The commands that the API reference shows.
func TestServerReference(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	project, err := s.client.ProjectID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.client.API().SetHostTag(t.Context(), project, s.host.ID, &api.SetHostTagBody{Key: "role", Value: new("web")}); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile("testdata/reference.sh")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	task := strings.TrimSpace(ok(t, "exec", "--all", "--yes", "--detach", "--", "false"))
	real := strings.NewReplacer("web-1", s.host.Name, "TASK", task)
	ran := 0
	for line := range strings.Lines(string(text)) {
		args := strings.Fields(real.Replace(line))
		if len(args) == 0 || args[0] != "platypus-cli" {
			continue
		}
		ran++
		want := []int{0}
		switch {
		case args[1] == "terminal": // needs a screen: TestTerminal has one
			want = []int{exitUsage}
		case slices.Contains(args, "ALERT"): // a new server has none
			want = []int{exitNotFound}
		case slices.Contains(args, "nginx") || args[1] == "task" && (args[2] == "follow" || args[2] == "retry"):
			want = []int{0, exitNotAll} // the command may fail on the host
		}
		if r := cli(t, "", args[1:]...); !slices.Contains(want, r.code) {
			t.Errorf("%s: %+v", line, r)
		}
	}
	if ran < 15 {
		t.Errorf("only %d commands", ran)
	}
}
