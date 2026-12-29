package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/relay"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestInstallThrough(t *testing.T) {
	res := &enrollment.InstallArtifact{
		PlaintextDownloadToken: "dl_a.b", ServerEndpoint: "server:9443", ExpiresAt: time.Now().Add(5 * time.Minute),
		Through: &enrollment.InstallThrough{Ticket: "T", ExpiresAt: time.Now().Add(time.Hour), Gateways: []storage.RelayGateway{
			{HostID: "1", Hostname: "g", Addrs: []string{"10.0.0.1:7420", "[fd00::1]:7420"}},
		}},
	}
	// The through commands carry whatever CA the direct command carries (A): a
	// non-empty caPEM reaches each command, so it checks the server by that CA.
	const caPEM = "-----BEGIN CERTIFICATE-----\nab+/=\n-----END CERTIFICATE-----\n"
	l, until := installThrough(res, caPEM)
	if len(l) != 2 || until == nil || l[1].Address != "[fd00::1]:7420" || !strings.Contains(l[1].Command, relay.ProxyURL(l[1].Address, "T")) {
		t.Fatalf("%+v", l)
	}
	if !until.Equal(res.ExpiresAt) {
		t.Errorf("until %s, but the link in it is good until %s", until, res.ExpiresAt)
	}
	for _, h := range l {
		if strings.Contains(h.Command, " -k") || strings.Contains(h.Command, "download_tls") {
			t.Errorf("does not check the server: %s", h.Command)
		}
		if !strings.Contains(h.Command, `--cacert "$c"`) {
			t.Errorf("carries no CA though the server has one: %s", h.Command)
		}
	}
	// With no carried CA, the command carries none (it checks by system roots).
	if l0, _ := installThrough(res, ""); strings.Contains(l0[0].Command, "--cacert") {
		t.Errorf("carries a CA though none was given: %s", l0[0].Command)
	}
	res.TargetOS = "windows"
	if l, _ := installThrough(res, caPEM); l != nil {
		t.Errorf("for Windows: %v", l)
	}
	if l, _ := installThrough(&enrollment.InstallArtifact{}, caPEM); l != nil {
		t.Errorf("without a host to go through: %v", l)
	}
}

// curl gets the server's CA when it has one, and that is the only check — there
// is just one curl call, no second one that goes by the system's roots.
func TestRenderThrough_Runs(t *testing.T) {
	bin := t.TempDir()
	curl := `#!/bin/sh
echo x >>"$OUT/calls"
while [ $# -gt 0 ]; do [ "$1" = --cacert ] && cat "$2" >"$OUT/ca"; shift; done
echo 'echo ran "$PLATYPUS_ENROLL_THROUGH"'
`
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(curl), 0o700); err != nil {
		t.Fatal(err)
	}
	ca := "-----BEGIN CERTIFICATE-----\nab+/=\n-----END CERTIFICATE-----\n"
	for _, pem := range []string{"", ca} {
		out := t.TempDir()
		cmd := exec.Command("sh", "-c", renderThrough("https://join:T@10.0.0.1:7420", "server:9443", "dl_a.b", pem))
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OUT="+out)
		got, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(got)) != "ran https://join:T@10.0.0.1:7420" {
			t.Errorf("%s, %v", got, err)
		}
		if b, _ := os.ReadFile(filepath.Join(out, "ca")); string(b) != pem {
			t.Errorf("CA: %q", b)
		}
		if b, _ := os.ReadFile(filepath.Join(out, "calls")); strings.Count(string(b), "x") != 1 {
			t.Errorf("want exactly one curl call, got %q", b)
		}
	}
}

// With a carried CA and a certificate that does not match it, curl fails and the
// command runs nothing — there is no fallback to the system's roots.
func TestRenderThrough_NoFallback(t *testing.T) {
	bin := t.TempDir()
	// A curl that always fails (a wrong certificate) and prints no script.
	curl := "#!/bin/sh\necho x >>\"$OUT/calls\"\nexit 60\n"
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(curl), 0o700); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	ca := "-----BEGIN CERTIFICATE-----\nab+/=\n-----END CERTIFICATE-----\n"
	cmd := exec.Command("sh", "-c", renderThrough("https://join:T@10.0.0.1:7420", "server:9443", "dl_a.b", ca))
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OUT="+out)
	got, err := cmd.CombinedOutput()
	if strings.Contains(string(got), "ran ") {
		t.Errorf("ran a script despite a wrong certificate: %q", got)
	}
	// The failed fetch sets the exit code (F): piping curl into sh would have
	// returned sh's 0 and hidden the failure from Ansible and the like.
	if err == nil {
		t.Errorf("exited 0 though the fetch failed; output: %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "calls")); strings.Count(string(b), "x") != 1 {
		t.Errorf("want exactly one curl call (no fallback), got %q", b)
	}
}
