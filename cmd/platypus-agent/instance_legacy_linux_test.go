//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An agent without the lock is found by its data dir, wherever that comes
// from. (This test binary is called platypus-agent.test.)
func TestLegacyAgentIsFound(t *testing.T) {
	home := t.TempDir()
	byHome := filepath.Join(home, ".platypus", "agent")
	if err := os.MkdirAll(byHome, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(byHome, link); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	for name, c := range map[string]struct {
		env, args []string
		found     bool
	}{
		"flag":              {[]string{"HOME=" + other}, []string{"--data-dir", byHome}, true},
		"flag with =":       {[]string{"HOME=" + other}, []string{"--data-dir=" + link}, true},
		"environment":       {[]string{"HOME=" + other, "PLATYPUS_DATA_DIR=" + byHome}, nil, true},
		"default":           {[]string{"HOME=" + home, "PLATYPUS_DATA_DIR="}, nil, true},
		"another dir":       {[]string{"HOME=" + home}, []string{"--data-dir", other}, false},
		"flag beats env":    {[]string{"PLATYPUS_DATA_DIR=" + byHome}, []string{"--data-dir", other}, false},
		"another's default": {[]string{"HOME=" + other, "PLATYPUS_DATA_DIR="}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			old := startHelper(t, "idle", c.env, c.args...)
			l := newInstanceLock(quietLogger(), byHome)
			defer l.release()
			err := l.acquire(0)
			if c.found {
				wantDuplicate(t, err, old.Process.Pid)
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// With an expired certificate the old agent has no link to compete for:
// the documented recovery starts the install command beside it.
func TestLegacyAgentWithExpiredIdentityIsReplaced(t *testing.T) {
	dir := t.TempDir()
	enrollTestIdentity(t, dir, time.Now().Add(-time.Minute))
	startHelper(t, "idle", nil, "--data-dir", dir)
	if err := newInstanceLock(quietLogger(), dir).acquire(0); err != nil {
		t.Fatal(err)
	}
}
