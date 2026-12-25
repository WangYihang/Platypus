//go:build unix

package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/pkg/options"
)

// Of the service's installation, only this and what is below can run without
// Windows.
func TestRetry(t *testing.T) {
	busy := errors.New("Access is denied.")
	calls := 0
	if err := retry(time.Hour, func() error {
		if calls++; calls < 2 {
			return busy
		}
		return nil
	}); err != nil || calls != 2 {
		t.Errorf("%v after %d calls", err, calls)
	}
	if err := retry(-time.Second, func() error { return busy }); !errors.Is(err, busy) {
		t.Errorf("gives up with %v", err)
	}
}

func TestWithOldService(t *testing.T) {
	failed := errors.New("no service was installed")
	for want, servers := range map[string][]string{
		"no service was installed. The service that was there was started again":                                   nil,
		"no service was installed. The service that was there was started again and uses the address old.test:443": {"old.test:443", "older.test:443"},
	} {
		if err := withOldService(failed, servers); err.Error() != want || !errors.Is(err, failed) {
			t.Errorf("got %q, want %q", err, want)
		}
	}
	if got := withOldService(errors.New("The target machine actively refused it."), nil).Error(); strings.Contains(got, "..") || !strings.Contains(got, "it. The service") { //nolint:staticcheck // ST1005: as Windows says it
		t.Error(got)
	}
}

// A host that refuses still does after another install command and a reboot.
func TestRefusalsStay(t *testing.T) {
	const forwarding, relay = "--no-forwarding", "--no-relay"
	plain := []string{"agent.exe", "--data-dir", `C:\a b`}
	with := func(flags ...string) []string { return append(slices.Clone(plain), flags...) }
	for _, tc := range []struct {
		name            string
		had, want, kept []string
		opts            options.Options
	}{
		{name: "not asked for", had: plain, want: plain},
		{name: "asked for", had: plain, want: with(forwarding, relay), opts: options.Options{NoForwarding: true, NoRelay: true}},
		{name: "asked for again", had: with(relay), want: with(relay), opts: options.Options{NoRelay: true}},
		{name: "installed again without it", had: with(forwarding, relay), want: with(forwarding, relay), kept: []string{forwarding, relay}},
		{name: "no direct connections", had: plain, want: with("--no-direct"), opts: options.Options{NoDirect: true}},
		{name: "one more", had: with(forwarding), want: with(forwarding, relay), kept: []string{forwarding}, opts: options.Options{NoRelay: true}},
	} {
		if got, kept := keepRefusals(tc.had, refusals(&tc.opts)); !slices.Equal(got, tc.want) || !slices.Equal(kept, tc.kept) {
			t.Errorf("%s: %q, kept %q", tc.name, got, kept)
		}
		cmd, err := rebootCommand("/opt/platypus-agent", &tc.opts)
		if err != nil || strings.Contains(cmd, " "+forwarding) != tc.opts.NoForwarding || strings.Contains(cmd, " "+relay) != tc.opts.NoRelay {
			t.Errorf("%s: %q, %v", tc.name, cmd, err)
		}
	}
}

func TestTakeOverIdentity(t *testing.T) {
	if taken, lock, err := takeOverIdentity(quietLogger(), filepath.Join(t.TempDir(), "none"), t.TempDir()); taken || lock != nil || err != nil {
		t.Errorf("without an old agent: %v, %v, %v", taken, lock, err)
	}

	// An old agent that still runs has to be stopped first.
	old := t.TempDir()
	startHelper(t, "hold", nil, old)
	_, _, err := takeOverIdentity(quietLogger(), old, t.TempDir())
	if _, ok := errors.AsType[*duplicateAgentError](err); !ok {
		t.Errorf("beside a running agent: %v", err)
	}

	// A lock file that leads elsewhere is left alone.
	linked, target := t.TempDir(), filepath.Join(t.TempDir(), "file")
	if err := errors.Join(os.WriteFile(target, []byte("keep"), 0o600), os.Symlink(target, filepath.Join(linked, instanceLockFile))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := takeOverIdentity(quietLogger(), linked, t.TempDir()); err == nil {
		t.Error("a link as the lock file was followed")
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" { //nolint:gosec // G304: the test's file
		t.Errorf("the file behind the link is %q", got)
	}
}
