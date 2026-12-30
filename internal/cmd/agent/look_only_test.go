package agent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/pkg/options"
)

func TestParseLookOnlyArgs(t *testing.T) {
	t.Setenv(options.EnvDataDir, "")
	cases := []struct {
		args       []string
		wantAction string
		wantDir    string
		wantErr    bool
	}{
		{nil, "", "", false},
		{[]string{"on"}, "on", "", false},
		{[]string{"OFF"}, "off", "", false},
		{[]string{"on", "--data-dir", "/d"}, "on", "/d", false},
		{[]string{"off", "--data-dir=/e"}, "off", "/e", false},
		{[]string{"--data-dir", "/d", "on"}, "on", "/d", false},
		{[]string{"--data-dir"}, "", "", true},
		{[]string{"--what"}, "", "", true},
		{[]string{"on", "off"}, "", "", true},
	}
	for _, c := range cases {
		action, dir, err := parseLookOnlyArgs(c.args)
		if (err != nil) != c.wantErr {
			t.Errorf("%v: err = %v, wantErr = %v", c.args, err, c.wantErr)
			continue
		}
		if err != nil {
			continue
		}
		if action != c.wantAction || dir != c.wantDir {
			t.Errorf("%v: got (%q,%q), want (%q,%q)", c.args, action, dir, c.wantAction, c.wantDir)
		}
	}
}

