package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/releases"
)

func TestKeygenRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	secret, pub := filepath.Join(dir, ".release-signing.secret"), filepath.Join(dir, "release-signing.pub")
	if err := keygen(secret, pub, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(secret)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("secret mode = %v, %v", st.Mode().Perm(), err)
	}
	if err := checkPair(secret, pub); err != nil {
		t.Fatalf("checkPair: %v", err)
	}
	before, _ := os.ReadFile(secret)
	if err := keygen(secret, pub, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("second keygen: %v", err)
	}
	if after, _ := os.ReadFile(secret); !bytes.Equal(before, after) {
		t.Fatal("secret overwritten")
	}
	// A pub file alone (e.g. committed, secret lost) also blocks keygen.
	_ = os.Remove(secret)
	if err := keygen(secret, pub, &bytes.Buffer{}); err == nil {
		t.Fatal("keygen replaced the committed public key")
	}
}

func TestCheckPairMismatch(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{a, b} {
		if err := keygen(filepath.Join(d, "s"), filepath.Join(d, "p"), &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkPair(filepath.Join(a, "s"), filepath.Join(b, "p")); err == nil {
		t.Fatal("mismatched pair accepted")
	}
	if err := checkPair(filepath.Join(a, "missing"), filepath.Join(a, "p")); err == nil {
		t.Fatal("missing secret accepted")
	}
}

func TestSignManifest(t *testing.T) {
	dir := t.TempDir()
	secret, pub := filepath.Join(dir, "s"), filepath.Join(dir, "p")
	if err := keygen(secret, pub, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "stable.json")
	data := []byte(`{"version":"v2.0.0-rc.1","artifacts":[]}`)
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"sign-manifest", "-secret", secret, "-manifest", manifestPath}); err != nil {
		t.Fatalf("sign-manifest: %v", err)
	}
	gotSig, err := os.ReadFile(manifestPath + releases.SignatureSuffix)
	if err != nil {
		t.Fatal(err)
	}
	key, err := loadPub(pub)
	if err != nil {
		t.Fatal(err)
	}
	if err := releases.Verify(key, data, gotSig); err != nil {
		t.Fatalf("manifest signature: %v", err)
	}
	if err := run([]string{"sign-manifest", "-secret", secret}); err == nil {
		t.Fatal("missing -manifest accepted")
	}
}

