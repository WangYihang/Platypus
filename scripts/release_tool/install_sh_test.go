package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestInstallScript runs scripts/install.sh against a local mirror of a
// signed release: a good release installs, a tampered binary or a
// checksums.txt signed by another key is refused.
func TestInstallScript(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("install.sh supports linux and darwin")
	}
	for _, tool := range []string{"sh", "curl", "openssl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	asset := fmt.Sprintf("platypus-server_%s_%s", runtime.GOOS, runtime.GOARCH)
	cases := []struct {
		name    string
		tamper  func(dist string)
		wantErr string
	}{
		{name: "good"},
		{name: "bad checksum", wantErr: "sha256 mismatch", tamper: func(dist string) {
			_ = os.WriteFile(filepath.Join(dist, asset), []byte("#!/bin/sh\necho evil\n"), 0o755)
		}},
		{name: "unknown key", wantErr: "does NOT verify", tamper: func(dist string) {
			other := t.TempDir()
			_ = keygen(filepath.Join(other, "s"), filepath.Join(other, "p"), &bytes.Buffer{})
			_ = signRelease(filepath.Join(other, "s"), filepath.Join(dist, "checksums.txt"), "v9.9.9", "stable")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dist, pub := fakeSignedRelease(t, asset)
			if tc.tamper != nil {
				tc.tamper(dist)
			}
			srv := httptest.NewServer(http.StripPrefix("/o/r/releases/download/v9.9.9", http.FileServer(http.Dir(dist))))
			defer srv.Close()
			bin := t.TempDir()
			cmd := exec.Command("sh", "../install.sh")
			cmd.Env = append(os.Environ(),
				"PLATYPUS_VERSION=v9.9.9", "PLATYPUS_REPO=o/r",
				"PLATYPUS_DOWNLOAD_BASE="+srv.URL,
				"PLATYPUS_INSTALL_DIR="+bin,
				"PLATYPUS_RELEASE_PUBKEY="+pub,
			)
			out, err := cmd.CombinedOutput()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("install.sh: %v\n%s", err, out)
				}
				if got, _ := exec.Command(filepath.Join(bin, "platypus-server")).Output(); strings.TrimSpace(string(got)) != "v9.9.9" {
					t.Fatalf("installed binary prints %q\n%s", got, out)
				}
				return
			}
			if err == nil || !strings.Contains(string(out), tc.wantErr) {
				t.Fatalf("want failure %q, got err=%v\n%s", tc.wantErr, err, out)
			}
			if _, err := os.Stat(filepath.Join(bin, "platypus-server")); err == nil {
				t.Fatal("refused release was installed anyway")
			}
		})
	}
}

// fakeSignedRelease writes a release dir with one server "binary", an
// agent, checksums.txt and the signatures; it returns the dir and the
// base64 public key.
func fakeSignedRelease(t *testing.T, asset string) (string, string) {
	t.Helper()
	dist, keys := t.TempDir(), t.TempDir()
	if err := keygen(filepath.Join(keys, "s"), filepath.Join(keys, "p"), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		asset:                        "#!/bin/sh\necho v9.9.9\n",
		"platypus-agent_linux_amd64": "agent",
	}
	var lines []string
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dist, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(body))
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+name)
	}
	if err := os.WriteFile(filepath.Join(dist, "checksums.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := signRelease(filepath.Join(keys, "s"), filepath.Join(dist, "checksums.txt"), "v9.9.9", "stable"); err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(filepath.Join(keys, "p"))
	return dist, strings.TrimSpace(string(pub))
}
