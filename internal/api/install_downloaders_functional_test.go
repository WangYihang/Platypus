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
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/shellquote"
)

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
			srv := serveScript(t, leaf, "touch "+shellquote.Sh(marker)+"\n", reached)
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
