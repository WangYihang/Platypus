package agent

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakeBootstrapBinary writes a stand-in for the temp binary the
// install script downloads, in a directory isBootstrapTempPath accepts.
func fakeBootstrapBinary(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	exe := filepath.Join(tmp, "platypus-agent-AbC123")
	if err := os.WriteFile(exe, []byte("verified agent bytes"), 0o700); err != nil {
		t.Fatal(err)
	}
	return exe
}

func readRebootCommand(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, rebootCommandFile))
	if err != nil {
		t.Fatalf("read reboot-command: %v", err)
	}
	return string(data)
}

// The reboot command must run the local binary, never download one:
// no curl, no URL, and never -k, even when the bootstrap download ran
// with TLS verification off.
func TestPersistRebootCommandRunsLocalBinary(t *testing.T) {
	exe := fakeBootstrapBinary(t)
	dir := t.TempDir()
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "https://example.test:443")
	t.Setenv("PLATYPUS_DOWNLOAD_TLS", "insecure")
	t.Setenv("PLATYPUS_CURL_BIN", "/usr/bin/curl")
	opts := &options.Options{RemoteHost: "example.test", RemotePort: 443}

	bin := persistRebootCommandFor(quietLogger(), opts, dir, exe)

	want := filepath.Join(dir, installedBinDir, agentBinaryName())
	if bin != want {
		t.Fatalf("installed binary = %q, want %q", bin, want)
	}
	got, err := os.ReadFile(bin)
	if err != nil || string(got) != "verified agent bytes" {
		t.Fatalf("installed binary content = %q, %v", got, err)
	}
	if fi, _ := os.Stat(bin); fi.Mode().Perm() != 0o700 {
		t.Fatalf("installed binary mode = %v, want 0700", fi.Mode().Perm())
	}
	cmd := readRebootCommand(t, dir)
	wantCmd := "export PLATYPUS_SERVER='example.test:443'; exec '" + bin + "' --detach"
	if cmd != wantCmd {
		t.Fatalf("reboot command = %q, want %q", cmd, wantCmd)
	}
	for _, bad := range []string{"curl", "-k", "https://", "--self-delete", "mktemp"} {
		if strings.Contains(cmd, bad) {
			t.Errorf("reboot command contains %q: %s", bad, cmd)
		}
	}
}

// Agents that wrote the old curl re-download form get it replaced on
// their first start with this code, even without the bootstrap env.
func TestPersistRebootCommandRewritesLegacyForm(t *testing.T) {
	exe := fakeBootstrapBinary(t)
	dir := t.TempDir()
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "")
	legacy := `d='/tmp'; b=$(mktemp "$d/platypus-agent-XXXXXX") || exit 1; '/usr/bin/curl' -fsSL --tlsv1.2 -k 'https://example.test/v1/artifacts/linux/amd64/latest' -o "$b" || { rm -f "$b"; exit 1; }; chmod 700 "$b" || { rm -f "$b"; exit 1; }; export PLATYPUS_SERVER='example.test:443'; exec "$b" --detach --self-delete`
	if err := os.WriteFile(filepath.Join(dir, rebootCommandFile), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, legacyRebootCAFile), []byte("ca"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := &options.Options{RemoteHost: "example.test", RemotePort: 443}

	bin := persistRebootCommandFor(quietLogger(), opts, dir, exe)
	if bin == "" {
		t.Fatal("legacy reboot command was not rewritten")
	}
	cmd := readRebootCommand(t, dir)
	if strings.Contains(cmd, "curl") || !strings.Contains(cmd, "exec '"+bin+"' --detach") {
		t.Fatalf("reboot command not rewritten to the local form: %s", cmd)
	}
	if _, err := os.Stat(filepath.Join(dir, legacyRebootCAFile)); !os.IsNotExist(err) {
		t.Fatalf("legacy reboot CA file left behind: %v", err)
	}
}

// An agent that is not a bootstrap temp file is already installed;
// the reboot command runs it in place and nothing is copied.
func TestPersistRebootCommandInstalledBinaryInPlace(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "usr-local-bin", "platypus-agent")
	dir := t.TempDir()
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "https://example.test")
	opts := &options.Options{DataDir: dir}

	bin := persistRebootCommandFor(quietLogger(), opts, dir, exe)
	if bin != exe {
		t.Fatalf("binary = %q, want the running one %q", bin, exe)
	}
	if _, err := os.Stat(filepath.Join(dir, installedBinDir)); !os.IsNotExist(err) {
		t.Fatalf("an installed agent was copied: %v", err)
	}
	if got, want := readRebootCommand(t, dir), "exec '"+exe+"' --detach --data-dir '"+dir+"'"; got != want {
		t.Fatalf("reboot command = %q, want %q", got, want)
	}
}

func TestRebootCommandRejectsCronSpecials(t *testing.T) {
	if _, err := rebootCommand("/opt/100%/platypus-agent", &options.Options{}); err == nil {
		t.Fatal("expected a path with % to be refused")
	}
	if _, err := rebootCommand("/opt/a\nb", &options.Options{}); err == nil {
		t.Fatal("expected a path with a newline to be refused")
	}
}

func TestPersistRebootCommandNoEnvIsNoop(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "")
	persistRebootCommand(quietLogger(), &options.Options{DataDir: dir})
	if _, err := os.Stat(filepath.Join(dir, rebootCommandFile)); !os.IsNotExist(err) {
		t.Fatalf("reboot-command should not exist without bootstrap env, err=%v", err)
	}
}

// A host that refuses forwarding must still do so after a reboot.
func TestRebootCommandKeepsNoForwarding(t *testing.T) {
	for _, off := range []bool{true, false} {
		cmd, err := rebootCommand("/opt/platypus-agent", &options.Options{NoForwarding: off})
		if err != nil || strings.Contains(cmd, " --no-forwarding") != off {
			t.Errorf("NoForwarding %v: %q, %v", off, cmd, err)
		}
	}
}

func TestRebootWarning(t *testing.T) {
	bare, cron := t.TempDir(), t.TempDir()
	for _, dir := range []string{"etc/cron.d", "usr/sbin/crond"} {
		if err := os.MkdirAll(filepath.Join(cron, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		goos, root string
		uid        int
		want       string // what the warning starts with, "" for none
	}{
		{"linux", cron, 0, ""},
		{"linux", cron, 1000, "not started as root"},
		{"linux", bare, 0, "this host has no cron"},
		{"darwin", cron, 0, "the agent will not start again"},
	} {
		got := rebootWarning(tc.goos, tc.uid, tc.root)
		if (got == "") != (tc.want == "") || !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s, uid %d: %q; want %q", tc.goos, tc.uid, got, tc.want)
		}
	}
}
