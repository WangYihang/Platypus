//go:build unix

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/pkg/options"
)

// What the agent starts does not inherit what enrolls the host. The agent
// itself, started again, has it until the host is enrolled or has a newer key.
func TestEnrollEnv(t *testing.T) {
	if dir := os.Getenv("TEST_ENROLL_DIR"); dir != "" {
		takeEnrollEnv()
		show := filepath.Join(dir, "show")
		out, err := exec.Command(show).Output() //nolint:gosec // G204: the script below
		if err != nil || string(out) != "token= through= key=\n" {
			t.Fatalf("a command of the agent sees %q, %v", out, err)
		}
		t.Fatalf("not started again: %v", restartFn(&options.Options{DataDir: filepath.Join(dir, "data")}, show)())
	}
	for name, c := range map[string]struct {
		prepare func(t *testing.T, data string)
		want    string
	}{
		"not enrolled": {func(*testing.T, string) {}, "token=t through=u key=k\n"},
		"enrolled": {func(t *testing.T, data string) {
			enrollTestIdentity(t, data, time.Now().Add(time.Hour))
		}, "token= through= key=\n"},
		"expired": {func(t *testing.T, data string) {
			enrollTestIdentity(t, data, time.Now().Add(-time.Hour))
		}, "token=t through=u key=k\n"},
		"a newer join key": {func(t *testing.T, data string) {
			if err := os.WriteFile(filepath.Join(data, joinKeyFile), []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "token= through= key=\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			data := filepath.Join(dir, "data")
			if err := os.Mkdir(data, 0o700); err != nil {
				t.Fatal(err)
			}
			c.prepare(t, data)
			script := "#!/bin/sh\necho \"token=$PLATYPUS_INSTALL_TOKEN through=$PLATYPUS_ENROLL_THROUGH key=$PLATYPUS_JOIN_KEY\"\n"
			if err := os.WriteFile(filepath.Join(dir, "show"), []byte(script), 0o700); err != nil { //nolint:gosec // G306: a script to run
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestEnrollEnv$") //nolint:gosec // G204: this test
			cmd.Env = append(os.Environ(), "TEST_ENROLL_DIR="+dir,
				options.EnvInstallToken+"=t", options.EnvEnrollThrough+"=u", options.EnvJoinKey+"=k")
			if out, err := cmd.Output(); err != nil || string(out) != c.want {
				t.Errorf("started again with %q, %v; want %q", out, err, c.want)
			}
		})
	}
}
