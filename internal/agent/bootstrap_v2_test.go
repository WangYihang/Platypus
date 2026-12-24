package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// BootstrapV2 wires LoadIdentity / Enroll / SaveIdentity / Dial into
// a single "get me a live v2 session" call. Tests cover reuse of an
// enrolled identity, server-key pinning and rotation, approval
// verdicts and the "no PAT and no identity" hard error.

// linkTestPKI mints a throwaway CA + server cert + pre-signed agent
// client cert, plus bytes you can drop into an Identity for the
// "already-enrolled" path. Self-contained so this test file doesn't
// depend on internal/pki.
type linkTestPKI struct {
	caPool    *x509.CertPool
	caPEM     []byte
	serverTLS tls.Certificate

	agentKey     ed25519.PrivateKey
	agentCertPEM []byte
}

func mintLinkTestPKI(t *testing.T, agentID, projectID string) *linkTestPKI {
	t.Helper()
	caPub, caPriv, _ := ed25519.GenerateKey(rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "bootstrap-test-ca"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caPub, caPriv)
	caCert, _ := x509.ParseCertificate(caDER)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caPool := x509.NewCertPool()
	caPool.AddCert(caCert)

	srvPub, srvPriv, _ := ed25519.GenerateKey(rand.Reader)
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "bootstrap-test-server"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:     []string{"localhost"},
	}
	srvDER, _ := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, srvPub, caPriv)
	srvTLS := tls.Certificate{Certificate: [][]byte{srvDER}, PrivateKey: srvPriv}

	// Pre-generate an agent key + cert with proper URI SANs so the
	// "already enrolled" test can drop them straight into an Identity.
	agentPub, agentPriv, _ := ed25519.GenerateKey(rand.Reader)
	agentURI, _ := url.Parse("platypus://agent/" + agentID)
	projectURI, _ := url.Parse("platypus://project/" + projectID)
	agentTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: agentID},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{agentURI, projectURI},
	}
	agentDER, _ := x509.CreateCertificate(rand.Reader, agentTmpl, caCert, agentPub, caPriv)
	agentPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: agentDER})

	return &linkTestPKI{
		caPool:       caPool,
		caPEM:        caPEM,
		serverTLS:    srvTLS,
		agentKey:     agentPriv,
		agentCertPEM: agentPEM,
	}
}

// stubLinkServer stands up a TLS server that accepts the agent link
// at /api/v1/agent/link with serverKey, answers with welcome, and runs
// a yamux server session long enough for Bootstrap's happy path to
// exercise the full chain. It records the certificate (DER) each
// agent presented inside the handshake.
func stubLinkServer(t *testing.T, pki *linkTestPKI, serverKey link.StaticKey, welcome link.Welcome) (*httptest.Server, chan []byte) {
	t.Helper()
	certs := make(chan []byte, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/agent/link", func(w http.ResponseWriter, r *http.Request) {
		peer, err := link.Accept(w, r, link.ServerConfig{Keys: link.StaticKeys(serverKey)})
		if err != nil {
			return
		}
		certs <- peer.Hello.Cert
		conn, err := peer.Respond(welcome)
		if err != nil || conn == nil {
			return
		}
		sess, err := link.NewServerSession(conn)
		if err != nil {
			return
		}
		defer func() { _ = sess.Close() }()
		for {
			_, stream, err := sess.Accept()
			if err != nil {
				return
			}
			_ = stream.Close()
		}
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{pki.serverTLS},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	return srv, certs
}

// saveEnrolled writes pki's agent identity as the active enrollment
// under root, pinning serverKeys.
func saveEnrolled(t *testing.T, root string, pki *linkTestPKI, serverKeys ...string) string {
	t.Helper()
	fp, err := CAFingerprint(pki.caPEM)
	if err != nil {
		t.Fatalf("CAFingerprint: %v", err)
	}
	sub := IdentitySubdir(root, fp)
	if err := SaveIdentity(sub, pki.agentKey, pki.agentCertPEM, pki.caPEM); err != nil {
		t.Fatalf("SaveIdentity: %v", err)
	}
	if err := SaveServerTrust(sub, serverKeys, pki.caPEM); err != nil {
		t.Fatalf("SaveServerTrust: %v", err)
	}
	if err := WriteActive(root, fp); err != nil {
		t.Fatalf("WriteActive: %v", err)
	}
	return sub
}

func mustServerKey(t *testing.T) link.StaticKey {
	t.Helper()
	k, err := link.GenerateStaticKey()
	if err != nil {
		t.Fatalf("GenerateStaticKey: %v", err)
	}
	return k
}

func wsURL(srv *httptest.Server) string {
	return strings.Replace(srv.URL, "https://", "wss://", 1) + "/api/v1/agent/link"
}

// BootstrapV2 with an existing identity on disk: it must not reach
// out to an enroll endpoint; just load + dial, presenting the stored
// certificate inside the handshake. The persisted TLS CA is what makes
// the test server's certificate trusted.
func TestBootstrapV2_ReusesExistingIdentity(t *testing.T) {
	pki := mintLinkTestPKI(t, "agent-existing", "proj-1")
	serverKey := mustServerKey(t)
	root := t.TempDir()
	saveEnrolled(t, root, pki, link.EncodeServerKey(serverKey.Public))

	srv, certs := stubLinkServer(t, pki, serverKey, link.Welcome{Status: link.WelcomeOK})
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sess, err := BootstrapV2(ctx, BootstrapV2Options{IdentityDir: root, ServerURL: wsURL(srv)})
	if err != nil {
		t.Fatalf("BootstrapV2: %v", err)
	}
	sess.Close()
	block, _ := pem.Decode(pki.agentCertPEM)
	if got := <-certs; string(got) != string(block.Bytes) {
		t.Fatal("server did not receive the agent certificate in the handshake")
	}
}

// A server holding a different static key than the one pinned must
// be refused, even though its TLS certificate is trusted.
func TestBootstrapV2_WrongServerKeyRefused(t *testing.T) {
	pki := mintLinkTestPKI(t, "agent-x", "proj-1")
	pinned := mustServerKey(t)
	impostor := mustServerKey(t)
	root := t.TempDir()
	saveEnrolled(t, root, pki, link.EncodeServerKey(pinned.Public))

	srv, _ := stubLinkServer(t, pki, impostor, link.Welcome{Status: link.WelcomeOK})
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if sess, err := BootstrapV2(ctx, BootstrapV2Options{IdentityDir: root, ServerURL: wsURL(srv)}); err == nil {
		sess.Close()
		t.Fatal("BootstrapV2 succeeded against a server with the wrong static key")
	}
}

// The welcome's server key list replaces the pinned one: that is how
// a server key rotation reaches agents.
func TestBootstrapV2_LearnsRotatedServerKeys(t *testing.T) {
	pki := mintLinkTestPKI(t, "agent-rot", "proj-1")
	oldKey := mustServerKey(t)
	newKey := mustServerKey(t)
	root := t.TempDir()
	sub := saveEnrolled(t, root, pki, link.EncodeServerKey(oldKey.Public))

	announced := []string{link.EncodeServerKey(newKey.Public), link.EncodeServerKey(oldKey.Public)}
	srv, _ := stubLinkServer(t, pki, oldKey, link.Welcome{Status: link.WelcomeOK, ServerKeys: announced})
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sess, err := BootstrapV2(ctx, BootstrapV2Options{IdentityDir: root, ServerURL: wsURL(srv)})
	if err != nil {
		t.Fatalf("BootstrapV2: %v", err)
	}
	sess.Close()
	id, err := LoadIdentity(sub)
	if err != nil {
		t.Fatalf("LoadIdentity: %v", err)
	}
	if strings.Join(id.ServerKeys, ",") != strings.Join(announced, ",") {
		t.Fatalf("ServerKeys = %v, want %v", id.ServerKeys, announced)
	}
}

// Over a certificate that the server refuses, only the install command enrolls
// anew: any other start with a token, as of a container, stays refused.
func TestBootstrapV2_RefusedCertificate(t *testing.T) {
	for _, install := range []bool{true, false} {
		pki := mintLinkTestPKI(t, "agent-r", "proj-1")
		serverKey := mustServerKey(t)
		root := t.TempDir()
		saveEnrolled(t, root, pki, link.EncodeServerKey(serverKey.Public))
		srv, _ := stubLinkServer(t, pki, serverKey, link.Welcome{Status: link.WelcomeDenied, Message: "revoked"})
		enroll := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "enrollment was asked for", http.StatusUnauthorized)
		}))
		_, err := BootstrapV2(t.Context(), BootstrapV2Options{
			IdentityDir: root, ServerURL: wsURL(srv), EnrollURL: enroll.URL,
			PAT: "pat", ServerKey: link.EncodeServerKey(serverKey.Public), ReenrollRefused: install,
		})
		srv.Close()
		enroll.Close()
		if err == nil || strings.Contains(err.Error(), "enrollment was asked for") != install {
			t.Errorf("install command %v: %v", install, err)
		}
	}
}

