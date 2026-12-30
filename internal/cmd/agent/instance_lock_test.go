//go:build unix

package agent

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/pkg/options"
)

// The lock is between processes, so these tests run this test binary as
// the other agent: helperEnv says which part it plays.
const helperEnv = "PLATYPUS_TEST_INSTANCE_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "":
		os.Exit(m.Run())
	case "main": // the agent itself
		os.Exit(Main())
	case "lock": // the start of the agent
		opts, err := options.InitOptions()
		if err != nil {
			panic(err)
		}
		lockInstance(quietLogger(), opts)
	case "idle": // an agent without the lock
		fmt.Println("ready")
		time.Sleep(time.Minute)
	case "take": // an agent that takes a new address
		dir := os.Args[len(os.Args)-1]
		l := newInstanceLock(quietLogger(), dir)
		if err := l.acquire(0); err != nil {
			os.Exit(1)
		}
		s := knownServers(quietLogger(), &options.Options{}, dir)
		fmt.Println("ready")
		watchNewServer(context.Background(), quietLogger(), &options.Options{}, s, func() (func(), bool) { return func() {}, true }, func() error {
			rememberServer(quietLogger(), serverOpts(s.current()), dir)
			return nil
		})
		runtime.KeepAlive(l)
	case "hold", "reexec":
		l := newInstanceLock(quietLogger(), os.Args[len(os.Args)-1])
		if err := l.acquire(0); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		if os.Getenv(helperEnv) == "reexec" {
			_ = os.Setenv(helperEnv, "hold")
			err := syscall.Exec(os.Args[0], os.Args, os.Environ()) //nolint:gosec // G204: this test binary
			fmt.Println(err)
			os.Exit(1)
		}
		restart := make(chan os.Signal, 1)
		signal.Notify(restart, syscall.SIGHUP) // also where nohup had it ignored
		fmt.Println("ready")
		select {
		case <-restart:
		case <-time.After(time.Minute):
		}
		runtime.KeepAlive(l) // the garbage collector would close its file and free the lock
	}
}

// startHelper starts this binary, under the name of an agent, in role and
// waits for its "ready".
func startHelper(t *testing.T, role string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "platypus-agent")
	if err := os.Link(os.Args[0], bin); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...) //nolint:gosec // G204: this test binary
	cmd.Env = append(append(os.Environ(), helperEnv+"="+role), env...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }() // at once, or it stays as a zombie
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-ended })
	if line != "ready\n" {
		t.Fatalf("helper %s said %q", role, line)
	}
	return cmd
}

func wantDuplicate(t *testing.T, err error, pid int) {
	t.Helper()
	var dup *duplicateAgentError
	if !errors.As(err, &dup) || dup.pid != pid {
		t.Fatalf("acquire = %v; want a refusal naming pid %d", err, pid)
	}
}

func TestInstanceLock_SecondProcessRefusedUntilTheFirstDies(t *testing.T) {
	dir := t.TempDir()
	first := startHelper(t, "hold", nil, dir)
	l := newInstanceLock(quietLogger(), dir)
	wantDuplicate(t, l.acquire(0), first.Process.Pid)
	if err := newInstanceLock(quietLogger(), t.TempDir()).acquire(0); err != nil {
		t.Fatalf("another data dir: %v", err)
	}
	// A supervised restart: the old process is still exiting.
	time.AfterFunc(300*time.Millisecond, func() { _ = first.Process.Kill() })
	if err := l.acquire(10 * time.Second); err != nil {
		t.Fatalf("after the first process was killed: %v", err)
	}
}

