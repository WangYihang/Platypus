//go:build linux

package operations

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// keyHome is a home with an authorized_keys file, and the tools that
// ssh_keys.sh finds first.
type keyHome struct {
	bin, file, passwd string
	leaver, stays     string // lines of .pub files
	sum               string // of the leaver's key
}

func newKeyHome(t *testing.T) *keyHome {
	t.Helper()
	for _, tool := range []string{"sh", "flock", "awk", "base64", "sha256sum", "stat"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	home, uid := t.TempDir(), os.Getuid()
	if uid == 0 {
		uid = 12345 // root is another case, which needs a host of its own
	}
	h := &keyHome{bin: t.TempDir(), file: filepath.Join(home, ".ssh", "authorized_keys"), passwd: fmt.Sprintf("ada:x:%d:%d::%s:/bin/sh", uid, uid, home)}
	var fp string
	h.leaver, fp = newKeyLine(t, "leaver")
	h.stays, _ = newKeyLine(t, "stays")
	var err error
	if h.sum, err = fingerprintHex(fp); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(h.file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0o700); err != nil { //nolint:gosec // G302: a folder
		t.Fatal(err)
	}
	h.inGroup(t, "sudo")
	h.config(t, "")
	h.tool(t, "setpriv", `while [ "$1" != sh ] && [ "$1" != true ]; do shift; done; exec "$@"`)
	h.lay(t, h.leaver+"\n")
	if os.Getuid() == 0 {
		for _, path := range []string{home, filepath.Dir(h.file), h.file} {
			if err := os.Chown(path, uid, uid); err != nil {
				t.Fatal(err)
			}
		}
	}
	return h
}

func (h *keyHome) tool(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o700); err != nil { //nolint:gosec // G306: a program
		t.Fatal(err)
	}
}

// inGroup makes ada a member of a group.
func (h *keyHome) inGroup(t *testing.T, group string) {
	t.Helper()
	h.tool(t, "id", `[ "$1" = -Gn ] && echo 'ada `+group+`' || echo 0`)
}

