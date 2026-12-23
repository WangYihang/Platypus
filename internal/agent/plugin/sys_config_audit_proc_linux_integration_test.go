package plugin_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// sys-config-audit finds the directory of a running app from /proc/<pid>/cwd
// (#410), not from the PWD it was started with: the child runs in root/app
// with PWD at root/stale. Only derived directories are walked, so a leak found
// in root/app and none in root/stale prove it.
//
// The plugin sees a /proc with only that child (fakeProcFor): another process
// on a busy machine could add a directory that contains this one.
func TestConfigAudit_SourcePluginProcessCwd(t *testing.T) {
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	app := filepath.Join(root, "app")
	stale := filepath.Join(root, "stale")
	mustWrite(t, filepath.Join(app, "app.py"), []byte("print('hi')\n"))
	mustWrite(t, filepath.Join(app, ".env"), []byte("AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE\n"))
	mustWrite(t, filepath.Join(stale, "app.py"), []byte("print('hi')\n"))
	mustWrite(t, filepath.Join(stale, ".env"), []byte("AWS_ACCESS_KEY_ID=AKIAI44QH8DHBEXAMPLE\n"))

	// /tmp is a default exclude; replace the defaults so the fixture
	// (under the temp dir) can be walked.
	cfg := `{"webapp":{"broad_walk":false,"exclude_mode":"replace","exclude":[]}}`
	reg, _ := sourceSysConfigAuditGrant(t, []string{root, "/proc"}, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// `; :` keeps sh from exec'ing sleep, so the cmdline keeps app.py.
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 60; :", "app.py")
	cmd.Dir = app
	cmd.Env = []string{"PWD=" + stale, "PATH=" + os.Getenv("PATH")}
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start /bin/sh: %v", err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	// Wait until the child's cmdline is sh's, not the forked Go's.
	cmdline := filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid), "cmdline")
	for i := 0; ; i++ {
		b, _ := os.ReadFile(cmdline)
		if strings.Contains(string(b), "app.py") {
			break
		}
		if i > 200 {
			t.Fatalf("child cmdline never showed app.py: %q", b)
		}
		time.Sleep(10 * time.Millisecond)
	}
	reg.SetProcRootForTest("com.platypus.sys-config-audit", fakeProcFor(t, root, cmd.Process.Pid, app))

	resp := bridge.ConfigAudit(reg)(context.Background(), &v2pb.ConfigAuditRequest{AuditorIds: []string{"webapp.config"}})
	if resp.GetError() != "" {
		t.Fatalf("audit error: %s", resp.GetError())
	}
	a := auditorByID(resp, "webapp.config")
	var found bool
	for _, l := range resp.GetLeaks() {
		if strings.HasPrefix(l.GetLocation(), stale) {
			t.Fatalf("stale PWD dir was walked: %s (notes %v)", l.GetLocation(), a.GetCoverage().GetNotes())
		}
		if strings.HasPrefix(l.GetLocation(), filepath.Join(app, ".env")) {
			found = true
		}
	}
	if !found {
		t.Fatalf("no leak from the process's cwd %s; leaks %v, notes %v", app, resp.GetLeaks(), a.GetCoverage().GetNotes())
	}
}

// fakeProcFor makes a /proc under root with only pid and self. What the plugin
// reads of pid is the kernel's: cmdline, environ, cgroup and ns link to the
// live files, and exe and cwd have the targets that the kernel reports. pid
// itself must be a real directory, so that the listing says so. The child must
// run in wantCwd.
func fakeProcFor(t *testing.T, root string, pid int, wantCwd string) string {
	t.Helper()
	real := filepath.Join("/proc", strconv.Itoa(pid))
	fake := filepath.Join(root, "proc")
	dir := filepath.Join(fake, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cmdline", "environ", "cgroup", "ns"} {
		if err := os.Symlink(filepath.Join(real, name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"exe", "cwd"} {
		target, err := os.Readlink(filepath.Join(real, name))
		if err != nil {
			t.Skipf("cannot read %s/%s: %v", real, name, err)
		}
		if name == "cwd" && target != wantCwd {
			t.Fatalf("kernel cwd of the child = %q; want %q", target, wantCwd)
		}
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/proc/self", filepath.Join(fake, "self")); err != nil {
		t.Fatal(err)
	}
	return fake
}
