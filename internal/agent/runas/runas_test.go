//go:build !windows

package runas

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strings"
	"testing"
)

func code(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}

func TestCheckName(t *testing.T) {
	for _, name := range []string{"deploy", "_apt", "www-data", "li@corp.example.com", `CORP\li`, "svc$", "李雷", "7zip", "a.b"} {
		if err := checkName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	// getent takes a number, also one with a sign, for a uid.
	for _, name := range []string{"", "0", "1000", "+0", "-1", "-u", "+x", "a b", " root", "root ", "root\n", "a:b", "a/b", "a\x00", "\xff", "a,b", strings.Repeat("a", 257)} {
		if err := checkName(name); err == nil || err.Code != CodeBadName {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestLookup_Refuses(t *testing.T) {
	if u, err := Lookup(t.Context(), "no-such-user"); u != nil || code(err) != CodeNoSuchUser {
		t.Fatalf("got %v, %v", u, err)
	}
	if os.Geteuid() != 0 {
		if u, err := Lookup(t.Context(), "root"); u != nil || code(err) != CodeCannotSwitch {
			t.Fatalf("got %v, %v", u, err)
		}
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if systemProgram("getent") == "" {
		return
	}
	if u, err := Lookup(ended, "no-such-user"); u != nil || code(err) != CodeLookupFailed {
		t.Fatalf("a lookup that did not end: %v, %v", u, err)
	}
}

func TestParsePasswd(t *testing.T) {
	u, err := parsePasswd("li", "li:*:70001:70000:Li:/home/li:")
	if err != nil || u.uid != 70001 || u.gid != 70000 || u.home != "/home/li" || u.shell != "/bin/sh" {
		t.Fatalf("got %+v, %v", u, err)
	}
	for _, line := range []string{"", "li:x:1", "li:x:-1:1::/:", "li:x:4294967295:1::/:", "li:x:1:4294967295::/:", "li:x:4294967296:1::/:", "li:x::1::/:"} {
		if u, err := parsePasswd("li", line); u != nil || code(err) != CodeLookupFailed {
			t.Errorf("%q: %v, %v", line, u, err)
		}
	}
}

func me(t *testing.T) string {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	return u.Username
}

// The environment is a new one: what the agent has in its own may be secret.
func TestPrepare_Self(t *testing.T) {
	t.Setenv("PLATYPUS_SECRET", "hunter2")
	name := me(t)
	u, err := Lookup(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", "env")
	if err := u.Prepare(cmd, map[string]string{"X": "1", "PATH": "/usr/bin:/bin"}); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	env := strings.Split(string(out), "\n")
	if err != nil || strings.Contains(string(out), "hunter2") || !slices.Contains(env, "USER="+name) || !slices.Contains(env, "X=1") || !slices.Contains(env, "PATH=/usr/bin:/bin") {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestStartDir(t *testing.T) {
	home := t.TempDir()
	st := func(mode os.FileMode, u User) string {
		if err := os.Chmod(home, mode); err != nil {
			t.Fatal(err)
		}
		u.home = home
		return u.startDir()
	}
	mine, other := User{uid: uint32(os.Getuid())}, User{uid: 4242, groups: []uint32{4242}}
	if got := st(0o700, mine); got != home {
		t.Errorf("own home: %s", got)
	}
	if got := st(0o700, other); got != "/" {
		t.Errorf("closed home: %s", got)
	}
	if got := st(0o755, other); got != home {
		t.Errorf("open home: %s", got)
	}
	if got := (&User{home: "/nonexistent"}).startDir(); got != "/" {
		t.Errorf("no home: %s", got)
	}
}