// Pending approval arrives inside the authenticated channel and maps
// to link.ErrPendingApproval.
func TestBootstrapV2_PendingApproval(t *testing.T) {
	pki := mintLinkTestPKI(t, "agent-p", "proj-1")
	serverKey := mustServerKey(t)
	root := t.TempDir()
	saveEnrolled(t, root, pki, link.EncodeServerKey(serverKey.Public))

	srv, _ := stubLinkServer(t, pki, serverKey, link.Welcome{Status: link.WelcomePending})
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := BootstrapV2(ctx, BootstrapV2Options{IdentityDir: root, ServerURL: wsURL(srv)})
	if !errors.Is(err, link.ErrPendingApproval) {
		t.Fatalf("err = %v, want ErrPendingApproval", err)
	}
}

// An identity from an agent that predates the Noise link has no
// pinned server key: BootstrapV2 must refuse rather than dial blind.
func TestBootstrapV2_LegacyIdentityNeedsReinstall(t *testing.T) {
	pki := mintLinkTestPKI(t, "agent-old", "proj-1")
	root := t.TempDir()
	fp, _ := CAFingerprint(pki.caPEM)
	if err := SaveIdentity(IdentitySubdir(root, fp), pki.agentKey, pki.agentCertPEM, pki.caPEM); err != nil {
		t.Fatalf("SaveIdentity: %v", err)
	}
	_ = WriteActive(root, fp)

	_, err := BootstrapV2(context.Background(), BootstrapV2Options{
		IdentityDir: root,
		ServerURL:   "wss://example.invalid/api/v1/agent/link",
	})
	if !errors.Is(err, ErrNoServerKey) {
		t.Fatalf("err = %v, want ErrNoServerKey", err)
	}
}

// No identity on disk and no PAT → BootstrapV2 must fail early and
// loudly rather than trying to dial with no cert.
func TestBootstrapV2_RequiresPATWhenNotEnrolled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_, err := BootstrapV2(ctx, BootstrapV2Options{
		IdentityDir: t.TempDir(),
		ServerURL:   "wss://example.invalid/api/v1/agent/link",
		// PAT empty — nothing to enroll with.
	})
	if err == nil {
		t.Fatal("BootstrapV2 with no identity and no PAT should fail")
	}
	if !strings.Contains(err.Error(), "PAT") && !strings.Contains(err.Error(), "enroll") {
		t.Fatalf("error %q should mention PAT or enrollment", err.Error())
	}
}