func TestDescribeRelease(t *testing.T) {
	dir := t.TempDir()
	secret, pub := filepath.Join(dir, "s"), filepath.Join(dir, "p")
	if err := keygen(secret, pub, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("0a", 32)
	for name, text := range map[string]string{"server.json": `{"containerimage.digest":"` + digest + `"}`, "none.json": `{}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	describe := func(version, metadata string) error {
		return run([]string{"describe", "-secret", secret, "-dir", dir, "-version", version, "-secure-from", "../secure-from", "-images", "server=" + filepath.Join(dir, metadata)})
	}
	if describe("v9.0.0", "none.json") == nil || describe("v1.0.0", "server.json") == nil {
		t.Error("an image without a digest, or a version older than secure-from, is accepted")
	}
	if err := describe("v9.0.0", "server.json"); err != nil {
		t.Fatal(err)
	}
	key, err := loadPub(pub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := verifiedFile(key, filepath.Join(dir, releases.ReleaseAsset))
	if err != nil {
		t.Fatal(err)
	}
	r, err := releases.ParseRelease(raw, "v9.0.0")
	if err != nil || r.Images["server"] != digest || r.SchemaRequires < 49 || r.Schema < r.SchemaRequires {
		t.Fatalf("%+v, %v", r, err)
	}
}

func TestParseAgentAsset(t *testing.T) {
	cases := map[string][2]string{
		"platypus-agent_linux_amd64":       {"linux", "amd64"},
		"platypus-agent_windows_arm64.exe": {"windows", "arm64"},
		"platypus-agent_linux_mips64le":    {"linux", "mips64le"},
	}
	for name, want := range cases {
		goos, arch, ok := parseAgentAsset(name)
		if !ok || goos != want[0] || arch != want[1] {
			t.Errorf("%s = %s/%s %v", name, goos, arch, ok)
		}
	}
	for _, name := range []string{"platypus-server_linux_amd64", "platypus-agent_linux", "checksums.txt", "platypus-agent_linux_arm_v7"} {
		if _, _, ok := parseAgentAsset(name); ok {
			t.Errorf("%s parsed as an agent binary", name)
		}
	}
}

// sign-release then verify, as the release pipeline runs them; then the
// server's verifier accepts the result.
func TestSignReleaseRoundTrip(t *testing.T) {
	keys, dist := t.TempDir(), t.TempDir()
	secret, pub := filepath.Join(keys, "s"), filepath.Join(keys, "p")
	if err := keygen(secret, pub, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for name, body := range map[string]string{
		"platypus-agent_linux_amd64":       "agent-linux",
		"platypus-agent_windows_amd64.exe": "agent-windows",
		"platypus-server_linux_amd64":      "server",
	} {
		if err := os.WriteFile(filepath.Join(dist, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(body))
		lines = append(lines, fmt.Sprintf("%s  %s", hex.EncodeToString(sum[:]), name))
	}
	checksums := filepath.Join(dist, "checksums.txt")
	if err := os.WriteFile(checksums, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"sign-release", "-secret", secret, "-checksums", checksums, "-version", "v2.0.0-rc.1"}); err != nil {
		t.Fatalf("sign-release: %v", err)
	}
	if err := verifyRelease(pub, dist, &bytes.Buffer{}); err != nil {
		t.Fatalf("verify: %v", err)
	}

	raw, _ := os.ReadFile(filepath.Join(dist, releases.AgentManifestAsset))
	sig, _ := os.ReadFile(filepath.Join(dist, releases.AgentManifestAsset+releases.SignatureSuffix))
	b64, _ := os.ReadFile(pub)
	key, err := releases.ParsePublicKey(string(b64))
	if err != nil || releases.Verify(key, raw, sig) != nil {
		t.Fatalf("server-side verification failed: %v", err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Version != "v2.0.0-rc.1" || len(m.Artifacts) != 2 {
		t.Fatalf("manifest = %+v, %v", m, err)
	}

	// A tampered binary fails verification.
	if err := os.WriteFile(filepath.Join(dist, "platypus-agent_linux_amd64"), []byte("evil"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyRelease(pub, dist, &bytes.Buffer{}); err == nil {
		t.Fatal("tampered binary verified")
	}
	// So does a manifest signed by another key.
	other := t.TempDir()
	_ = keygen(filepath.Join(other, "s"), filepath.Join(other, "p"), &bytes.Buffer{})
	if err := verifyRelease(filepath.Join(other, "p"), dist, &bytes.Buffer{}); !errors.Is(err, releases.ErrSignature) {
		t.Fatalf("unknown key: %v", err)
	}
}

func TestCheckImageAgents(t *testing.T) {
	dir := t.TempDir()
	checksums := filepath.Join(dir, "checksums.txt")
	image := filepath.Join(dir, "image")
	if err := checkImageAgents(image, checksums, io.Discard); err == nil {
		t.Error("nothing to compare passes")
	}
	sums := ""
	for _, name := range []string{"linux/arm64/platypus-agent", "windows/amd64/platypus-agent.exe"} {
		file := filepath.Join(image, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o750), os.WriteFile(file, []byte(name), 0o600)); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(name))
		sums += hex.EncodeToString(sum[:]) + "  platypus-agent_" + strings.NewReplacer("/platypus-agent", "", "/", "_").Replace(name) + "\n"
	}
	if err := os.WriteFile(checksums, []byte(sums), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkImageAgents(image, checksums, io.Discard); err != nil {
		t.Error(err)
	}
	if err := os.WriteFile(filepath.Join(image, "windows/amd64/platypus-agent.exe"), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkImageAgents(image, checksums, io.Discard); err == nil || !strings.Contains(err.Error(), "platypus-agent_windows_amd64.exe") {
		t.Errorf("another agent: %v", err)
	}
}
