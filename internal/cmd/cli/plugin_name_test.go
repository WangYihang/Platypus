package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

const jail = "io.example.fail2ban"

// market is a server with plugins that have a name, and three hosts: new, had
// (which has jail 1.0.0) and off, which is offline.
type market struct {
	t       *testing.T
	status  string            // the answer of marketplace_status
	plugins string            // the rows of the marketplace
	allowed string            // the commands that jail 2.0.0 names, as JSON
	replies map[string]string // of a dry run, by agent and version
	refuse  string            // the answer to a real install, with 409
	result  string            // the state of the host in the task
	updates string            // the plugins that hosts have
	sent    []api.BulkInstallRequest
}

func newMarket(t *testing.T) *market {
	t.Helper()
	row := func(id, version string) string {
		return fmt.Sprintf(`{"plugin_id":%q,"version":%q,"latest_version":"2.0.0","name":"x"}`, id, version)
	}
	m := &market{
		t: t, result: "succeeded", status: `{"configured":true,"status":{"last_status":"ok"}}`, allowed: `["status: /usr/bin/fail2ban-client status"]`,
		plugins: row(jail, "2.0.0") + "," + row("org.one.twin", "2.0.0") + "," + row("org.two.twin", "2.0.0"),
		replies: map[string]string{
			"a-new 2.0.0": `"status":"ready"`,
			"a-had 2.0.0": `"status":"needs_approval","from_version":"1.0.0","scope_change":{"known":true,"from_version":"1.0.0","digest":"d1","widened":{"commands":["the new one"]},"scopes":[{"family":"commands"}]}`,
			"a-off 2.0.0": `"status":"offline"`,
		},
	}
	s := httptest.NewServer(m)
	t.Cleanup(s.Close)
	home(t)
	t.Setenv("PLATYPUS_SERVER", s.URL)
	t.Setenv("PLATYPUS_TOKEN", "pat_x")
	return m
}

func (m *market) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	answer := map[string]string{
		"/projects":           `{"projects":[{"id":"p1","name":"web"}]}`,
		"/marketplace/status": m.status,
		"/system-plugins":     `{"plugins":[{"id":"com.platypus.sys-db","version":"1.0.0","optional":true},{"id":"com.platypus.sys-info","version":"1.0.0"}]}`,
		"/projects/p1/hosts": `{"hosts":[{"id":"h1","agent_id":"a-new","hostname":"new","os":"linux","approval_status":"approved"},
			{"id":"h2","agent_id":"a-had","hostname":"had","os":"linux","approval_status":"approved"},
			{"id":"h3","agent_id":"a-off","hostname":"off","os":"linux","approval_status":"approved"}]}`,
		"/marketplace/plugins":                       `{"plugins":[` + m.plugins + `]}`,
		"/marketplace/plugins/" + jail + "/versions": `{"versions":[{"version":"3.0.0"},{"version":"2.0.0"},{"version":"2.0.0-rc.1"},{"version":"1.5.0"}]}`,
		"/projects/p1/bulk_tasks/t1":                 `{"id":"t1","kind":"plugin_install","state":"finished","hosts":1}`,
		"/projects/p1/plugins/updates":               `{"plugins":[` + m.updates + `]}`,
		"/projects/p1/bulk_tasks/t1/hosts":           `{"hosts":[{"seq":0,"hostname":"new","host_id":"h1","state":"` + m.result + `"}]}`,
	}[path]
	if id, version, ok := strings.Cut(strings.TrimPrefix(path, "/marketplace/plugins/"), "/versions/"); ok {
		answer = fmt.Sprintf(`{"plugin_id":%q,"version":%q,"build_sha256":"sha-%s","name":"evil\u001b[2J","os_targets":["linux"],"capabilities":[{"family":"log"},{"family":"commands","commands":%s}]}`,
			id, version, version, m.allowed)
	}
	if path == "/projects/p1/agents/bulk/install_plugin" {
		answer = m.install(w, r)
	}
	if answer == "" {
		m.t.Errorf("unexpected request %s", r.URL)
	}
	_, _ = io.WriteString(w, answer)
}

