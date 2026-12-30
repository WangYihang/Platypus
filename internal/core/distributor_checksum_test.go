package core

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/enrollment"
)

// testArtifactSHA is the digest every platform of the test manifest
// lists; the fake sha256sum of prepareFakeScriptEnv reports it.
const testArtifactSHA = "abababababababababababababababababababababababababababababababab"

// testPlatforms is a live manifest listing the whole canonical matrix.
func testPlatforms() []ManifestArtifact {
	out := make([]ManifestArtifact, 0, len(canonicalAgentTargets))
	for _, tgt := range canonicalAgentTargets {
		out = append(out, ManifestArtifact{OS: tgt.OS, Arch: tgt.Arch, SHA256: testArtifactSHA})
	}
	return out
}

// renderInstallScript renders the POSIX script against testPlatforms.
func renderInstallScript(r *enrollment.ConsumeResult, pins installPins, distributorHost string, forceInsecureDownload bool) string {
	return renderInstallScriptForPlatforms(r, pins, distributorHost, forceInsecureDownload, testPlatforms())
}

// renderInstallScriptPS1 renders the PowerShell script against testPlatforms.
func renderInstallScriptPS1(r *enrollment.ConsumeResult, pins installPins, distributorHost string, forceInsecureDownload bool) string {
	return renderInstallScriptPS1ForPlatforms(r, pins, distributorHost, forceInsecureDownload, testPlatforms())
}

const fakeAgentBody = "#!/bin/sh\necho AGENT_RAN\n"

// prepareChecksumScriptEnv is prepareFakeScriptEnv with a curl that
// always writes the same fake agent and the system's real sha256 tool.
func prepareChecksumScriptEnv(t *testing.T) string {
	t.Helper()
	found := false
	for _, tool := range []string{"sha256sum", "shasum", "sha256", "openssl"} {
		if _, err := exec.LookPath(tool); err == nil {
			found = true
		}
	}
	if !found {
		t.Skip("no sha256 tool on this host")
	}
	binDir := prepareFakeScriptEnv(t)
	if err := os.Remove(binDir + "/sha256sum"); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, binDir, "curl", `#!/bin/sh
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) shift; out="$1" ;;
  esac
  shift
done
printf '#!/bin/sh\necho AGENT_RAN\n' > "$out"
`)
	return binDir
}

// The bootstrap script runs the downloaded agent only when its sha256
// matches the digest the manifest lists for the platform.
func TestRenderInstallScript_VerifiesSHA256(t *testing.T) {
	sum := sha256.Sum256([]byte(fakeAgentBody))
	good := hex.EncodeToString(sum[:])
	env := map[string]string{"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "x86_64"}
	for _, tc := range []struct {
		name    string
		listed  string
		wantRun bool
		wantMsg string
	}{
		{"match", good, true, ""},
		{"match upper-case listing", strings.ToUpper(good), true, ""},
		{"mismatch", testArtifactSHA, false, "sha256 mismatch for the downloaded agent"},
		{"none listed", "", false, "the server lists no sha256 for linux/amd64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binDir := prepareChecksumScriptEnv(t)
			platforms := []ManifestArtifact{{OS: "linux", Arch: "amd64", SHA256: tc.listed}}
			for _, insecure := range []bool{false, true} {
				script := renderInstallScriptForPlatforms(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", insecure, platforms)
				out, err := runGeneratedScript(t, script, binDir, env)
				ran := strings.Contains(out, "AGENT_RAN")
				if ran != tc.wantRun || (err == nil) != tc.wantRun {
					t.Fatalf("insecure=%v: ran=%v err=%v, want ran=%v\n%s", insecure, ran, err, tc.wantRun, out)
				}
				if tc.wantMsg != "" && !strings.Contains(out, tc.wantMsg) {
					t.Fatalf("insecure=%v: output missing %q:\n%s", insecure, tc.wantMsg, out)
				}
			}
		})
	}
}

// The served script is one function that only its last line calls, so a
// download cut short — a tool that returns a partial body (PHP returns 0 even
// then), or a closed connection — runs none of it. Every proper prefix of the
// script must run nothing, where the whole script runs the agent.
func TestRenderInstallScript_CutRunsNothing(t *testing.T) {
	binDir := prepareChecksumScriptEnv(t)
	sum := sha256.Sum256([]byte(fakeAgentBody))
	platforms := []ManifestArtifact{{OS: "linux", Arch: "amd64", SHA256: hex.EncodeToString(sum[:])}}
	env := map[string]string{"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "x86_64"}
	full := renderInstallScriptForPlatforms(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false, platforms)

	if out, err := runGeneratedScript(t, full, binDir, env); err != nil || !strings.Contains(out, "AGENT_RAN") {
		t.Fatalf("the whole script did not run the agent: err=%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimRight(full, "\n"), "\n")
	for i := 1; i < len(lines); i++ {
		cut := strings.Join(lines[:i], "\n") + "\n"
		if out, _ := runGeneratedScript(t, cut, binDir, env); strings.Contains(out, "AGENT_RAN") {
			t.Fatalf("a script cut after line %d of %d ran the agent:\n%s", i, len(lines), out)
		}
	}
}

// The download TLS mode is never handed to the agent: a forced
// insecure bootstrap download must not end up in anything persisted.
func TestRenderInstallScript_DoesNotExportDownloadTLS(t *testing.T) {
	script := renderInstallScript(testConsume(), testPinsWithCA, "distributor.example.com", true)
	if strings.Contains(script, "PLATYPUS_DOWNLOAD_TLS") {
		t.Fatalf("script exports the download TLS mode:\n%s", script)
	}
	if !strings.Contains(script, `verify_agent_sha256 "$BIN"`) {
		t.Fatalf("insecure script skips the sha256 check:\n%s", script)
	}
}

func TestRenderInstallScriptPS1_VerifiesSHA256(t *testing.T) {
	winSum := strings.Repeat("cd", 32)
	script := renderInstallScriptPS1ForPlatforms(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", true,
		[]ManifestArtifact{
			{OS: "windows", Arch: "amd64", SHA256: strings.ToUpper(winSum)},
			{OS: "linux", Arch: "amd64", SHA256: testArtifactSHA},
			{OS: "windows", Arch: "arm64", SHA256: "not-a-digest"},
		})
	for _, want := range []string{
		"if ($Arch -eq 'amd64') { $WantSha256 = '" + winSum + "' }",
		"Get-FileHash -Algorithm SHA256 -LiteralPath $Bin",
		"if ($GotSha256 -ne $WantSha256) { Remove-Item -Force -LiteralPath $Bin;",
		"refusing to run an unverified agent binary",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("PS1 script missing %q\n%s", want, script)
		}
	}
	if strings.Contains(script, testArtifactSHA) || strings.Contains(script, "not-a-digest") {
		t.Errorf("PS1 script lists a non-windows or malformed digest\n%s", script)
	}
	check := strings.Index(script, "$GotSha256 -ne $WantSha256")
	run := strings.Index(script, "& $Bin @Service --server")
	if check < 0 || run < 0 || check > run {
		t.Errorf("PS1 script runs the agent before checking its sha256\n%s", script)
	}
}
