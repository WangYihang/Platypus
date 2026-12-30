//go:build linux

package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/shellquote"
)

// completeScript is a one-line install script that ends with the marker php and
// ruby check for, so a served body stands in for the real install script.
func completeScript(body string) string { return body + core.InstallScriptEndMarker + "\n" }

// TestInstallCommandStrict_RealTools runs the strict install command of each
// tool that is on this machine against a server with the server's own CA, an
// impostor with a CA of its own, a certificate renewed under the same CA, and
// an expired one. The command carries the right CA every time. "ran" means the
// downloaded script ran (it writes a marker file). The right and the renewed
// certificate must run; the impostor and the expired one must not, and the
// impostor must get no request to run a script from.
//
// Linux only, and each tool is skipped when it is not installed. BSD fetch/ftp,
// Windows PowerShell and macOS curl are not exercised here (see the design's
// not-tried list); their command shape is covered in the unit tests.
func TestInstallCommandStrict_RealTools(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no POSIX shell")
	}
	caCert, caKey, caPEM := makeTestCA(t)

	now := time.Now()
	leaves := map[string]tls.Certificate{
		"right":    leafUnder(t, caCert, caKey, now.Add(-time.Hour), now.Add(24*time.Hour)),
		"renewed":  leafUnder(t, caCert, caKey, now, now.Add(240*time.Hour)),
		"expired":  leafUnder(t, caCert, caKey, now.Add(-48*time.Hour), now.Add(-time.Hour)),
		"impostor": impostorLeaf(t, now.Add(24*time.Hour)),
	}
	wantRun := map[string]bool{"right": true, "renewed": true, "expired": false, "impostor": false}

	tools := []struct {
		name   string
		render func(url string, opts renderOpts) string
	}{
		{"curl", renderCurl}, {"wget", renderWget}, {"python3", renderPython3},
		{"php", renderPHP}, {"ruby", renderRuby},
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool.name); err != nil {
			t.Logf("skip %s: not installed", tool.name)
			continue
		}
		for state, leaf := range leaves {
			marker := filepath.Join(t.TempDir(), tool.name+"-"+state)
			reached := make(chan struct{}, 1)
			srv := serveScript(t, leaf, completeScript("touch "+shellquote.Sh(marker)+"\n"), reached)
			cmd := tool.render(srv.URL+"/install", renderOpts{caPEM: caPEM})
			_ = exec.Command("sh", "-c", cmd).Run()
			srv.Close()

			ran := fileExists(marker)
			if ran != wantRun[state] {
				t.Errorf("%s/%s: ran=%v, want %v\n  command: %s", tool.name, state, ran, wantRun[state], cmd)
			}
			if state == "impostor" {
				select {
				case <-reached:
					t.Errorf("%s/impostor: the impostor received a request", tool.name)
				default:
				}
			}
		}
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// TestInstallWget_RefusesBusyBox: a BusyBox wget does not verify TLS, so the
// wget command must refuse it, name curl, run nothing and exit non-zero —
// rather than fetch and run a script over an unchecked connection.
func TestInstallWget_RefusesBusyBox(t *testing.T) {
	busybox, err := exec.LookPath("busybox")
	if err != nil {
		t.Skip("no busybox")
	}
	caCert, caKey, caPEM := makeTestCA(t)
	leaf := leafUnder(t, caCert, caKey, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	marker := filepath.Join(t.TempDir(), "ran")
	srv := serveScript(t, leaf, "touch "+shellquote.Sh(marker)+"\n", make(chan struct{}, 1))
	defer srv.Close()

	// A PATH where `wget` is BusyBox.
	bin := t.TempDir()
	if err := os.Symlink(busybox, filepath.Join(bin, "wget")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", renderWget(srv.URL+"/install", renderOpts{caPEM: caPEM}))
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("BusyBox wget command exited 0, want non-zero; output: %s", out)
	}
	if fileExists(marker) {
		t.Errorf("BusyBox wget command ran the script; output: %s", out)
	}
	if !strings.Contains(string(out), "curl") {
		t.Errorf("BusyBox wget refusal does not name curl: %s", out)
	}
}

// TestInstallCommand_FailsLoudly: against a server the carried CA does not
// vouch for, the command runs nothing, says so, and exits non-zero (so Ansible
// and the like see the failure, and a silent tool does not hide it).
func TestInstallCommand_FailsLoudly(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	_, _, caPEM := makeTestCA(t) // a CA the server does not use
	impostor := impostorLeaf(t, time.Now().Add(24*time.Hour))
	marker := filepath.Join(t.TempDir(), "ran")
	srv := serveScript(t, impostor, "touch "+shellquote.Sh(marker)+"\n", make(chan struct{}, 1))
	defer srv.Close()

	cmd := exec.Command("sh", "-c", renderCurl(srv.URL+"/install", renderOpts{caPEM: caPEM}))
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("command exited 0 against a wrong certificate; output: %s", out)
	}
	if fileExists(marker) {
		t.Errorf("command ran the script against a wrong certificate; output: %s", out)
	}
	if !strings.Contains(string(out), "Nothing was run") {
		t.Errorf("command did not print the failure message: %s", out)
	}
}

