package sshconfig

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, file string) string {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func section(title string, hosts ...string) Section {
	return Section{Title: title, Hosts: hosts, Program: "/bin/example", Args: []string{"connect"}, Tokens: []string{"%n"}}
}

func set(t *testing.T, f File, s Section) {
	t.Helper()
	if err := f.Set(s); err != nil {
		t.Fatal(err)
	}
}

func TestSetAndRemove(t *testing.T) {
	f := File{Name: "example_config", Head: "# head", Dir: filepath.Join(t.TempDir(), ".ssh")}
	config, file := filepath.Join(f.Dir, "config"), filepath.Join(f.Dir, f.Name)
	const own = "# my own\nInclude conf.d/*\nhost = mine \"quoted\" *.example.com\n  User me\n"
	write(t, config, own)
	write(t, filepath.Join(f.Dir, "conf.d", "work"), "Host included\n")

	set(t, f, section("a", "web-01"))
	if got := read(t, config); got != "Include example_config\n"+own {
		t.Errorf("config: %s", got)
	}
	before := read(t, file)
	set(t, f, section("a", "web-01"))
	if read(t, file) != before || read(t, config) != "Include example_config\n"+own {
		t.Error("the second time changed something")
	}
	if !strings.HasPrefix(before, "# head\n\n# Hosts of a\nHost web-01\n  ProxyCommand /bin/example connect %n\n") {
		t.Errorf("the file: %s", before)
	}
	if info, err := os.Stat(file); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}

	set(t, f, section("b", "db-01"))
	taken, err := f.Taken("b")
	if want := map[string]Use{"mine": ByUser, "quoted": ByUser, "included": ByUser, "web-01": BySection}; err != nil || !maps.Equal(taken, want) {
		t.Errorf("taken: %v, %v", taken, err)
	}
	for _, name := range []string{"mine", "included", "web-01"} {
		text := read(t, file)
		if err := f.Set(section("b", "new", name)); err == nil || read(t, file) != text {
			t.Errorf("%s: %v", name, err)
		}
	}
	set(t, f, Section{Title: "a"}) // takes it out
	if got := read(t, file); strings.Contains(got, "web-01") || !strings.Contains(got, "db-01") {
		t.Errorf("the file: %s", got)
	}

	for range 2 {
		if err := f.Remove(); err != nil {
			t.Fatal(err)
		}
		if got := read(t, config); got != own {
			t.Errorf("config: %s", got)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Error("the file is still there")
		}
	}
}

// The configuration can be a link into a repository, which stays one.
func TestALinkStaysOne(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	f := File{Name: "example_config", Dir: t.TempDir()}
	target, config := filepath.Join(t.TempDir(), "ssh_config"), filepath.Join(f.Dir, "config")
	write(t, target, "Host mine\n")
	if err := errors.Join(os.Symlink(target, config), os.Chmod(target, 0o640)); err != nil {
		t.Fatal(err)
	}
	set(t, f, section("a", "web-01"))
	if got := read(t, target); got != "Include example_config\nHost mine\n" {
		t.Errorf("the file: %s", got)
	}
	if info, err := os.Lstat(config); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("no link any more: %v, %v", info, err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("mode: %v, %v", info, err)
	}
}