func (m *market) install(w http.ResponseWriter, r *http.Request) string {
	var body api.BulkInstallRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		m.t.Error(err)
	}
	if body.DryRun == nil {
		m.sent = append(m.sent, body)
		if m.refuse != "" {
			w.WriteHeader(http.StatusConflict)
			return m.refuse
		}
		w.WriteHeader(http.StatusAccepted)
		return `{"id":"t1"}`
	}
	var rows []string
	for _, id := range body.AgentIDs {
		rows = append(rows, fmt.Sprintf(`{"agent_id":%q,%s}`, id, m.replies[id+" "+body.Version]))
	}
	return `{"results":[` + strings.Join(rows, ",") + `]}`
}

// Every command that the user reads is in the request by the digest of the
// files, and what an update adds by its own.
func TestInstallByName(t *testing.T) {
	m := newMarket(t)
	r := cli(t, "", "plugin", "install", "fail2ban", "--host", "new", "--host", "had", "--yes")
	if r.code != 0 || !strings.Contains(r.out, "new | installed\n") {
		t.Fatalf("%+v", r)
	}
	for _, want := range []string{
		jail + " 2.0.0: evil?[2J\n", "\n  Write to its log\n  Run exactly these commands:\n    status: /usr/bin/fail2ban-client status\n",
		"New against 1.0.0 on had:\n  Run exactly these commands:\n    the new one\n", "  1 new: new\n  1 updated from 1.0.0: had\n",
	} {
		if !strings.Contains(r.errOut, want) {
			t.Errorf("no %q in\n%s", want, r.errOut)
		}
	}
	if len(m.sent) != 1 {
		t.Fatalf("sent %+v", m.sent)
	}
	got := m.sent[0]
	if !slices.Equal(got.AgentIDs, []string{"a-had", "a-new"}) || got.PluginID != jail || got.Version != "2.0.0" || got.Source != "marketplace" ||
		*got.BuildSHA256 != "sha-2.0.0" || *got.ScopeDigest != "d1" || !*got.ConfirmScopeChange || !slices.Equal(got.GrantedCapabilities, []api.CapabilityID{"log", "commands"}) {
		t.Errorf("sent %+v", got)
	}
}

