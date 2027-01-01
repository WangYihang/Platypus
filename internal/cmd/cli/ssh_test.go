package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
)

const sshInclude = "Include " + sshOwnFile

// sshServer has hosts, {hostname, alias} each, and answers ssh with open.
func sshServer(t *testing.T, open http.HandlerFunc, hosts ...[2]string) string {
	t.Helper()
	type host struct {
		ID             string `json:"id"`
		AgentID        string `json:"agent_id"`
		Hostname       string `json:"hostname"`
		PrimaryAlias   string `json:"primary_alias"`
		ApprovalStatus string `json:"approval_status"`
	}
	rows := []host{}
	for i, h := range hosts {
		id := string(rune('a' + i))
		rows = append(rows, host{"h" + id, "agent-" + id, h[0], h[1], "approved"})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/projects", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"projects":[{"id":"p1","name":"web"},{"id":"p2","name":"shop"}]}`)
	})
	for _, p := range []string{"p1", "p2"} {
		mux.HandleFunc("/api/v1/projects/"+p+"/hosts", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"hosts": rows})
		})
	}
	if open != nil {
		mux.HandleFunc("/api/v1/projects/p1/agents/agent-a/ssh/ws", open)
	}
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL
}

// sshHome is a home with the profile "a sign-in" for server and the project
// p1. It returns its folder .ssh.
func sshHome(t *testing.T, server string) string {
	t.Helper()
	home(t)
	dir, err := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		dir = t.TempDir()
		t.Setenv("USERPROFILE", dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SignIn("a sign-in", profile.Profile{Server: server, Project: "p1"}, "pat_x"); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, ".ssh")
}

// hostLines are the names in our file, one line for each project.
func hostLines(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	for line := range strings.Lines(read(t, filepath.Join(dir, sshOwnFile))) {
		if names, ok := strings.CutPrefix(line, "Host "); ok {
			if names = strings.TrimSpace(names); !slices.Contains(out, names) { // each is there twice
				out = append(out, names)
			}
		}
	}
	return strings.Join(out, " | ")
}

