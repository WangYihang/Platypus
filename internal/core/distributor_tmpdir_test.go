package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The strict command installs with any TMPDIR: the path of the server's CA
// stays one argument, and a checksum tool says nothing about the name.
func TestInstallScript_OddTMPDIR(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(fakeAgentBody))
	}))
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	sum := sha256.Sum256([]byte(fakeAgentBody))
	script := renderInstallScriptForPlatforms(testConsume(), installPins{ServerKey: testServerKey, TLSCAPEM: string(ca)},
		srv.Listener.Addr().String(), false, []ManifestArtifact{{OS: "linux", Arch: "amd64", SHA256: hex.EncodeToString(sum[:])}})

	// Each finds one downloader and one checksum tool. The shell of busybox
	// prefers a wget of its own, which knows no --ca-certificate.
	for _, tools := range [][]string{{"sh", "curl", "sha256sum"}, {"sh", "wget", "shasum"}, {"sh", "curl", "openssl"}, {"busybox", "curl", "sha256sum"}} {
		t.Run(strings.Join(tools, " "), func(t *testing.T) {
			bin := t.TempDir()
			for _, name := range append([]string{"mktemp", "chmod", "tr", "base64", "grep"}, tools...) {
				path, err := exec.LookPath(name)
				if err != nil {
					t.Skip(err)
				}
				if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
					t.Fatal(err)
				}
			}
			writeExecutable(t, bin, "uname", "#!/bin/sh\n[ \"$1\" = -m ] && echo x86_64 || echo Linux\n")
			tmp := filepath.Join(t.TempDir(), "a b\\c\nd")
			if err := os.Mkdir(tmp, 0o700); err != nil {
				t.Fatal(err)
			}
			// t.TempDir removes the files; an rm may be a wrapper that needs more of PATH.
			args := []string{"-c", "rm() { :; }\n" + script}
			if tools[0] == "busybox" {
				args = append([]string{"sh"}, args...)
			}
			cmd := exec.Command(filepath.Join(bin, tools[0]), args...) //nolint:gosec // G204: the shells above
			cmd.Env = []string{"PATH=" + bin, "TMPDIR=" + tmp}
			if out, err := cmd.CombinedOutput(); err != nil || string(out) != "AGENT_RAN\n" {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}
