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
		{name: "no signature", wantErr: "no signature", tamper: func(dist string) {
			_ = os.Remove(filepath.Join(dist, "checksums.txt.sig"))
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
				if st, err := os.Stat(filepath.Join(bin, "platypus-server")); err != nil || st.Mode().Perm() != 0o755 {
					t.Fatalf("installed binary: %v, %v; want mode 0755", st, err)
				}
				if entries, _ := os.ReadDir(bin); len(entries) != 1 {
					t.Fatalf("install dir holds %v, want only the binary", entries)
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

// TestInstallScriptKey keeps the key in install.sh the committed one, and
// checks that it is the one used when none is given.
func TestInstallScriptKey(t *testing.T) {
	pub, err := os.ReadFile("../release-signing.pub")
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	if want := "\nRELEASE_PUBKEY=\"" + strings.TrimSpace(string(pub)) + "\"\n"; !strings.Contains(string(script), want) {
		t.Fatal("RELEASE_PUBKEY in install.sh is not scripts/release-signing.pub")
	}
	if runtime.GOOS != "linux" {
		t.Skip("needs OpenSSL 3")
	}
	asset := fmt.Sprintf("platypus-server_%s_%s", runtime.GOOS, runtime.GOARCH)
	dist, _ := fakeSignedRelease(t, asset) // signed with a key that is not the project's
	srv := httptest.NewServer(http.StripPrefix("/o/r/releases/download/v9.9.9", http.FileServer(http.Dir(dist))))
	defer srv.Close()
	cmd := exec.Command("sh", "../install.sh")
	cmd.Env = append(os.Environ(), "PLATYPUS_VERSION=v9.9.9", "PLATYPUS_REPO=o/r",
		"PLATYPUS_DOWNLOAD_BASE="+srv.URL, "PLATYPUS_INSTALL_DIR="+t.TempDir(),
		"PLATYPUS_REQUIRE_SIGNATURE=1")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "does NOT verify") {
		t.Fatalf("release signed with another key: err=%v\n%s", err, out)
	}
}

// TestInstallScriptNewest: without a version it takes the highest final v2
// release, and a pre-release only while there is no final one.
func TestInstallScriptNewest(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("install.sh supports linux and darwin")
	}
	for want, tags := range map[string][]string{
		"v2.1.0":      {"v2.2.0-rc.1", "v2.0.1", "v2.1.0", "v2.0.0", "v1.6.0"},
		"v2.10.0":     {"v2.9.0", "v2.10.0", "v2.9.1"},
		"v2.0.0-rc.3": {"v2.0.0-rc.3", "v2.0.0-rc.2", "v1.6.0"},
	} {
		list := "["
		for _, tag := range tags {
			list += fmt.Sprintf("\n  {\n    \"tag_name\": %q,\n  }", tag)
		}
		tools := t.TempDir()
		// Gives the list of releases, and no file of any release.
		curl := "#!/bin/sh\nfor a; do case $a in https://api.github.com/*) printf '%s' '" + list + "' >\"$5\"; exit;; esac; done\nexit 22\n"
		if err := os.WriteFile(filepath.Join(tools, "curl"), []byte(curl), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "../install.sh")
		cmd.Env = append(os.Environ(), "PATH="+tools+":"+os.Getenv("PATH"), "PLATYPUS_VERSION=", "PLATYPUS_INSTALL_DIR="+t.TempDir())
		if out, _ := cmd.CombinedOutput(); !strings.Contains(string(out), "platypus-server "+want+" for ") {
			t.Errorf("of %v: %s, want %s", tags, out, want)
		}
	}
}

// TestInstallScriptUnsigned: without OpenSSL 3 the release installs, and
// a warning is the last line on stderr; PLATYPUS_REQUIRE_SIGNATURE refuses.
func TestInstallScriptUnsigned(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("install.sh supports linux and darwin")
	}
	asset := fmt.Sprintf("platypus-server_%s_%s", runtime.GOOS, runtime.GOARCH)
	dist, _ := fakeSignedRelease(t, asset)
	srv := httptest.NewServer(http.StripPrefix("/o/r/releases/download/v9.9.9", http.FileServer(http.Dir(dist))))
	defer srv.Close()
	tools := t.TempDir()
	if err := os.WriteFile(filepath.Join(tools, "openssl"), []byte("#!/bin/sh\necho LibreSSL 3.3.6\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(bin string, extra ...string) (string, error) {
		cmd := exec.Command("sh", "../install.sh")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		cmd.Env = append(append(os.Environ(), "PATH="+tools+":"+os.Getenv("PATH"),
			"PLATYPUS_VERSION=v9.9.9", "PLATYPUS_REPO=o/r",
			"PLATYPUS_DOWNLOAD_BASE="+srv.URL, "PLATYPUS_INSTALL_DIR="+bin), extra...)
		err := cmd.Run()
		return strings.TrimSpace(stderr.String()), err
	}
	bin := t.TempDir()
	out, err := run(bin)
	if err != nil {
		t.Fatalf("install.sh: %v\n%s", err, out)
	}
	if last := out[strings.LastIndex(out, "\n")+1:]; !strings.HasPrefix(last, "WARNING:") {
		t.Errorf("last line is %q, want a WARNING\n%s", last, out)
	}
	bin = t.TempDir()
	if out, err := run(bin, "PLATYPUS_REQUIRE_SIGNATURE=1"); err == nil {
		t.Errorf("installed without a signature check:\n%s", out)
	}
	if entries, _ := os.ReadDir(bin); len(entries) != 0 {
		t.Errorf("refused, but the install dir holds %v", entries)
	}
}

// TestInstallScriptCLI: --cli installs platypus-cli and nothing else.
func TestInstallScriptCLI(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("install.sh supports linux and darwin")
	}
	dist, pub := fakeSignedRelease(t, fmt.Sprintf("platypus-cli_%s_%s", runtime.GOOS, runtime.GOARCH))
	srv := httptest.NewServer(http.StripPrefix("/o/r/releases/download/v9.9.9", http.FileServer(http.Dir(dist))))
	defer srv.Close()
	bin := t.TempDir()
	path := os.Getenv("PATH")
	install := func(args ...string) (string, error) {
		cmd := exec.Command("sh", append([]string{"../install.sh"}, args...)...)
		cmd.Env = append(os.Environ(), "PATH="+path, "PLATYPUS_VERSION=v9.9.9", "PLATYPUS_REPO=o/r",
			"PLATYPUS_DOWNLOAD_BASE="+srv.URL, "PLATYPUS_INSTALL_DIR="+bin, "PLATYPUS_RELEASE_PUBKEY="+pub)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := install("--cli", "--service"); err == nil {
		t.Errorf("the CLI was installed as a service:\n%s", out)
	}
	out, err := install("--cli")
	if err != nil || !strings.Contains(out, "platypus-cli login") {
		t.Fatalf("install.sh --cli: %v\n%s", err, out)
	}
	if entries, _ := os.ReadDir(bin); len(entries) != 1 || entries[0].Name() != "platypus-cli" {
		t.Errorf("install dir holds %v, want only platypus-cli", entries)
	}

	// Without root, and with no sudo that works.
	tools := t.TempDir()
	for name, script := range map[string]string{"id": "#!/bin/sh\necho 1000\n", "sudo": "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path = tools + ":" + path
	const hint = `PLATYPUS_INSTALL_DIR="$HOME/.local/bin" sh -s -- --cli`
	bin = "/dev/null/bin" // nobody can write there, root neither
	if out, err := install("--cli"); err == nil || !strings.Contains(out, hint) {
		t.Errorf("no word of ~/.local/bin: %v\n%s", err, out)
	}
	bin = filepath.Join(t.TempDir(), ".local", "bin")
	if out, err := install("--cli"); err != nil || strings.Contains(out, hint) {
		t.Errorf("a new folder of one's own: %v\n%s", err, out)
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