// What could begin a line of its own, or a command, is refused, and nothing is
// written.
func TestRefuses(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".ssh")
	good := File{Name: "example_config", Dir: dir}
	refuse := func(what string, f File, s Section) {
		t.Helper()
		if err := f.Set(s); err == nil {
			t.Errorf("%s: no error", what)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%s: it wrote something", what)
		}
	}
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "../x", "a b", "-x", "a\nb", "a\"", "config", "Config", "config.", "known_hosts", "known_hosts2", "authorized_keys", "id_ed25519", "ID_rsa", "rc", "environment", "*"} {
		f := good
		f.Name = name
		refuse("file "+name, f, section("a", "web-01"))
		if f.Remove() == nil {
			t.Errorf("Remove of %q: no error", name)
		}
		if _, err := f.Taken("a"); err == nil {
			t.Errorf("Taken of %q: no error", name)
		}
	}
	for _, head := range []string{"Host x", "# a\nProxyCommand x\n", "# a\r\nx", "# a\rHost x", "  # a", "# Hosts of b\n"} {
		f := good
		f.Head = head
		refuse("head "+head, f, section("a", "web-01"))
	}
	for _, mark := range []string{"Hosts of ", "# a\nb", "#\r"} {
		f := good
		f.Mark = mark
		refuse("mark "+mark, f, section("a", "web-01"))
	}
	for what, change := range map[string]func(*Section){
		"no title":            func(s *Section) { s.Title = "" },
		"title":               func(s *Section) { s.Title = "a\nHost x" },
		"host with a space":   func(s *Section) { s.Hosts = []string{"a b"} },
		"host as an option":   func(s *Section) { s.Hosts = []string{"-oProxyCommand=x"} },
		"host as a pattern":   func(s *Section) { s.Hosts = []string{"*"} },
		"host with a line":    func(s *Section) { s.Hosts = []string{"web-01", "x\nHost y"} },
		"host as a command":   func(s *Section) { s.Hosts = []string{"$(id)"} },
		"empty host":          func(s *Section) { s.Hosts = []string{""} },
		"user":                func(s *Section) { s.User = "a\n  ProxyCommand x" },
		"user with a token":   func(s *Section) { s.User = "%h" },
		"no program":          func(s *Section) { s.Program = "" },
		"program":             func(s *Section) { s.Program = "/bin/x\ny" },
		"program as option":   func(s *Section) { s.Program = "-x" },
		"argument, a line":    func(s *Section) { s.Args = []string{"a\nb"} },
		"argument, a return":  func(s *Section) { s.Args = []string{"a\rb"} },
		"argument, a NUL":     func(s *Section) { s.Args = []string{"a\x00b"} },
		"argument, a quote":   func(s *Section) { s.Args = []string{`a"b`} },
		"token, empty":        func(s *Section) { s.Tokens = []string{""} },
		"token, a shell":      func(s *Section) { s.Tokens = []string{"%n;id"} },
		"token, two words":    func(s *Section) { s.Tokens = []string{"%n x"} },
		"token, the user":     func(s *Section) { s.Tokens = []string{"--user=%r"} },
		"token, another one":  func(s *Section) { s.Tokens = []string{"%C"} },
		"token, two percents": func(s *Section) { s.Tokens = []string{"%%n"} },
		"token, a line":       func(s *Section) { s.Tokens = []string{"%n\n"} },
		"other user, a token": func(s *Section) { s.User, s.OtherUser = "a", []string{"%n;id"} },
		"other, and no user":  func(s *Section) { s.OtherUser = []string{"%n"} },
	} {
		s := section("a", "web-01")
		change(&s)
		refuse(what, good, s)
	}
}