func TestSSHSetup(t *testing.T) {
	dir := sshHome(t, sshServer(t, nil, [][2]string{
		{"web-01", ""}, {"ip-10-0-0-7", "db.main"}, {"mine", ""}, {"included", ""}, {"twice", ""}, {"twice", ""},
		{"other", "same"}, {"same", ""},
		{"-oProxyCommand=x", ""}, {"a b", ""}, {"*", ""}, {"x\nHost y", ""}, {"$(id)", ""}, {"%h", ""}, {"名字", ""},
	}...))
	config := filepath.Join(dir, "config")
	const own = "# my own\nInclude conf.d/*\nhost = mine \"quoted\" *.example.com\n  User me\n"
	write(t, config, own)
	write(t, filepath.Join(dir, "conf.d", "work"), "Host included\n")

	r := cli(t, "", "ssh", "setup")
	if r.code != 0 || !strings.Contains(r.errOut, "has 2 hosts of the project now. Try: ssh db.main") {
		t.Fatalf("%+v", r)
	}
	for _, left := range []string{
		"mine (your SSH configuration has this name already)", "included (your SSH", "twice (two hosts have this name)", "same (two hosts",
		`"-oProxyCommand=x" (ssh cannot take this name)`, `"a b" (ssh`, `"*" (ssh`, `"x\nHost y" (ssh`, `"$(id)" (ssh`, `"%h" (ssh`, `"名字" (ssh`, "--prefix",
	} {
		if !strings.Contains(r.errOut, left) {
			t.Errorf("does not say %s: %s", left, r.errOut)
		}
	}
	if got := hostLines(t, dir); got != "db.main web-01" {
		t.Errorf("names: %s", got)
	}
	if got := read(t, config); got != sshInclude+"\n"+own {
		t.Errorf("config: %s", got)
	}

	// Again, it is the same.
	before := read(t, filepath.Join(dir, sshOwnFile))
	if r := cli(t, "", "ssh", "setup"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if read(t, filepath.Join(dir, sshOwnFile)) != before || read(t, config) != sshInclude+"\n"+own {
		t.Error("the second time changed something")
	}

	// Another project keeps this one, and needs names of its own.
	if r := cli(t, "", "ssh", "setup", "--project", "p2"); r.code != 0 || !strings.Contains(r.errOut, "web-01 (another project has it)") {
		t.Errorf("%+v", r)
	}
	if got := hostLines(t, dir); got != "db.main web-01" {
		t.Errorf("names: %s", got)
	}
	if r := cli(t, "", "ssh", "setup", "--project", "p2", "--prefix", "shop-"); r.code != 0 {
		t.Errorf("%+v", r)
	}
	if got := hostLines(t, dir); got != "db.main web-01 | shop-db.main shop-included shop-mine shop-web-01" {
		t.Errorf("names: %s", got)
	}

	if r := cli(t, "", "ssh", "setup", "--remove"); r.code != 0 {
		t.Errorf("%+v", r)
	}
	if got := read(t, config); got != own {
		t.Errorf("config after --remove: %s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, sshOwnFile)); !os.IsNotExist(err) {
		t.Error("our file is still there")
	}
	if r := cli(t, "", "ssh", "setup", "--remove"); r.code != 0 {
		t.Errorf("removed twice: %+v", r)
	}
}

// ssh knows small letters from capitals, and people do not.
func TestSSHSetupInSmallLetters(t *testing.T) {
	dir := sshHome(t, sshServer(t, nil, [][2]string{
		{"WIN-01", ""}, {"DESKTOP-7", "Till"}, {"MINE", ""}, {"WEB", ""}, {"web", ""}, {"Two", ""}, {"TWO", ""}, {"x1", "Db"}, {"db", "y"},
	}...))
	write(t, filepath.Join(dir, "config"), "Host mine\n")
	if r := cli(t, "", "ssh", "setup"); r.code != 0 || !strings.Contains(r.errOut, "has 9 hosts of the project now. Try: ssh Db") {
		t.Fatalf("%+v", r)
	}
	if got := hostLines(t, dir); got != "Db MINE TWO Till Two WEB WIN-01 web y till win-01" {
		t.Errorf("names: %s", got)
	}
	if r := cli(t, "", "ssh", "setup", "--prefix", "Shop-"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if got := hostLines(t, dir); !strings.HasSuffix(got, " Shop-mine Shop-till Shop-win-01") {
		t.Errorf("names: %s", got)
	}
}

// The configuration can be a link into a repository, which stays one.
func TestSSHSetupKeepsALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	dir := sshHome(t, sshServer(t, nil, [2]string{"web-01"}))
	target := filepath.Join(t.TempDir(), "ssh_config")
	write(t, target, "Host mine\n")
	write(t, filepath.Join(dir, "x"), "")
	if err := errors.Join(os.Symlink(target, filepath.Join(dir, "config")), os.Chmod(target, 0o640)); err != nil { //nolint:gosec // G302: must stay
		t.Fatal(err)
	}
	if r := cli(t, "", "ssh", "setup"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if got := read(t, target); got != sshInclude+"\nHost mine\n" {
		t.Errorf("the file: %s", got)
	}
	if info, err := os.Lstat(filepath.Join(dir, "config")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("no link any more: %v, %v", info, err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("mode: %v, %v", info, err)
	}
}

func TestSSHSetupRefuses(t *testing.T) {
	server := sshServer(t, nil, [2]string{"web-01"})
	dir := sshHome(t, server)
	for _, prefix := range []string{"-x", "a b", "*"} {
		if r := cli(t, "", "ssh", "setup", "--prefix="+prefix); r.code != exitUsage {
			t.Errorf("prefix %q: %+v", prefix, r)
		}
	}
	t.Setenv("PLATYPUS_SERVER", server)
	t.Setenv("PLATYPUS_TOKEN", "pat_y")
	if r := cli(t, "", "ssh", "setup"); r.code != exitUsage || !strings.Contains(r.errOut, "platypus-cli login") {
		t.Errorf("a token of the environment: %+v", r)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("it wrote something")
	}
}

// A server must not write lines of its own into the file.
func TestSSHSetupRefusesTheProject(t *testing.T) {
	for _, id := range []string{"p1\n  ProxyCommand touch /tmp/x", "$(id)", "a b", `a"b`, "-x", ""} {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/projects", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"projects": []map[string]string{{"id": id, "name": "p1"}}})
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"hosts":[{"id":"h1","agent_id":"a1","hostname":"web-01","primary_alias":"web-01","approval_status":"approved"}]}`)
		})
		s := httptest.NewServer(mux)
		dir := sshHome(t, s.URL)
		if r := cli(t, "", "ssh", "setup"); r.code == 0 {
			t.Errorf("project %q: %+v", id, r)
		} else if id != "" && !strings.Contains(r.errOut, "SSH configuration cannot have") {
			t.Errorf("project %q: refused with %q", id, r.errOut)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("project %q: it wrote something", id)
		}
		s.Close()
	}
}

// OpenSSH reads our file as meant.
func TestSSHReadsTheFile(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("needs ssh")
	}
	dir := sshHome(t, sshServer(t, nil, [2]string{"web-01"}))
	if r := cli(t, "", "ssh", "setup", "--prefix", "shop-"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	for _, c := range [][3]string{{"", "platypus", "--user=platypus"}, {"platypus@", "platypus", "--user=platypus"}, {"root@", "root", "--other-user"}} {
		out, err := exec.CommandContext(t.Context(), ssh, "-F", filepath.Join(dir, sshOwnFile), "-G", c[0]+"shop-web-01").CombinedOutput() //nolint:gosec // G204: ssh
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		for _, want := range []string{"\nuser " + c[1] + "\n", "\nstricthostkeychecking false\n", "\nuserknownhostsfile " + os.DevNull + "\n", " --project=p1 --prefix=shop- " + c[2] + " %n\n"} {
			if !strings.Contains(strings.ReplaceAll("\n"+string(out), "\r", ""), want) {
				t.Errorf("%s: no %q in %s", c[0], want, out)
			}
		}
	}
}

func TestSSHProxy(t *testing.T) {
	var asked string
	accept := func(end func(*websocket.Conn)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			asked = r.Header.Get("Authorization") + " as " + r.URL.Query().Get("user")
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = ws.CloseNow() }()
			_, data, _ := ws.Read(r.Context())
			_ = ws.Write(r.Context(), websocket.MessageBinary, append([]byte("got "), data...))
			end(ws)
		}
	}
	for name, c := range map[string]struct {
		open http.HandlerFunc
		exit int
		text string
	}{
		"ended by ssh": {accept(func(ws *websocket.Conn) { _, _, _ = ws.Read(t.Context()) }), 0, ""},
		"ended":        {accept(func(ws *websocket.Conn) { _ = ws.Close(websocket.StatusNormalClosure, "") }), 0, ""},
		"turned off":   {accept(func(ws *websocket.Conn) { _ = ws.Close(endAccess, "turned_off") }), exitRefused, "a project admin turned ssh off"},
		"link lost":    {accept(func(ws *websocket.Conn) { _ = ws.Close(endLinkLost, "link_lost") }), exitNotAll, "the host is not connected"},
		"refused": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"the agent of this host is too old for ssh: upgrade the agent","code":"needs_agent_upgrade"}`)
		}, exitFailed, "upgrade the agent"},
	} {
		t.Run(name, func(t *testing.T) {
			typed, server, given, as := "web-01", "web-01", "--user=platypus", "platypus"
			if name == "ended" {
				server, given, as = "WEB-01", "--other-user", "another user"
			}
			sshHome(t, sshServer(t, c.open, [2]string{server}))
			in, ssh := io.Pipe()
			go func() { _, _ = io.WriteString(ssh, "SSH-2.0-x") }()
			var out, errOut strings.Builder
			seen := writerFunc(func(p []byte) (int, error) {
				if name == "ended by ssh" {
					_ = ssh.Close()
				}
				return out.Write(p)
			})
			code := run(&runContext{Context: t.Context(), in: in, out: seen, errOut: &errOut},
				[]string{"ssh", "proxy", "--prefix=shop-", given, "shop-" + typed})
			if code != c.exit || !strings.Contains(errOut.String(), c.text) || c.text == "" && errOut.Len() > 0 {
				t.Errorf("%d %s, want %d %s", code, errOut.String(), c.exit, c.text)
			}
			if name != "refused" && (out.String() != "got SSH-2.0-x" || asked != "Bearer pat_x as "+as) {
				t.Errorf("%q, asked %s", out.String(), asked)
			}
		})
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// The file is what it was before pkg/ssh/sshconfig, also with sections that are
// there already, and the same that an old file is brought into.
func TestSSHSetupWritesTheSameFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the quotes are others there, see pkg/ssh/sshconfig")
	}
	server := sshServer(t, nil, [][2]string{{"WIN-01", ""}, {"web-01", ""}, {"x1", "db.main"}}...)
	dir := sshHome(t, server)
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SignIn("it's 100% & $x", profile.Profile{Server: server, Project: "p1"}, "pat_x"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--profile", "a sign-in"},
		{"--profile", "a sign-in", "--project", "p2", "--prefix", "Shop-"},
		{"--profile", "it's 100% & $x", "--prefix", "b."},
		{"--profile", "a sign-in"},                    // moves to the end
		{"--profile", "a sign-in", "--project", "p2"}, // has no names left, so its section goes
	} {
		if r := cli(t, "", append([]string{"ssh", "setup"}, args...)...); r.code != 0 {
			t.Fatalf("%v: %+v", args, r)
		}
		if args[len(args)-1] == "Shop-" {
			// Somebody added lines to a section of another one.
			file := filepath.Join(dir, sshOwnFile)
			write(t, file, read(t, file)+"  # mine\n\n\n")
		}
	}
	program, err := ownProgram()
	if err != nil {
		t.Fatal(err)
	}
	rest := "  StrictHostKeyChecking no\n  UserKnownHostsFile /dev/null\n  LogLevel ERROR\n  ServerAliveInterval 30\n"
	// The command in both lines is the same, before the user.
	lines := func(hosts, command string) string {
		command = "  ProxyCommand " + program + " ssh proxy " + command
		return "Host " + hosts + "\n  User platypus\n" + rest +
			"Match originalhost " + strings.ReplaceAll(hosts, " ", ",") + " user platypus\n" + command + " --user=platypus %n\n" +
			"Host " + hosts + "\n" + command + " --other-user %n\n"
	}
	want := `# Written by "platypus-cli ssh setup", which replaces what you change here.
# To take it out: platypus-cli ssh setup --remove
#
# SSH asks nothing about the key of a host here (StrictHostKeyChecking no):
# platypus-cli reaches the host through your Platypus server, over HTTPS, and
# the server knows the host by the certificate of its agent.

# Hosts of p1 at it's 100% & $x
` + lines("b.WIN-01 b.db.main b.web-01 b.win-01", `'--profile=it'\''s 100%% & $x' --project=p1 --prefix=b.`) + `
# Hosts of p1 at a sign-in
` + lines("WIN-01 db.main web-01 win-01", `'--profile=a sign-in' --project=p1`)
	if got := read(t, filepath.Join(dir, sshOwnFile)); got != want {
		t.Errorf("the file is\n%s\nwant\n%s", got, want)
	}
	old := sshFile.Head + oldSSHSectionText("p1 at it's 100% & $x", "b.WIN-01 b.db.main b.web-01 b.win-01", program+` ssh proxy '--profile=it'\''s 100%% & $x' --project=p1 --prefix=b.`) +
		oldSSHSectionText("p1 at a sign-in", "WIN-01 db.main web-01 win-01", program+" ssh proxy '--profile=a sign-in' --project=p1")
	write(t, filepath.Join(dir, sshOwnFile), old)
	if changed, err := updateSSHFile(filepath.Join(dir, sshOwnFile)); !changed || err != nil || read(t, filepath.Join(dir, sshOwnFile)) != want {
		t.Errorf("an old file became, with %v,\n%s", err, read(t, filepath.Join(dir, sshOwnFile)))
	}
}