// config is what sshd_config has; its included folder is beside it.
func (h *keyHome) config(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.bin, "sshd_config"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// host is what getent and sshd say.
func (h *keyHome) host(t *testing.T, secret, settings string) {
	t.Helper()
	h.tool(t, "getent", `case $1 in passwd) echo '`+h.passwd+`' ;; shadow) echo 'ada:`+secret+`:1::::::' ;; esac`)
	h.tool(t, "sshd", "echo 'authorizedkeysfile .ssh/authorized_keys\npubkeyauthentication yes\n"+settings+"'")
}

func (h *keyHome) lay(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(h.file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (h *keyHome) has(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(h.file)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (h *keyHome) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	return h.runBy(t, "sh", args...)
}

func (h *keyHome) runBy(t *testing.T, shell string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("setsid", append([]string{"-w", shell, "-c", `script=$1; shift; eval "$script"`, "platypus-keys", sshKeysScript}, args...)...)
	cmd.Env = []string{"PATH=" + h.bin + ":" + os.Getenv("PATH"), "PLATYPUS_KEYS_LOCK=" + filepath.Join(h.bin, "lock"), "PLATYPUS_SSHD_CONFIG=" + filepath.Join(h.bin, "sshd_config")}
	out, _ := cmd.CombinedOutput()
	return string(out), cmd.ProcessState.ExitCode()
}

func TestSSHKeysScriptLastWayIn(t *testing.T) {
	const hash, locked, noPassword, password = "$6$salt$hash", "!$6$salt$hash", "passwordauthentication no", "passwordauthentication yes"
	for name, c := range map[string]struct {
		secret, settings, how string
		others                string // lines beside the leaver's key; STAYS is the other key
		stays                 bool   // the leaver's key does
	}{
		"the only key":               {"*", noPassword, "ask", "", true},
		"the only key, approved":     {"*", noPassword, "always", "", false},
		"another key":                {"*", noPassword, "ask", "STAYS\n", false},
		"another key, for a command": {"*", noPassword, "ask", `command="x \" y",no-pty STAYS` + "\n", true},
		"a comment is no key":        {"*", noPassword, "ask", "# STAYS\n", true},
		"password":                   {hash, password, "ask", "", false},
		"password of a locked user":  {locked, password, "ask", "", true},
		"PAM asks for the password":  {hash, noPassword + "\nkbdinteractiveauthentication yes\nusepam yes", "ask", "", false},
		"others only":                {"*", noPassword + "\nallowusers bo", "ask", "STAYS\n", true},
		"among others":               {"*", noPassword + "\nallowusers bo\nallowusers a*", "ask", "STAYS\n", false},
		"denied":                     {"*", noPassword + "\ndenyusers ada", "ask", "STAYS\n", true},
		"two factors":                {"*", noPassword + "\nauthenticationmethods publickey,password", "ask", "STAYS\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newKeyHome(t)
			h.host(t, c.secret, c.settings)
			others := strings.ReplaceAll(c.others, "STAYS", h.stays)
			before := `from="10.0.0.0/8" ` + h.leaver + "\n" + others + h.leaver
			h.lay(t, before)
			out, code := h.run(t, "remove", c.how, h.sum)
			want := others
			if c.stays {
				want = before
			}
			if got := h.has(t); code != 0 || got != want {
				t.Fatalf("exit %d: %s\n%q, want %q", code, out, got, want)
			}
			changes := parseSSHKeyChanges(out)
			if len(changes.Files) != 1 || changes.Files[0].State != map[bool]string{true: "waiting", false: "changed"}[c.stays] {
				t.Fatalf("report %q", out)
			}
			if c.stays {
				return
			}
			f := changes.Files[0]
			if out, code = h.run(t, "restore", f.User, f.Path, f.Copy, f.SHA256); code != 0 || h.has(t) != before {
				t.Fatalf("restore: exit %d: %s", code, out)
			}
			// It is another file now, so once is all.
			if out, _ = h.run(t, "restore", f.User, f.Path, f.Copy, f.SHA256); !strings.HasPrefix(out, "failed\tchanged_since\tada\t") {
				t.Fatalf("restore again: %s", out)
			}
		})
	}
}

// sshd skips some characters in a key and stops at a NUL, so such a key signs in.
func TestSSHKeysScriptReadsKeysAsSSHD(t *testing.T) {
	h := newKeyHome(t)
	h.host(t, "*", "")
	at := strings.Index(h.leaver, " ") + 20
	for name, line := range map[string]string{
		"carriage return": h.leaver[:at] + "\r" + h.leaver[at:],
		"vertical tab":    h.leaver[:at] + "\v" + h.leaver[at:],
		"form feed":       h.leaver[:at] + "\f" + h.leaver[at:],
		"short name":      strings.Replace(h.leaver, "ssh-ed25519", "no-pty ED25519", 1),
		"NUL":             strings.Replace(h.leaver, " leaver", "\x00leaver", 1),
	} {
		t.Run(name, func(t *testing.T) {
			h.lay(t, "# mine\n"+line+"\n"+h.stays+"\r\n")
			if copies, _ := filepath.Glob(filepath.Join(filepath.Dir(h.file), ".*~")); len(copies) > 0 {
				_ = os.Remove(copies[0])
			}
			if out, code := h.run(t, "remove", "always", h.sum); code != 0 || h.has(t) != "# mine\n"+h.stays+"\r\n" {
				t.Fatalf("exit %d: %s: %q", code, out, h.has(t))
			}
		})
	}
}

// The home belongs to a user who may not want the change.
func TestSSHKeysScriptInAHostileHome(t *testing.T) {
	remove := func(t *testing.T, h *keyHome) *SSHKeyChanges {
		t.Helper()
		out, code := h.run(t, "remove", "always", h.sum)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, out)
		}
		return parseSSHKeyChanges(out)
	}
	newHome := func(t *testing.T) *keyHome {
		h := newKeyHome(t)
		h.host(t, "*", "")
		return h
	}
	t.Run("a folder named like an answer", func(t *testing.T) {
		h := newHome(t)
		dir := filepath.Dir(h.file)
		real := filepath.Join(filepath.Dir(dir), "d\n", "etc", "passwd\t0\t0\t0\t")
		if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(dir, real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, dir); err != nil {
			t.Fatal(err)
		}
		c := remove(t, h)
		if len(c.Files) != 1 || c.Files[0].State != "failed" || c.Files[0].Path != h.file {
			t.Fatalf("%+v", c.Files)
		}
	})
	t.Run("a link", func(t *testing.T) {
		h := newHome(t)
		real := filepath.Join(filepath.Dir(h.file), "real")
		if err := os.Rename(h.file, real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, h.file); err != nil {
			t.Fatal(err)
		}
		// The name that sshd knows, as the user chooses where the link leads.
		c := remove(t, h)
		if len(c.Files) != 1 || c.Files[0].State != "changed" || c.Files[0].Path != h.file || h.has(t) != "" {
			t.Fatalf("%+v: %q", c.Files, h.has(t))
		}
		f := c.Files[0]
		if out, code := h.run(t, "restore", f.User, f.Path, f.Copy, f.SHA256); code != 0 || h.has(t) != h.leaver+"\n" {
			t.Fatalf("restore: exit %d: %s", code, out)
		}
	})
	t.Run("a FIFO", func(t *testing.T) {
		h := newHome(t)
		if err := os.Remove(h.file); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command("mkfifo", h.file).Run(); err != nil {
			t.Skip(err)
		}
		if c := remove(t, h); len(c.Files) != 0 {
			t.Fatalf("%+v", c.Files)
		}
	})
	t.Run("a file they made unreadable", func(t *testing.T) {
		h := newHome(t)
		h.tool(t, "setpriv", `AS=$2; export AS; while [ "$1" != sh ] && [ "$1" != true ]; do shift; done; exec "$@"`)
		h.tool(t, "cat", `[ "${AS:-0}" = 0 ] || exit 1; exec /bin/cat "$@"`)
		if c := remove(t, h); len(c.Files) != 1 || c.Files[0].State != "failed" || c.Files[0].Path != h.file {
			t.Fatalf("%+v", c.Files)
		}
	})
	t.Run("the lock", func(t *testing.T) {
		h := newHome(t)
		seen := filepath.Join(h.bin, "seen")
		h.tool(t, "setpriv", `[ "$2" = 0 ] || [ ! -e /proc/self/fd/9 ] || echo >'`+seen+`'; while [ "$1" != sh ] && [ "$1" != true ]; do shift; done; exec "$@"`)
		remove(t, h)
		if _, err := os.Stat(seen); err == nil {
			t.Fatal("what runs as the user has the lock")
		}
	})
}

