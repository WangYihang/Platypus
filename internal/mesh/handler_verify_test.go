package mesh

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func peerRequest(t *testing.T) *http.Request {
	t.Helper()
	certPEM, _ := mintLeafFromTestCA(t, randAgentID(t))
	blk, _ := pem.Decode(certPEM)
	leaf, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, LinkPath, nil)
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{leaf}}
	return r
}

func nodeWithVerifier(t *testing.T, vp PeerVerifier) *Node {
	t.Helper()
	ensureTestCA(t)
	n, err := NewNode(Config{Identity: mustIdentity(t), TrustedCAs: testCAPool, VerifyPeer: vp}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLinkHandler_PeerVerifierRefuses: a peer whose certificate
// chains but that the node's VerifyPeer refuses (revoked, not issued
// here) is turned away before the upgrade.
func TestLinkHandler_PeerVerifierRefuses(t *testing.T) {
	called := 0
	n := nodeWithVerifier(t, func(context.Context, *x509.Certificate) error {
		called++
		return errors.New("revoked")
	})
	h := NewLinkHandler(n, func() *x509.CertPool { return testCAPool })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, peerRequest(t))
	if w.Code != http.StatusUnauthorized || called != 1 {
		t.Fatalf("status=%d verifier calls=%d; want 401 after one call", w.Code, called)
	}
}

// TestLinkHandler_AcceptedPeerReachesUpgrade: an accepted peer gets
// past authentication (the plain test request then fails the
// WebSocket upgrade, not the certificate check).
func TestLinkHandler_AcceptedPeerReachesUpgrade(t *testing.T) {
	called := 0
	n := nodeWithVerifier(t, func(context.Context, *x509.Certificate) error {
		called++
		return nil
	})
	h := NewLinkHandler(n, func() *x509.CertPool { return testCAPool })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, peerRequest(t))
	if w.Code == http.StatusUnauthorized || called != 1 {
		t.Fatalf("status=%d verifier calls=%d; want past auth after one call", w.Code, called)
	}
}

// TestLinkHandler_NilPoolRefuses: no trusted CA refuses every peer
// rather than falling back to the system roots.
func TestLinkHandler_NilPoolRefuses(t *testing.T) {
	n := nodeWithVerifier(t, nil)
	h := NewLinkHandler(n, func() *x509.CertPool { return nil })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, peerRequest(t))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d; want 401", w.Code)
	}
}
