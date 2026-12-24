//go:build unix

package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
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

func TestKeepForwardingOff(t *testing.T) {
	plain := []string{"agent.exe", "--data-dir", `C:\a b`}
	flagged := append(slices.Clone(plain), "--no-forwarding")
	for _, tc := range []struct {
		name      string
		had, want []string
		off, kept bool
	}{
		{"not asked for", plain, plain, false, false},
		{"asked for", plain, flagged, true, false},
		{"asked for again", flagged, flagged, true, false},
		{"installed again without it", flagged, flagged, false, true},
	} {
		if got, kept := keepForwardingOff(tc.had, tc.off); !slices.Equal(got, tc.want) || kept != tc.kept {
			t.Errorf("%s: %q, %v", tc.name, got, kept)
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