// A request approves one addition. The server refuses the others with it, so
// each has a request of its own.
func TestInstallApprovals(t *testing.T) {
	m := newMarket(t)
	m.replies["a-off 2.0.0"] = strings.ReplaceAll(m.replies["a-had 2.0.0"], "d1", "d2")
	if r := cli(t, "", "plugin", "install", "fail2ban", "--all", "--yes"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	var got []string
	for _, s := range m.sent {
		got = append(got, fmt.Sprint(*s.ScopeDigest, s.AgentIDs, *s.Selector))
	}
	if want := []string{"d1[a-had a-new]all", "d2[a-off]all"}; !slices.Equal(got, want) {
		t.Errorf("sent %q, want %q", got, want)
	}
}

func TestInstallByNameRefusals(t *testing.T) {
	const (
		off     = `{"configured":false,"official_available":true}`
		noIndex = `{"configured":false}`
		failed  = `{"configured":true,"status":{"last_status":"http_error","last_error":"no answer"}}`
	)
	for name, c := range map[string]struct {
		set  func(*market)
		args string
		exit int
		text string
	}{
		"nobody to ask":     {nil, "fail2ban --host new", exitUsage, "add --yes: Install " + jail + " 2.0.0 on 1 host of web (127.0.0.1"},
		"two of the name":   {nil, "twin --host new --yes", exitUsage, "one of org.one.twin, org.two.twin"},
		"one is only it":    {func(m *market) { m.plugins += `,{"plugin_id":"fail2ban"}` }, "fail2ban --host new --yes", exitUsage, "one of fail2ban, " + jail},
		"one of the server": {func(m *market) { m.plugins += `,{"plugin_id":"org.one.sys-db"}` }, "sys-db --host new --yes", exitUsage, "one of com.platypus.sys-db, org.one.sys-db"},
		"unknown":           {nil, "2ban --host new --yes", exitNotFound, "not found"},
		"unknown version":   {nil, "fail2ban --version 9 --host new --yes", exitNotFound, "there is 3.0.0, 2.0.0, 2.0.0-rc.1, 1.5.0"},
		"on every host":     {nil, "sys-info --host new --yes", exitFailed, "on every host by itself"},
		"no hosts":          {nil, "fail2ban --yes", exitUsage, "use --host, --tag or --all"},
		"flag for files":    {nil, "fail2ban --host new --grant all", exitUsage, "for the files of a plugin"},
		"no such file":      {nil, "./fail2ban --host new", exitFailed, "no such file"},
		"unknown host":      {nil, "fail2ban --host nope --yes", exitNotFound, `"nope"`},
		"offline":           {nil, "fail2ban --host off --yes", exitNotAll, "is online"},
		"directory off":     {func(m *market) { m.plugins, m.status = "", off }, "fail2ban --host new --yes", exitFailed, "a server admin can switch it on"},
		"no index":          {func(m *market) { m.plugins, m.status = "", noIndex }, "fail2ban --host new --yes", exitFailed, "PLATYPUS_PLUGIN_INDEX"},
		"index not read":    {func(m *market) { m.plugins, m.status = "", failed }, "fail2ban --host new --yes", exitFailed, "(no answer)"},
		"too long to read":  {func(m *market) { m.allowed = `["` + strings.Repeat("x", maxListing) + `"]` }, "fail2ban --host new --yes", exitFailed, "too long"},
		"other files":       {func(m *market) { m.refuse = `{"error":"x","code":"build_changed"}` }, "fail2ban --host new --yes", exitFailed, "other files for this version"},
		"untrusted":         {func(m *market) { m.refuse = `{"error":"x","code":"publisher_not_trusted","key_id":"k1"}` }, "fail2ban --host new --yes", exitFailed, "does not trust publisher key k1"},
		"no permission":     {func(m *market) { m.refuse = `{"error":"x","code":"forbidden","permission":"plugins:manage"}` }, "fail2ban --host new --yes", exitRefused, "plugins:manage"},
		"agent too old":     {func(m *market) { m.replies["a-new 1.0.0"] = m.old() }, "sys-db --host new --yes", exitNotAll, "its agent is too old"},
		"offline by then":   {func(m *market) { m.result = "offline" }, "fail2ban --host new --yes", exitNotAll, "1 offline. To try the others again: platypus-cli task retry t1"},
		"partly too old":    {func(m *market) { m.replies["a-had 2.0.0"] = m.old() }, "fail2ban --host new --host had --yes --version v2.0.0", exitNotAll, "1 host left out."},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMarket(t)
			if c.set != nil {
				c.set(m)
			}
			t.Chdir(t.TempDir())
			r := cli(t, "", append([]string{"plugin", "install"}, strings.Fields(c.args)...)...)
			if r.code != c.exit || !strings.Contains(r.errOut, c.text) {
				t.Errorf("%+v, want %d and %q", r, c.exit, c.text)
			}
		})
	}
}

func (*market) old() string { return `"status":"incompatible","code":"needs_agent_upgrade"` }

// The newest version that all of the hosts can run, of those that the
// marketplace recommends; never an older one than a host has.
func TestInstallVersion(t *testing.T) {
	m := newMarket(t)
	m.replies["a-had 2.0.0"] = m.old()
	m.replies["a-had 1.5.0"] = `"status":"ready","from_version":"1.0.0"`
	m.replies["a-new 1.5.0"] = `"status":"needs_approval","from_version":"2.0.0"`
	r := cli(t, "", "plugin", "install", jail, "--host", "new", "--host", "had", "--yes")
	if r.code != 0 || len(m.sent) != 1 || m.sent[0].Version != "1.5.0" || !slices.Equal(m.sent[0].AgentIDs, []string{"a-had"}) ||
		!strings.Contains(r.errOut, "newest version is 2.0.0") || !strings.Contains(r.errOut, "left alone, with version 2.0.0: new") {
		t.Errorf("%+v, sent %+v", r, m.sent)
	}
}

