package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// The ingress asks a mesh peer for its certificate and a browser for none.
func TestOnlyMeshPeersAreAskedForACertificate(t *testing.T) {
	presented := make(chan int, 1)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		presented <- len(r.TLS.PeerCertificates)
		if c, err := websocket.Accept(w, r, nil); err == nil {
			_ = c.CloseNow()
		}
	}))
	some := httptest.NewTLSServer(nil)
	defer some.Close()
	certs := some.TLS.Certificates
	srv.TLS = askMeshPeers(&tls.Config{Certificates: certs, MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}})
	srv.StartTLS()
	defer srv.Close()

	asked := false
	client := func() *tls.Config {
		asked = false
		return &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // G402: a test server
			MinVersion:         tls.VersionTLS12,
			// As internal/mesh dials.
			NextProtos: []string{"h2", "http/1.1"},
			GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
				asked = true
				return &certs[0], nil
			},
		}
	}

	conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), client())
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if asked {
		t.Error("a browser was asked for a certificate")
	}

	ws, _, err := websocket.Dial(t.Context(), strings.Replace(srv.URL, "https", "wss", 1), &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{TLSClientConfig: client()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = ws.CloseNow()
	if n := <-presented; !asked || n != 1 {
		t.Errorf("a mesh peer was asked: %v, and presented %d certificates; want 1", asked, n)
	}
}