// A path with a space for some accounts says nothing of the files of the others.
func TestSSHKeysScriptSpaceInAnotherSetting(t *testing.T) {
	h := newKeyHome(t)
	h.host(t, "*", "")
	config := "Match Group sftp\n AuthorizedKeysFile \"/etc/ssh/my keys/%u\"\n"
	if err := os.WriteFile(filepath.Join(h.bin, "sshd_config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := h.run(t, "remove", "always", h.sum)
	if c := parseSSHKeyChanges(out); h.has(t) != "" || len(c.Unseen) != 1 || c.Unseen[0] != "authorizedkeysfile" {
		t.Fatalf("%s: %q", out, h.has(t))
	}
}

// OpenSSH 10.6 writes the settings so.
func TestSSHKeysScriptSettingsInCapitals(t *testing.T) {
	h := newKeyHome(t)
	h.host(t, "*", "")
	h.tool(t, "sshd", "echo 'PubkeyAuthentication yes\nPasswordAuthentication no\nAuthorizedKeysFile .ssh/authorized_keys\nAuthorizedKeysCommand /bin/keys'")
	h.lay(t, h.leaver+"\n"+h.stays+"\n")
	out, _ := h.run(t, "remove", "ask", h.sum)
	if c := parseSSHKeyChanges(out); h.has(t) != h.stays+"\n" || len(c.Unseen) != 1 || c.Unseen[0] != "authorizedkeyscommand" {
		t.Fatalf("%s: %q", out, h.has(t))
	}
}

func TestSSHKeysScriptWhenSSHDDoesNotSay(t *testing.T) {
	h := newKeyHome(t)
	h.host(t, "*", "")
	for _, says := range []string{"exit 255", "echo 'pubkeyauthentication yes'"} {
		h.lay(t, h.leaver+"\n")
		h.tool(t, "sshd", says)
		out, _ := h.run(t, "remove", "always", h.sum)
		if c := parseSSHKeyChanges(out); len(c.Unseen) != 1 || c.Unseen[0] != "authorizedkeysfile" || h.has(t) != "" {
			t.Fatalf("%s: %s: %q", says, out, h.has(t))
		}
		copies, _ := filepath.Glob(filepath.Join(filepath.Dir(h.file), ".*~"))
		for _, path := range copies {
			_ = os.Remove(path)
		}
	}
}

// sshd -T says what holds for a user, not for an address.
func TestSSHKeysScriptMatchByPlace(t *testing.T) {
	for name, c := range map[string]struct {
		config string
		unseen string
		asks   bool
	}{
		"by user":            {"Match User ada,bo Group sudo\n AuthorizedKeysFile .ssh/more", "", false},
		"by address":         {"Match User=ada Address 10.0.0.0/8\n authorizedkeysfile = .ssh/more", "authorizedkeysfile", true},
		"by port, a command": {"Match LocalPort 2222\n AuthorizedKeysCommand /bin/keys", "authorizedkeyscommand", false},
		"passwords":          {"Match Address 10.0.0.0/8\n PasswordAuthentication no", "", true},
		"another setting":    {"Match Address 10.0.0.0/8\n X11Forwarding no\nMatch all\n PasswordAuthentication no", "", false},
		"included":           {"Match Address 10.0.0.0/8\n Include \"more.d/*.conf\"", "authorizedkeysfile", true},
		"a file in circles":  {"Include sshd_config", "authorizedkeysfile authorizedkeyscommand trustedusercakeys", true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newKeyHome(t)
			h.host(t, "*", "passwordauthentication no")
			h.config(t, c.config+"\n")
			if err := os.Mkdir(filepath.Join(h.bin, "more.d"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(h.bin, "more.d", "a.conf"), []byte("Match User ada\nAuthorizedKeysFile .ssh/more\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			h.lay(t, h.leaver+"\n"+h.stays+"\n")
			out, _ := h.run(t, "remove", "ask", h.sum)
			got := parseSSHKeyChanges(out)
			if strings.Join(got.Unseen, " ") != c.unseen || len(got.Files) != 1 || (got.Files[0].State == "waiting") != c.asks {
				t.Fatalf("%s", out)
			}
		})
	}
}

// sshd -T puts no quotes around a path with a space.
func TestSSHKeysScriptPathWithSpaces(t *testing.T) {
	for config, unseen := range map[string]int{
		`AuthorizedKeysFile ".ssh/my keys" .ssh/authorized_keys`: 0,
		`AuthorizedKeysFile .ssh/my\ keys .ssh/authorized_keys`:  0,
		`AuthorizedKeysFile ".ssh/no keys"`:                      1, // not what sshd says
	} {
		h := newKeyHome(t)
		h.host(t, "*", "")
		h.config(t, config+"\n")
		h.tool(t, "sshd", "echo 'authorizedkeysfile .ssh/my keys .ssh/authorized_keys'")
		h.lay(t, "")
		h.file = filepath.Join(filepath.Dir(h.file), "my keys")
		h.lay(t, h.leaver+"\n")
		if os.Getuid() == 0 {
			if err := os.Chown(h.file, 12345, 12345); err != nil {
				t.Fatal(err)
			}
		}
		out, _ := h.run(t, "remove", "always", h.sum)
		if c := parseSSHKeyChanges(out); len(c.Unseen) != unseen || (h.has(t) == "") != (unseen == 0) {
			t.Fatalf("%s: %s: %q", config, out, h.has(t))
		}
	}
}

// Without sudo, who is left could sign in but not repair the host.
func TestSSHKeysScriptAsksForAnAdministrator(t *testing.T) {
	h := newKeyHome(t)
	h.host(t, "*", "")
	h.inGroup(t, "users")
	h.lay(t, h.leaver+"\n"+h.stays+"\n")
	out, _ := h.run(t, "remove", "ask", h.sum)
	if c := parseSSHKeyChanges(out); len(c.Files) != 1 || c.Files[0].State != "waiting" || c.Files[0].Code != "no_admin" {
		t.Fatalf("%s", out)
	}
}

// What could not be read or changed is never passed over, nor called gone.
func TestSSHKeysScriptSaysWhatStayed(t *testing.T) {
	const as = `AS=$2; export AS; while [ "$1" != sh ] && [ "$1" != true ]; do shift; done; `
	for name, tools := range map[string]map[string]string{
		"nothing runs as the user": {"setpriv": as + `[ "$AS" = 0 ] || exit 1; exec "$@"`},
		"nobody can read it":       {"setpriv": as + `exec "$@"`, "cat": "exit 1"},
		"the disk is full":         {"cp": "exit 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newKeyHome(t)
			h.host(t, "*", "")
			for tool, text := range tools {
				h.tool(t, tool, text)
			}
			out, _ := h.run(t, "remove", "always", h.sum)
			if c := parseSSHKeyChanges(out); len(c.Files) != 1 || c.Files[0].State != "failed" || len(c.LastKey) != 0 || h.has(t) != h.leaver+"\n" {
				t.Fatalf("%s", out)
			}
		})
	}
	h := newKeyHome(t)
	h.host(t, "*", "")
	h.tool(t, "timeout", `[ "$1" != -s ]`)
	if out, code := h.run(t, "remove", "always", h.sum); code != 69 {
		t.Fatalf("an old timeout: exit %d: %s", code, out)
	}
}

func TestSSHKeysScriptAdd(t *testing.T) {
	h := newKeyHome(t)
	h.host(t, "*", "")
	h.lay(t, "# mine\n"+strings.TrimSuffix(h.leaver, " leaver")) // no newline at the end
	out, code := h.run(t, "add", "ada", h.stays, h.leaver)
	if code != 0 || h.has(t) != "# mine\n"+strings.TrimSuffix(h.leaver, " leaver")+"\n"+h.stays+"\n" || !strings.HasPrefix(out, "there\tada\t") {
		t.Fatalf("exit %d: %s: %q", code, out, h.has(t))
	}
	if out, code = h.run(t, "add", "ada", h.stays); code != 0 || !strings.HasPrefix(out, "there\tada\t") {
		t.Fatalf("again: exit %d: %s", code, out)
	}
	if err := os.RemoveAll(filepath.Dir(h.file)); err != nil {
		t.Fatal(err)
	}
	if out, code = h.run(t, "add", "ada", h.stays); code != 0 || h.has(t) != h.stays+"\n" {
		t.Fatalf("a new file: exit %d: %s", code, out)
	}
	for path, want := range map[string]os.FileMode{h.file: 0o600, filepath.Dir(h.file): 0o700 | os.ModeDir} {
		if info, err := os.Stat(path); err != nil || info.Mode() != want {
			t.Errorf("%s: %v %v, want %v", path, info.Mode(), err, want)
		}
	}
}

// However a change ends, the file is the old one or the new one: killed before
// each of its steps, or with a disk that is full and says nothing.
func TestSSHKeysScriptNeverLosesTheFile(t *testing.T) {
	h := newKeyHome(t)
	before, after := h.leaver+"\n"+h.stays+"\n", h.stays+"\n"
	h.lay(t, before)
	seen, _ := h.run(t, "look", h.file, "0", filepath.Dir(filepath.Dir(h.file)), h.sum)
	was, _, _ := strings.Cut(seen, "\n")
	count := filepath.Join(h.bin, "count")
	real := map[string]string{}
	for _, tool := range []string{"cat", "chmod", "cp", "mv", "rm", "sed", "sha256sum", "stat", "sync"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Skip(err)
		}
		real[tool] = path
		// Each call adds a line, and the one whose turn it is ends them all. Tools of
		// a pipe may count at the same time, hence at least.
		h.tool(t, tool, `echo >>'`+count+`'; [ "$(wc -l <'`+count+`')" -lt "$(head -n 1 '`+count+`.at')" ] || { kill -9 0; exec sleep 60; }; exec `+path+` "$@"`)
	}
	ended := map[string]int{}
	for at := 1; ; at++ {
		h.lay(t, before)
		for name, text := range map[string]string{count: "", count + ".at": strconv.Itoa(at)} {
			if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		_, code := h.run(t, "change", "drop", h.file, fmt.Sprint("try", at), was, "1")
		got := h.has(t)
		if got != before && got != after {
			t.Fatalf("killed at step %d: %q", at, got)
		}
		ended[got]++
		if code == 0 {
			break
		}
		if at > 100 {
			t.Fatal("it never ends")
		}
	}
	if ended[before] < 10 || ended[after] < 1 {
		t.Errorf("%d times the old file, %d times the new one", ended[before], ended[after])
	}

	for name, path := range real {
		h.tool(t, name, `exec `+path+` "$@"`)
	}
	h.lay(t, before)
	h.host(t, "*", "")
	full := filepath.Join(h.bin, "full")
	h.tool(t, "cp", `>'`+full+`'; exec `+real["cp"]+` "$@"`)
	h.tool(t, "sed", `[ ! -e '`+full+`' ] || { rm '`+full+`'; exit 0; }; exec `+real["sed"]+` "$@"`)
	copies := filepath.Join(filepath.Dir(h.file), ".*.platypus-2*~")
	for _, shell := range []string{"sh", "bash"} { // as on Debian, and on Red Hat
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		out, _ := h.runBy(t, shell, "remove", "always", h.sum)
		if h.has(t) != before || !strings.HasPrefix(out, "failed\tnot_writable\tada\t") || !strings.Contains(out, "in full") {
			t.Errorf("full disk, %s: %s: %q", shell, out, h.has(t))
		}
		if left, _ := filepath.Glob(copies); left != nil {
			t.Errorf("left %q", left)
		}
	}
}