// TestInstallCommand_PastesInEveryShell runs the strict command of each tool,
// as it is, through dash, bash, zsh, tcsh and fish — the sh -c wrapper must let
// every one of them parse and run it, and the command must fetch over the
// server's own CA and run the script (it writes a marker). This is the csh/fish
// paste test, and it also exercises the PHP/Ruby/Python quoting end to end.
func TestInstallCommand_PastesInEveryShell(t *testing.T) {
	caCert, caKey, caPEM := makeTestCA(t)
	leaf := leafUnder(t, caCert, caKey, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))

	tools := []struct {
		name   string
		render func(url string, opts renderOpts) string
	}{
		{"curl", renderCurl}, {"wget", renderWget}, {"python3", renderPython3},
		{"php", renderPHP}, {"ruby", renderRuby},
	}
	shells := []string{"dash", "bash", "zsh", "tcsh", "fish"}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool.name); err != nil {
			t.Logf("skip %s: not installed", tool.name)
			continue
		}
		for _, sh := range shells {
			shPath, err := exec.LookPath(sh)
			if err != nil {
				t.Logf("skip shell %s: not installed", sh)
				continue
			}
			marker := filepath.Join(t.TempDir(), tool.name+"-"+sh)
			srv := serveScript(t, leaf, completeScript("touch "+shellquote.Sh(marker)+"\n"), make(chan struct{}, 1))
			cmd := tool.render(srv.URL+"/install", renderOpts{caPEM: caPEM})
			// Paste into the shell: write the command verbatim to a file and
			// let that shell parse it, as a paste would.
			file := filepath.Join(t.TempDir(), "cmd")
			if err := os.WriteFile(file, []byte(cmd+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			out, _ := exec.Command(shPath, file).CombinedOutput()
			srv.Close()
			if !fileExists(marker) {
				t.Errorf("%s via %s: did not run\n  command: %s\n  output: %s", tool.name, sh, cmd, out)
			}
		}
	}
}

// TestInstall_RefuseIncomplete: a tool that reports success on an empty or cut
// answer (no Content-Length, a reset connection) must not run a half script.
// S1 moved the completeness check into assembleUnix, so every unix tool — not
// just php and ruby, which read the whole body before running — refuses a body
// that is empty or (as a script) missing its end marker. A complete body runs.
func TestInstall_RefuseIncomplete(t *testing.T) {
	caCert, caKey, caPEM := makeTestCA(t)
	leaf := leafUnder(t, caCert, caKey, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))

	for _, tool := range []struct {
		name   string
		render func(url string, opts renderOpts) string
	}{{"curl", renderCurl}, {"wget", renderWget}, {"python3", renderPython3}, {"php", renderPHP}, {"ruby", renderRuby}} {
		if _, err := exec.LookPath(tool.name); err != nil {
			t.Logf("skip %s: not installed", tool.name)
			continue
		}
		for _, tc := range []struct {
			kind    string
			body    string
			wantRun bool
		}{
			{"complete", completeScript("touch MARKER\n"), true},
			// A script whose last line (the end marker) never arrived.
			{"truncated", "touch MARKER\n", false},
			{"empty", "", false},
		} {
			marker := filepath.Join(t.TempDir(), "ran")
			body := strings.Replace(tc.body, "MARKER", marker, 1)
			srv := serveBytes(t, leaf, body)
			cmd := exec.Command("sh", "-c", tool.render(srv.URL+"/install", renderOpts{caPEM: caPEM}))
			out, err := cmd.CombinedOutput()
			srv.Close()

			if ran := fileExists(marker); ran != tc.wantRun {
				t.Errorf("%s/%s: ran=%v, want %v\n  output: %s", tool.name, tc.kind, ran, tc.wantRun, out)
			}
			if !tc.wantRun && err == nil {
				t.Errorf("%s/%s: exited 0, want non-zero\n  output: %s", tool.name, tc.kind, out)
			}
		}
	}
}

// TestInstallWget_RefusesRedirect: the server never redirects this download, so
// the wget command must refuse any redirect rather than follow it to a script
// the carried CA never vouched for. GNU wget 1.21.4 follows an https→https
// redirect under --https-only, so the command uses --max-redirect=0.
func TestInstallWget_RefusesRedirect(t *testing.T) {
	if _, err := exec.LookPath("wget"); err != nil {
		t.Skip("no wget")
	}
	caCert, caKey, caPEM := makeTestCA(t)
	leaf := leafUnder(t, caCert, caKey, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	evil := filepath.Join(t.TempDir(), "evil")

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "elsewhere") {
			_, _ = io.WriteString(w, completeScript("touch "+shellquote.Sh(evil)+"\n"))
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}}
	srv.StartTLS()
	defer srv.Close()

	cmd := exec.Command("sh", "-c", renderWget(srv.URL+"/install", renderOpts{caPEM: caPEM}))
	out, err := cmd.CombinedOutput()
	if fileExists(evil) {
		t.Errorf("wget followed the redirect and ran the script; output: %s", out)
	}
	if err == nil {
		t.Errorf("wget command exited 0 on a redirect, want non-zero; output: %s", out)
	}
}

// serveBytes is serveScript without the complete-script marker: it returns body
// exactly, so a test can serve a truncated or empty body.
func serveBytes(t *testing.T, leaf tls.Certificate, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// serveScript starts a TLS server presenting leaf that returns body for any
// path, and signals reached on the first request.
func serveScript(t *testing.T, leaf tls.Certificate, body string, reached chan<- struct{}) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case reached <- struct{}{}:
		default:
		}
		_, _ = io.WriteString(w, body)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// makeTestCA returns a CA certificate, its key, and its PEM.
func makeTestCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Platypus Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(100 * 365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// leafUnder makes a 127.0.0.1 server certificate signed by ca, valid in the
// given window.
func leafUnder(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, notBefore, notAfter time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: notBefore, NotAfter: notAfter, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// impostorLeaf is a self-signed 127.0.0.1 certificate from a CA the install
// command does not carry.
func impostorLeaf(t *testing.T, notAfter time.Time) tls.Certificate {
	t.Helper()
	ca, key, _ := makeTestCA(t)
	return leafUnder(t, ca, key, time.Now().Add(-time.Hour), notAfter)
}