// `look-only off` restarts the agent that runs, or it would stay look only.
func TestLookOnlyMain_SignalsTheRunningAgent(t *testing.T) {
	dir := t.TempDir()
	first := startHelper(t, "hold", []string{options.EnvDataDir + "=" + dir}, dir)
	if pid, err := runningAgent(dir); err != nil || pid != first.Process.Pid {
		t.Fatalf("runningAgent = %d, %v; want %d", pid, err, first.Process.Pid)
	}
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	// The helper ends at the signal.
	if err := newInstanceLock(quietLogger(), dir).acquire(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	if pid, err := runningAgent(t.TempDir()); err != nil || pid != 0 {
		t.Fatalf("an agent %d for an empty directory, %v", pid, err)
	}
}

// Who holds the lock of a directory may be in another container, where its pid
// is another process: that one gets no signal.
func TestRunningAgent_SignalsNobodyItDoesNotKnow(t *testing.T) {
	dir := t.TempDir()
	startHelper(t, "hold", []string{options.EnvDataDir + "=" + t.TempDir()}, dir)
	if pid, err := runningAgent(dir); err == nil {
		t.Fatalf("took %d for the agent of %s", pid, dir)
	}
	if err := os.WriteFile(filepath.Join(dir, instanceLockFile), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	if pid, err := runningAgent(dir); err == nil {
		t.Fatalf("took %d for the agent of %s", pid, dir)
	}
}

// The re-exec of a self-upgrade keeps the pid and takes the lock again.
func TestInstanceLock_Reexec(t *testing.T) {
	dir := t.TempDir()
	cmd := startHelper(t, "reexec", nil, dir)
	wantDuplicate(t, newInstanceLock(quietLogger(), dir).acquire(0), cmd.Process.Pid)
}

// An agent waiting with an expired certificate lets the install command
// replace it.
func TestInstanceLock_ReleaseLetsAnotherIn(t *testing.T) {
	dir := t.TempDir()
	l := newInstanceLock(quietLogger(), dir)
	if err := l.acquire(0); err != nil {
		t.Fatal(err)
	}
	l.release()
	other := startHelper(t, "hold", nil, dir)
	wantDuplicate(t, l.acquire(0), other.Process.Pid)
}

func TestInstanceLock_UnusableDirDoesNotStopTheAgent(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := newInstanceLock(quietLogger(), filepath.Join(file, "dir")).acquire(0); err != nil {
		t.Fatal(err)
	}
}

// Every way to start a second agent ends with the message on the
// terminal and exit code 1, and changes nothing in the data dir.
func TestSecondAgentIsRefused(t *testing.T) {
	for name, flags := range map[string][]string{"foreground": nil, "detach": {"--detach"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			first := startHelper(t, "hold", nil, dir)
			args := append([]string{"--data-dir", dir, "--server", "127.0.0.1:1", "token"}, flags...)
			cmd := exec.Command(os.Args[0], args...) //nolint:gosec // G204: this test binary
			cmd.Env = append(os.Environ(), helperEnv+"=main", "PLATYPUS_ARTIFACT_BASE=http://127.0.0.1:1")
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState.ExitCode() != 1 {
				t.Fatalf("exit: %v\n%s", err, out)
			}
			for _, want := range []string{fmt.Sprintf("stop pid %d", first.Process.Pid), dir, "web UI", "its own --data-dir"} {
				if !strings.Contains(string(out), want) {
					t.Errorf("message %q lacks %q", out, want)
				}
			}
			if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 1 {
				t.Errorf("the refused agent left %v", left)
			}
		})
	}
}

// The install command of the same server gives a running agent its address, an
// old one is replaced, and one that a service started is left alone.
func TestInstallCommandOnAHostWithAnAgent(t *testing.T) {
	for name, c := range map[string]struct {
		role string
		env  []string
		key  string
		exit int
		say  string
	}{
		"takes it":          {role: "take", key: "key", say: "now uses the address new.test:443"},
		"old, of systemd":   {role: "hold", key: "key", exit: 1, say: "too old to take the new address new.test:443"},
		"old, detached":     {role: "hold", env: []string{daemonChildEnv + "=1"}, key: "key", say: "replacing the older agent"},
		"of another server": {role: "take", key: "other", exit: 1, say: "already runs"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if name == "old, detached" && runtime.GOOS != "linux" {
				t.Skip("only Linux tells how a process was started")
			}
			dir := enrolledDir(t, "key")
			startHelper(t, c.role, c.env, dir)
			cmd := exec.Command(os.Args[0], "--data-dir", dir, "--server", "new.test:443", "--server-key="+c.key, "token") //nolint:gosec // G204: this test binary
			cmd.Env = append(os.Environ(), helperEnv+"=lock")
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState.ExitCode() != c.exit || !strings.Contains(string(out), c.say) {
				t.Fatalf("exit %v: %s; want %d and %q", err, out, c.exit, c.say)
			}
			want := []string(nil)
			if c.role == "take" && c.exit == 0 {
				want = []string{"new.test:443"}
			}
			if got := readServers(dir); !slices.Equal(got, want) {
				t.Errorf("servers = %q, want %q", got, want)
			}
			if _, err := os.Stat(filepath.Join(dir, newServerFile)); err == nil {
				t.Error("the file for the agent is still there")
			}
		})
	}
}

// The same with a join key: this host is not enrolled a second time.
func TestJoinOnAHostWithAnAgent(t *testing.T) {
	key, other := testJoinKey(t), testJoinKey(t)
	withServer := *key
	withServer.Server = "new.test:443"
	for name, c := range map[string]struct {
		key     *joinkey.Key
		exit    int
		say     string
		servers []string
	}{
		"with an address":   {key: &withServer, say: "The join key was not used", servers: []string{"new.test:443"}},
		"without one":       {key: key, say: "Nothing was changed"},
		"of another server": {key: other, exit: 1, say: "already runs"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := enrolledDir(t, key.ServerKey)
			startHelper(t, "take", nil, dir)
			cmd := exec.Command(os.Args[0], "join", c.key.Text(), "--data-dir", dir) //nolint:gosec // G204: this test binary
			cmd.Env = append(os.Environ(), helperEnv+"=lock")
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState.ExitCode() != c.exit || !strings.Contains(string(out), c.say) {
				t.Fatalf("exit %v: %s; want %d and %q", err, out, c.exit, c.say)
			}
			if got := readServers(dir); !slices.Equal(got, c.servers) {
				t.Errorf("servers = %q, want %q", got, c.servers)
			}
		})
	}
}

// The agent of root has a data directory that root's "join" does not name: it is
// found, and no second one is made in root's own.
func TestJoinBesideTheAgentOfRoot(t *testing.T) {
	if os.Geteuid() != 0 || runtime.GOOS != "linux" {
		t.Skip("needs root on Linux")
	}
	key := testJoinKey(t)
	key.Server = "new.test:443"
	dir, home := enrolledDir(t, key.ServerKey), t.TempDir()
	startHelper(t, "take", nil, "--data-dir", dir)
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte(key.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "join", "--join-key-file", file) //nolint:gosec // G204: this test binary
	cmd.Env = append(os.Environ(), helperEnv+"=lock", "HOME="+home, "PLATYPUS_DATA_DIR=")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "The join key was not used") {
		t.Fatalf("%v: %s", err, out)
	}
	if got := readServers(dir); !slices.Equal(got, []string{"new.test:443"}) {
		t.Errorf("servers = %q", got)
	}
	if left, _ := os.ReadDir(home); len(left) != 0 {
		t.Errorf("made %v in the home directory", left)
	}
}
