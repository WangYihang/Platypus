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
	h.tool(t, "id", "echo 0")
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
	cmd.Env = []string{"PATH=" + h.bin + ":" + os.Getenv("PATH"), "PLATYPUS_KEYS_LOCK=" + filepath.Join(h.bin, "lock")}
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

func TestSSHKeysScriptAdd(t *testing.T) {
	h := newKeyHome(t)
	h.host(t, "*", "")
	h.lay(t, "# mine\n"+strings.TrimSuffix(h.leaver, " leaver")) // no newline at the end
	out, code := h.run(t, "add", "ada", h.stays, h.leaver)
	if code != 0 || h.has(t) != "# mine\n"+strings.TrimSuffix(h.leaver, " leaver")+"\n"+h.stays+"\n" || !strings.HasPrefix(out, "there\tada\t") {
		t.Fatalf("exit %d: %s: %q", code, out, h.has(t))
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
