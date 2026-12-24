package cli

import (
	"encoding/json"
	"net/http"
	"os"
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

// signIn signs the CLI in, as a user does with the page of the web UI.
func (s *realServer) signIn(t *testing.T, args ...string) result {
	t.Helper()
	const wanted = `{"name":"platypus-cli in a test","scopes":["hosts:read","alerts:ack","inventory:read","hosts:exec","files:read","files:write","tunnels:open","plugins:manage"]}`
	ca, err := os.ReadFile(s.ca)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := newTransport(ca)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.address+"/api/v1/account/cli-codes", strings.NewReader(wanted))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.session)
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var code struct{ Code string }
	if err := json.NewDecoder(res.Body).Decode(&code); err != nil || code.Code == "" {
		t.Fatalf("no code: %d, %v", res.StatusCode, err)
	}
	r := cli(t, code.Code+"\n", append([]string{"login", s.address, "--ca", s.ca}, args...)...)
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
	if r := cli(t, "wrong\n", "login", s.address, "--ca", s.ca); r.code != exitRefused || !strings.Contains(r.errOut, "the code is wrong") {
		t.Errorf("a wrong code: %+v", r)
	}
	if r := cli(t, "x\n", "login", s.address); r.code != exitUnreachable || !strings.Contains(r.errOut, "--ca") {
		t.Errorf("a certificate that is not trusted: %+v", r)
	}
}

// Without a key store, and with a token that was made in the web UI.
func TestServerSignInWithAToken(t *testing.T) {
	s := useServer(t)
	keyring.MockInitWithError(os.ErrPermission)
	token, err := s.client.API().IssuePAT(t.Context(), &api.IssueAccountPATRequest{Name: "a token", Scopes: []string{"hosts:read"}})
	if err != nil {
		t.Fatal(err)
	}
	r := cli(t, token.Token+"\n", "login", s.address, "--ca", s.ca, "--token-stdin")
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
	if _, err := s.client.API().GetPAT(t.Context(), token.TokenID); err != nil {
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
	for _, args := range [][]string{{"alert", "show", "nothing"}, {"alert", "ack", "nothing"}} {
		if r := cli(t, "", args...); r.code != exitNotFound {
			t.Errorf("%v: %+v", args, r)
		}
	}
}