func TestParseLookOnlyArgs_EnvDataDir(t *testing.T) {
	t.Setenv(options.EnvDataDir, "/from/env")
	action, dir, err := parseLookOnlyArgs([]string{"on"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if action != "on" || dir != "/from/env" {
		t.Fatalf("got (%q,%q), want (on,/from/env)", action, dir)
	}
}

func TestLookOnlyMain_OnOffRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if lookonly.Read(dir).Set {
		t.Fatal("fresh dir should read off")
	}
	if rc := lookOnlyMain([]string{"on", "--data-dir", dir}); rc != 0 {
		t.Fatalf("look-only on rc = %d", rc)
	}
	if !lookonly.Read(dir).Set {
		t.Fatal("after `look-only on`, the mark is not set")
	}
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != 0 {
		t.Fatalf("look-only off rc = %d", rc)
	}
	if lookonly.Read(dir).Set {
		t.Fatal("after `look-only off`, the mark is still set")
	}
}

// `look-only off` must not pretend while PLATYPUS_LOOK_ONLY is set: the mark
// would be re-written on the next start, so off refuses with its own exit code
// and leaves the mark as it was.
func TestLookOnlyMain_OffRefusesWhileEnvSet(t *testing.T) {
	dir := t.TempDir()
	if rc := lookOnlyMain([]string{"on", "--data-dir", dir}); rc != 0 {
		t.Fatalf("look-only on rc = %d", rc)
	}
	t.Setenv(options.EnvLookOnly, "1")
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != exitLookOnlyEnvSet {
		t.Fatalf("off while env set: rc = %d, want %d", rc, exitLookOnlyEnvSet)
	}
	if !lookonly.Read(dir).Set {
		t.Fatal("off refused but still lifted the mark")
	}
	// With the variable gone, off works and the mark is lifted.
	t.Setenv(options.EnvLookOnly, "")
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != 0 {
		t.Fatalf("off after unsetting the env rc = %d", rc)
	}
	if lookonly.Read(dir).Set {
		t.Fatal("off did not lift the mark once the env was unset")
	}
}

// A running agent that started normal must enter look-only as soon as the mark
// appears, without waiting for an external restart. The loop re-execs to end
// open streams; here the injected restart stands in for that (returns, so the
// fallback turns the mode on in place), and we check the mode goes on only
// after the mark is written.
func TestLookOnlyWatchLoop_EntersModeWhenMarkAppears(t *testing.T) {
	t.Cleanup(func() { lookonly.SetActive(false) })
	lookonly.SetActive(false)
	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	called := make(chan struct{}, 1)
	restart := func() error {
		called <- struct{}{}
		return errors.New("test: no re-exec") // force the in-place fallback
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go lookOnlyWatchLoop(ctx, logger, dir, 5*time.Millisecond, restart)

	time.Sleep(40 * time.Millisecond)
	if lookonly.Active() {
		t.Fatal("entered look-only before the mark was written")
	}
	if err := lookonly.Enable(dir, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("the watcher did not act when the mark appeared")
	}
	deadline := time.Now().Add(time.Second)
	for !lookonly.Active() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !lookonly.Active() {
		t.Fatal("the watcher did not enter look-only after acting on the mark")
	}
}

// The install switch must set the mark once, not leave PLATYPUS_LOOK_ONLY in
// what restarts the agent — otherwise `off` would never stick. Walk the whole
// story: install with the switch, the operator removes the variable and runs
// off, the agent restarts (the persisted reboot command carries no switch), and
// the host stays off.
func TestLookOnly_SwitchSetsMarkOnce_OffSticksAcrossRestart(t *testing.T) {
	t.Cleanup(func() { lookonly.SetActive(false) })
	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Install with the switch: the variable, present once, writes the mark.
	t.Setenv(options.EnvLookOnly, "1")
	resolveLookOnly(logger, dir, false)
	if !lookonly.Active() || !lookonly.Read(dir).Set {
		t.Fatal("the install switch did not set the mark")
	}

	// The persisted restart carries no switch, so a restart re-applies only the
	// mark — never the variable. This is what lets `off` stick.
	cmd, err := rebootCommand("/opt/platypus/bin/platypus-agent", &options.Options{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cmd, options.EnvLookOnly) {
		t.Fatalf("the reboot command carries %s; off would not stick across a restart: %q", options.EnvLookOnly, cmd)
	}

	// The operator removes the variable (as `off` instructs) and restarts the
	// agent, which re-derives the mark as no longer env-set; then off lifts it.
	lookonly.SetActive(false)
	t.Setenv(options.EnvLookOnly, "")
	resolveLookOnly(logger, dir, false) // the restart after removing the variable
	if lookonly.Read(dir).Env {
		t.Fatal("the mark still records env-set after the variable was removed")
	}
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != 0 {
		t.Fatalf("off rc = %d", rc)
	}

	// Restart: a fresh process, no variable and no mark — the host is normal.
	resolveLookOnly(logger, dir, false)
	if lookonly.Active() || lookonly.Read(dir).Set {
		t.Fatal("after off and a restart the host is still look-only")
	}
}

// A host provisioned with the variable records "env-set" in the mark. After a
// re-exec (SIGHUP) that carries the variable, `off` — a separate process whose
// own shell need not have the variable — must still refuse, because the mark
// says the variable would turn the mode on again at the next start.
func TestLookOnly_OffRefusesWhenMarkRecordsEnv(t *testing.T) {
	t.Cleanup(func() { lookonly.SetActive(false) })
	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Setenv(options.EnvLookOnly, "1")
	resolveLookOnly(logger, dir, false)
	if !lookonly.Read(dir).Env {
		t.Fatal("the mark did not record that the variable set it")
	}
	// A SIGHUP re-exec carries the variable, so a fresh resolve keeps it env-set.
	resolveLookOnly(logger, dir, false)
	if !lookonly.Read(dir).Env {
		t.Fatal("the mark lost env-set across a re-exec")
	}
	// `off` in a clean shell (no variable in its own environment) still refuses.
	t.Setenv(options.EnvLookOnly, "")
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != exitLookOnlyEnvSet {
		t.Fatalf("off while the mark records env-set: rc = %d, want %d", rc, exitLookOnlyEnvSet)
	}
	if !lookonly.Read(dir).Set {
		t.Fatal("off refused but lifted the mark")
	}
}

func TestLookOnlyMain_RejectsBadArgs(t *testing.T) {
	if rc := lookOnlyMain([]string{"maybe"}); rc == 0 {
		t.Fatal("an unknown action should be refused with a non-zero code")
	}
}

// When the environment asks for look-only but the mark cannot be written
// (a read-only data directory, say), the session still runs look-only — the
// host must not be left unprotected because the mark did not persist.
func TestResolveLookOnly_EnvFailClosed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	t.Cleanup(func() { lookonly.SetActive(false) })
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o500); err != nil { // no write: Enable cannot create the dir
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	dir := filepath.Join(parent, "data")

	t.Setenv(options.EnvLookOnly, "1")
	resolveLookOnly(slog.New(slog.NewTextHandler(io.Discard, nil)), dir, false)
	if !lookonly.Active() {
		t.Fatal("env asked for look-only but the session is not look-only after a failed write")
	}
	if lookonly.Read(dir).Set {
		t.Fatal("the mark should not have persisted to a read-only directory")
	}
}

// With a writable directory the env request both activates and persists.
func TestResolveLookOnly_EnvPersists(t *testing.T) {
	t.Cleanup(func() { lookonly.SetActive(false) })
	dir := t.TempDir()
	t.Setenv(options.EnvLookOnly, "1")
	resolveLookOnly(slog.New(slog.NewTextHandler(io.Discard, nil)), dir, false)
	if !lookonly.Active() {
		t.Fatal("env asked for look-only but the session is not look-only")
	}
	if !lookonly.Read(dir).Set {
		t.Fatal("the mark did not persist")
	}
}

// An install that asks for look only stops when the mark cannot be written;
// it does not go on as an ordinary host.
func TestLookOnlyFromInstall(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	install := &options.Options{Token: "plt_x"}
	t.Setenv(options.EnvLookOnly, "1")
	if err := lookOnlyFromInstall(install, filepath.Join(blocked, "data")); err == nil {
		t.Error("the installation went on without the mark")
	}
	dir := t.TempDir()
	if err := lookOnlyFromInstall(&options.Options{}, dir); err != nil || lookonly.Read(dir).Set {
		t.Errorf("a start without a token: %v, and the mark must be left to the start", err)
	}
	if err := lookOnlyFromInstall(install, dir); err != nil || !lookonly.Read(dir).Set {
		t.Errorf("no mark: %v", err)
	}
	t.Setenv(options.EnvLookOnly, "")
	other := t.TempDir()
	if err := lookOnlyFromInstall(install, other); err != nil || lookonly.Read(other).Set {
		t.Errorf("a mark that nobody asked for: %v", err)
	}
}