// What the words of a line are on each system. Those that were written without
// quotes or with them before stay so.
func TestQuotes(t *testing.T) {
	for _, c := range []struct{ word, unix, windows string }{
		{"/usr/bin/x", "/usr/bin/x", "/usr/bin/x"},
		{`C:\bin\x.exe`, `'C:\bin\x.exe'`, `C:\bin\x.exe`},
		{`C:\Program Files\x.exe`, `'C:\Program Files\x.exe'`, `"C:\Program Files\x.exe"`},
		{"--a=b", "--a=b", "--a=b"},
		{"", "''", `""`},
		{"it's", `'it'\''s'`, `"it's"`},
		{"a|b", "'a|b'", `"a|b"`},
		{"a<b>c", "'a<b>c'", `"a<b>c"`},
		{"a&b", "'a&b'", `"a&b"`},
		{"%PATH%", "%PATH%", "%PATH%"},
		{"a b%", "'a b%'", `"a b%"`},
		{`a b\`, `'a b'\\''`, `"a b\\"`},
		{`a\`, `'a'\\''`, `a\`},
		{"名字", "'名字'", "名字"},
	} {
		if got := quote(c.word, "linux"); got != c.unix {
			t.Errorf("%s on Unix: %s, want %s", c.word, got, c.unix)
		}
		if got := quote(c.word, "windows"); got != c.windows {
			t.Errorf("%s on Windows: %s, want %s", c.word, got, c.windows)
		}
	}
	for word, want := range map[string][2]bool{`a"b`: {}, "a\nb": {}, "a$b": {true, false}, "a`b": {true, false}, "a%b": {true, true}} {
		if got := [2]bool{canQuote(word, "linux"), canQuote(word, "windows")}; got != want {
			t.Errorf("%q can be quoted: %v, want %v", word, got, want)
		}
	}
	for program, want := range map[string]bool{"x.exe": false, "x.BAT": true, "x.cmd": true, "x.cmd. ": true, "cmd": false} {
		if got := isBatch(program, "windows"); got != want || isBatch(program, "linux") {
			t.Errorf("%s is a batch file: %v", program, got)
		}
	}
}

// ssh gives the program exactly the words of the section.
func TestSSHRunsTheProgram(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("needs ssh and a shell")
	}
	dir := t.TempDir()
	program, out := filepath.Join(dir, "it's a program"), filepath.Join(dir, "out")
	write(t, program, "#!/bin/sh\nfor w; do printf '%s\\n' \"$w\"; done >'"+out+".new'\nmv '"+out+".new' '"+out+"'\n")
	if err := os.Chmod(program, 0o700); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "'") {
		t.Fatal(out)
	}
	args := []string{"", "it's", "$(id) `id` $HOME", "100% %n %%", "a|b;c&d", `\`, `a\\`, `b\\\`, `it\'s`, `c:\d`, "~", "*", "#x", "名字"}
	f := File{Name: "example_config", Dir: filepath.Join(dir, ".ssh")}
	set(t, f, Section{Title: "a", Hosts: []string{"web-01"}, User: "somebody", Program: program, Args: args, Tokens: []string{"--name=%n", "%n"}})
	said, _ := exec.CommandContext(t.Context(), ssh, "-F", filepath.Join(f.Dir, f.Name), "web-01").CombinedOutput()
	t.Logf("ssh: %s", said)
	if got, want := read(t, out), strings.Join(append(args, "--name=web-01", "web-01"), "\n")+"\n"; got != want {
		t.Errorf("the program got\n%s\nwant\n%s", got, want)
	}
}

// ssh itself says whether another user was given, and leaves other hosts alone.
func TestSSHKnowsAnotherUser(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("needs ssh")
	}
	f := File{Name: "example_config", Dir: filepath.Join(t.TempDir(), ".ssh")}
	set(t, f, Section{Title: "a", Hosts: []string{"web-01", "DB"}, User: "somebody", Program: "/bin/example", Tokens: []string{"--same=%n"}, OtherUser: []string{"--other", "%n"}})
	set(t, f, Section{Title: "b", Hosts: []string{"web-02"}, User: "somebody", Program: "/bin/b", Tokens: []string{"%n"}, OtherUser: []string{"--other=%n"}})
	for host, want := range map[string]string{
		"web-01": "/bin/example --same=%n", "somebody@web-01": "/bin/example --same=%n", "root@web-01": "/bin/example --other %n",
		"DB": "/bin/example --same=%n", "root@DB": "/bin/example --other %n", "root@db": "",
		"web-02": "/bin/b %n", "root@web-02": "/bin/b --other=%n", "web-03": "", "root@web-03": "",
	} {
		out, err := exec.CommandContext(t.Context(), ssh, "-F", filepath.Join(f.Dir, f.Name), "-G", host).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		_, after, _ := strings.Cut("\n"+strings.ReplaceAll(string(out), "\r", ""), "\nproxycommand ")
		if got, _, _ := strings.Cut(after, "\n"); got != want {
			t.Errorf("%s: %q, want %q", host, got, want)
		}
	}
}
