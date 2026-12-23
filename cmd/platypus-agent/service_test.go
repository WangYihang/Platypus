//go:build unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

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
	var dup *duplicateAgentError
	if !errors.As(err, &dup) {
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
