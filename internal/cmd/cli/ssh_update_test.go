package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// oldSSHSectionText is what v2.8.0 to v2.13.0 wrote.
func oldSSHSectionText(title, names, command string) string {
	return "\n# Hosts of " + title + "\nHost " + names + "\n  User platypus\n  ProxyCommand " + command + " --user=%r %n\n" +
		"  StrictHostKeyChecking no\n  UserKnownHostsFile " + os.DevNull + "\n  LogLevel ERROR\n  ServerAliveInterval 30\n"
}

func newSSHSectionText(title, names, command string) string {
	return "\n" + sshSectionText(title, strings.Fields(names), command)
}

func TestUpdateSSHFile(t *testing.T) {
	const web, shop = `/bin/platypus-cli ssh proxy '--profile=100%% it'\''s' --project=p1`, `"C:\a b\platypus-cli.exe" ssh proxy --profile=x --project=p2 --prefix=shop-`
	one, two := oldSSHSectionText("p1 at x", "web-01 DB web.2", web), oldSSHSectionText("p2 at x", "shop-a", shop)
	newOne, newTwo := newSSHSectionText("p1 at x", "web-01 DB web.2", web), newSSHSectionText("p2 at x", "shop-a", shop)
	edited := strings.Replace(two, "LogLevel ERROR", "LogLevel INFO", 1)
	for name, c := range map[string]struct {
		old, want string
		byHand    bool
	}{
		"old":              {sshFile.Head + one + two, sshFile.Head + newOne + newTwo, false},
		"half":             {sshFile.Head + newOne + two, sshFile.Head + newOne + newTwo, false},
		"new":              {sshFile.Head + newOne + newTwo, "", false},
		"no head":          {one + two, "", true},
		"a section edited": {sshFile.Head + one + edited, sshFile.Head + newOne + edited, true},
		"another command":  {sshFile.Head + oldSSHSectionText("p1 at x", "web-01", "nc ssh"), "", true},
		"a pattern":        {sshFile.Head + oldSSHSectionText("p1 at x", "*", web), "", true},
		"empty":            {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), sshOwnFile)
			write(t, file, c.old)
			before, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			changed, err := updateSSHFile(file)
			if changed != (c.want != "") || (err != nil) != c.byHand {
				t.Errorf("changed %v, %v", changed, err)
			}
			if c.want == "" {
				c.want = c.old
				if after, err := os.Stat(file); err != nil || !os.SameFile(before, after) {
					t.Error("it was written")
				}
			}
			if got := read(t, file); got != c.want {
				t.Errorf("the file:\n%s\nwant\n%s", got, c.want)
			}
		})
	}
	if changed, err := updateSSHFile(filepath.Join(t.TempDir(), "none")); changed || err != nil {
		t.Errorf("no file: %v, %v", changed, err)
	}
}

// Commands that run at once leave a whole file, and nothing beside it.
func TestUpdateSSHFileAtOnce(t *testing.T) {
	dir := t.TempDir()
	file, real := filepath.Join(dir, sshOwnFile), filepath.Join(dir, "real")
	if runtime.GOOS == "windows" {
		real = file
	}
	const command = "platypus-cli ssh proxy --profile=x --project=p1"
	write(t, real, sshFile.Head+oldSSHSectionText("p1 at x", "web-01", command))
	if real != file {
		if err := os.Symlink(real, file); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(real, 0o640); err != nil { //nolint:gosec // G302: has to stay
			t.Fatal(err)
		}
	}
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			if _, err := updateSSHFile(file); err != nil && runtime.GOOS != "windows" { // where a file that is being read cannot be replaced
				t.Error(err)
			}
		})
	}
	all.Wait()
	if got := read(t, file); got != sshFile.Head+newSSHSectionText("p1 at x", "web-01", command) {
		t.Errorf("the file: %s", got)
	}
	left, err := os.ReadDir(dir)
	if err != nil || len(left) > 2 {
		t.Errorf("left %v, %v", left, err)
	}
	if real == file {
		return
	}
	if info, err := os.Lstat(file); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is gone")
	}
	if info, err := os.Stat(real); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("the mode: %v, %v", info, err)
	}
}

// An environment that names the home of somebody else changes nothing there.
func TestUpdateSSHInAnotherHome(t *testing.T) {
	dir := sshHome(t, "http://127.0.0.1:1")
	old := sshFile.Head + oldSSHSectionText("p1 at x", "web-01", "platypus-cli ssh proxy --profile=x --project=p1")
	write(t, filepath.Join(dir, sshOwnFile), old)
	var said strings.Builder
	updateSSH(&said, []string{"status"})
	if got := read(t, filepath.Join(dir, sshOwnFile)); got != old || said.Len() > 0 {
		t.Errorf("%s, and it said %s", got, said.String())
	}
}