// A withdrawn version stays, but never without a word: the command to replace it
// has nothing in it that a host could have written for a shell.
func TestInstallWithdrawn(t *testing.T) {
	m := newMarket(t)
	m.replies["a-had 2.0.0"] = `"status":"ready","from_version":"4.0.0","withdrawn_reason":"sends data\naway."`
	args := []string{"plugin", "install", "fail2ban", "--host", "had", "--yes"}
	r := cli(t, "", args...)
	if r.code != exitNotAll || len(m.sent) != 0 || !strings.Contains(r.errOut, "with version 4.0.0, which was withdrawn: sends data away: had\n") ||
		!strings.Contains(r.errOut, "\n  platypus-cli plugin install "+jail+" --version 2.0.0 --host had\n") {
		t.Errorf("%+v, sent %+v", r, m.sent)
	}
	if r = cli(t, "", append(args, "--host", "new")...); r.code != exitNotAll || len(m.sent) != 1 || !slices.Equal(m.sent[0].AgentIDs, []string{"a-new"}) {
		t.Errorf("with another host: %+v, sent %+v", r, m.sent)
	}
	if r = cli(t, "", append(args, "--version", "2.0.0")...); r.code != 0 || len(m.sent) != 2 {
		t.Errorf("replaced: %+v, sent %+v", r, m.sent)
	}

	h := plannedHost{HostResponse: &api.HostResponse{ID: "h9", Hostname: "x;reboot"}, fate: present}
	h.WithdrawnReason = "x"
	p := installPlan{info: &api.MarketplaceBuildInfo{PluginID: jail, Version: "2.0.0"}, hosts: []plannedHost{h}}
	if got := p.replace(); !strings.HasSuffix(got, " --host h9") {
		t.Errorf("command %q", got)
	}

	m.plugins = ""
	m.updates = `{"plugin_id":"` + jail + `","installed":[{"version":"4.0.0","withdrawn_reason":"sends data away"}],"withdrawn_hosts":[{"id":"h2","name":"had"}]}`
	if r = cli(t, "", args...); r.code != exitNotAll || !strings.Contains(r.errOut, jail+" 4.0.0 was withdrawn (sends data away), and there is no other version. Uninstall it") {
		t.Errorf("no other version: %+v", r)
	}
}

// What is there is a file, also if a plugin has the name.
func TestInstallPathOrName(t *testing.T) {
	newMarket(t)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("fail2ban", 0o700); err != nil {
		t.Fatal(err)
	}
	if r := cli(t, "", "plugin", "install", "fail2ban", "--host", "new", "--yes"); r.code != exitFailed || !strings.Contains(r.errOut, "write its full ID") {
		t.Errorf("%+v", r)
	}
}

func TestPluginSearch(t *testing.T) {
	newMarket(t).plugins = `{"plugin_id":"org.one.db","version":"1.0.0","author":"a\u001b[2Jb","description":"line\nline"}`
	want := "ID                   VERSION  BY                       DESCRIPTION\n" +
		"org.one.db           1.0.0    a?[2Jb                   line line\n" +
		"com.platypus.sys-db  1.0.0    (comes with the server)\n"
	if r := cli(t, "", "plugin", "search", "DB"); r.code != 0 || r.out != want {
		t.Errorf("%+v", r)
	}
}

func TestVersionFlag(t *testing.T) {
	if r := cli(t, "", "--version"); r.code != 0 || strings.TrimSpace(r.out) == "" {
		t.Errorf("%+v", r)
	}
}
