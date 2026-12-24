package api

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
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

// agentLinkTestPKI mints a throwaway project CA, a TLS certificate for
// the test server, the server's Noise static key and an agent leaf
// (with its key) signed by the CA — everything a link test needs
// without the real PKI service.
type agentLinkTestPKI struct {
	projectID string
	caCert    *x509.Certificate
	caPriv    ed25519.PrivateKey
	caPEM     []byte
	caPool    *x509.CertPool
	serverTLS tls.Certificate
	serverKey link.StaticKey

	agentKey  ed25519.PrivateKey
	agentCert []byte // DER
	serial    int64
}

func mintAgentLinkPKI(t *testing.T, agentID, projectID string) *agentLinkTestPKI {
	t.Helper()

	caPub, caPriv, _ := ed25519.GenerateKey(rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "link-test-ca"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caPub, caPriv)
	if err != nil {
		t.Fatalf("create CA: %v", err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	caPool := x509.NewCertPool()
	caPool.AddCert(caCert)

	// Server cert: SAN contains 127.0.0.1 so httptest's Listener passes hostname verification.
	srvPub, srvPriv, _ := ed25519.GenerateKey(rand.Reader)
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "link-test-server"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:     []string{"localhost"},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, srvPub, caPriv)
	if err != nil {
		t.Fatalf("create server cert: %v", err)
	}
	serverKey, err := link.GenerateStaticKey()
	if err != nil {
		t.Fatalf("GenerateStaticKey: %v", err)
	}
	p := &agentLinkTestPKI{
		projectID: projectID,
		caCert:    caCert,
		caPriv:    caPriv,
		caPEM:     pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		caPool:    caPool,
		serverTLS: tls.Certificate{Certificate: [][]byte{srvDER}, PrivateKey: srvPriv},
		serverKey: serverKey,
		serial:    3,
	}
	_, p.agentKey, _ = ed25519.GenerateKey(rand.Reader)
	p.agentCert = p.mintLeaf(t, agentID, projectID, p.agentKey.Public().(ed25519.PublicKey), p.serial, x509.ExtKeyUsageClientAuth)
	return p
}

// mintLeaf signs an agent certificate with the test CA. The URI SANs
// identify the agent + project, mimicking pki.IssueAgentLeafFromCSR.
func (p *agentLinkTestPKI) mintLeaf(t *testing.T, agentID, projectID string, pub ed25519.PublicKey, serial int64, eku x509.ExtKeyUsage) []byte {
	t.Helper()
	agentURI, _ := url.Parse("platypus://agent/" + agentID)
	projectURI, _ := url.Parse("platypus://project/" + projectID)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: agentID},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{eku},
		URIs:         []*url.URL{agentURI, projectURI},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.caCert, pub, p.caPriv)
	if err != nil {
		t.Fatalf("create agent cert: %v", err)
	}
	return der
}

// projectCA resolves only this PKI's project.
func (p *agentLinkTestPKI) projectCA() ProjectCAFunc {
	return func(_ context.Context, projectID string) (*x509.CertPool, error) {
		if projectID != p.projectID {
			return nil, storage.ErrNotFound
		}
		return p.caPool, nil
	}
}

// handler builds a link handler trusting this PKI and holding its
// server key.
func (p *agentLinkTestPKI) handler(svc *core.AgentLinkService) *AgentLinkHandler {
	return NewAgentLinkHandler(svc, p.projectCA(), link.StaticKeys(p.serverKey))
}

// recordIssued stores the agent certificate in issued_certs, as
// enrollment does, so a DB-backed handler accepts it.
func (p *agentLinkTestPKI) recordIssued(t *testing.T, db *storage.DB, agentID string) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	now := time.Now().UTC()
	pubDER, err := x509.MarshalPKIXPublicKey(p.agentKey.Public())
	if err != nil {
		t.Fatalf("MarshalPKIXPublicKey: %v", err)
	}
	if err := db.IssuedCerts().InsertTx(ctx, tx, &storage.IssuedCert{
		Serial: p.serial, ProjectID: p.projectID, AgentID: agentID,
		CertPEM:   string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.agentCert})),
		PubKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})),
		IssuedAt:  now, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		IssuedReason: "enroll",
	}); err != nil {
		t.Fatalf("InsertTx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
}

// dialOptions dials as this PKI's agent.
func (p *agentLinkTestPKI) dialOptions(t *testing.T, srvURL string) link.DialOptions {
	t.Helper()
	static, err := link.StaticKeyFromEd25519(p.agentKey)
	if err != nil {
		t.Fatalf("StaticKeyFromEd25519: %v", err)
	}
	return link.DialOptions{
		URL:       strings.Replace(srvURL, "https://", "wss://", 1) + "/api/v1/agent/link",
		TLSConfig: &tls.Config{RootCAs: p.caPool, MinVersion: tls.VersionTLS12},
		ServerKey: p.serverKey.Public,
		Static:    static,
		Cert:      p.agentCert,
	}
}

// waitForHandlers makes the end of the test wait for its links: closing a
// server does not, and they would still use the log of the next test.
func waitForHandlers(t *testing.T) gin.HandlerFunc {
	var running sync.WaitGroup
	t.Cleanup(running.Wait)
	return func(c *gin.Context) {
		running.Add(1)
		defer running.Done()
		c.Next()
	}
}

// startLinkServer serves h behind the PKI's TLS certificate. No
// client certificates: identity lives inside the link.
func (p *agentLinkTestPKI) startLinkServer(t *testing.T, h *AgentLinkHandler) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(waitForHandlers(t))
	RegisterV2AgentLinkRoute(r, h)
	srv := httptest.NewUnstartedServer(r)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{p.serverTLS}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func dialCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// waitRegistered polls the service for agentID.
func waitRegistered(svc *core.AgentLinkService, agentID string) bool {
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, ok := svc.Get(agentID); ok {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// Happy path: the agent completes the Noise handshake with its
// certificate inside, the handler extracts the agent_id from the URI
// SAN and registers the Session.
func TestAgentLinkHandler_RegistersSessionOnConnect(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-happy", "proj-1")
	svc := core.NewAgentLinkService()
	srv := pki.startLinkServer(t, pki.handler(svc))

	sess, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer sess.Close()
	if !waitRegistered(svc, "agent-happy") {
		t.Fatal("agent-happy not registered in AgentLinkService after Dial")
	}
}

// The welcome tells the agent which server keys to pin.
func TestAgentLinkHandler_WelcomeAnnouncesServerKeys(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-keys", "proj-1")
	svc := core.NewAgentLinkService()
	want := []string{"new-key", link.EncodeServerKey(pki.serverKey.Public)}
	h := pki.handler(svc).WithAnnouncedKeys(func(context.Context) ([]string, error) { return want, nil })
	srv := pki.startLinkServer(t, h)

	var got []string
	opts := pki.dialOptions(t, srv.URL)
	opts.OnWelcome = func(w *link.Welcome) { got = w.ServerKeys }
	sess, err := link.Dial(dialCtx(t), opts)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer sess.Close()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("announced keys = %v, want %v", got, want)
	}
}

// An agent pinning a different server key never gets a session: the
// server cannot complete the handshake, and the agent never reveals
// its certificate.
func TestAgentLinkHandler_RejectsWrongServerKey(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-1", "proj-1")
	svc := core.NewAgentLinkService()
	srv := pki.startLinkServer(t, pki.handler(svc))

	other, _ := link.GenerateStaticKey()
	opts := pki.dialOptions(t, srv.URL)
	opts.ServerKey = other.Public
	if sess, err := link.Dial(dialCtx(t), opts); err == nil {
		sess.Close()
		t.Fatal("Dial succeeded with the wrong server key")
	}
	if _, ok := svc.Get("agent-1"); ok {
		t.Fatal("agent registered despite the wrong server key")
	}
}

// A certificate from another CA is denied inside the encrypted
// channel.
func TestAgentLinkHandler_RejectsWrongCA(t *testing.T) {
	realPKI := mintAgentLinkPKI(t, "agent-1", "proj-1")
	rogue := mintAgentLinkPKI(t, "agent-rogue", "proj-1")
	svc := core.NewAgentLinkService()
	srv := realPKI.startLinkServer(t, realPKI.handler(svc))

	opts := realPKI.dialOptions(t, srv.URL)
	static, _ := link.StaticKeyFromEd25519(rogue.agentKey)
	opts.Static, opts.Cert = static, rogue.agentCert
	_, err := link.Dial(dialCtx(t), opts)
	if !errors.Is(err, link.ErrLinkDenied) {
		t.Fatalf("err = %v, want ErrLinkDenied", err)
	}
}

// A valid certificate presented by someone who does not hold its key
// (the handshake proves a different static key) is denied.
func TestAgentLinkHandler_RejectsCertKeyMismatch(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-1", "proj-1")
	svc := core.NewAgentLinkService()
	srv := pki.startLinkServer(t, pki.handler(svc))

	_, thief, _ := ed25519.GenerateKey(rand.Reader)
	opts := pki.dialOptions(t, srv.URL)
	opts.Static, _ = link.StaticKeyFromEd25519(thief)
	_, err := link.Dial(dialCtx(t), opts)
	if !errors.Is(err, link.ErrLinkDenied) || !strings.Contains(err.Error(), "does not match the handshake key") {
		t.Fatalf("err = %v, want key-mismatch denial", err)
	}
	if _, ok := svc.Get("agent-1"); ok {
		t.Fatal("agent registered with a stolen certificate")
	}
}

// A certificate without the ClientAuth usage is denied.
func TestAgentLinkHandler_RejectsWithoutClientAuthEKU(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-1", "proj-1")
	svc := core.NewAgentLinkService()
	srv := pki.startLinkServer(t, pki.handler(svc))

	opts := pki.dialOptions(t, srv.URL)
	opts.Cert = pki.mintLeaf(t, "agent-1", "proj-1", pki.agentKey.Public().(ed25519.PublicKey), 9, x509.ExtKeyUsageServerAuth)
	if _, err := link.Dial(dialCtx(t), opts); !errors.Is(err, link.ErrLinkDenied) {
		t.Fatalf("err = %v, want ErrLinkDenied", err)
	}
}

// A certificate claiming a project whose CA did not sign it is
// denied: each project's certificates verify only against that
// project's CA.
func TestAgentLinkHandler_RejectsWrongProject(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-1", "proj-1")
	other := mintAgentLinkPKI(t, "agent-x", "proj-2")
	svc := core.NewAgentLinkService()
	pools := map[string]*x509.CertPool{"proj-1": pki.caPool, "proj-2": other.caPool}
	h := NewAgentLinkHandler(svc, func(_ context.Context, id string) (*x509.CertPool, error) {
		if p, ok := pools[id]; ok {
			return p, nil
		}
		return nil, storage.ErrNotFound
	}, link.StaticKeys(pki.serverKey))
	srv := pki.startLinkServer(t, h)

	// Signed by proj-1's CA but claiming proj-2.
	opts := pki.dialOptions(t, srv.URL)
	opts.Cert = pki.mintLeaf(t, "agent-1", "proj-2", pki.agentKey.Public().(ed25519.PublicKey), 10, x509.ExtKeyUsageClientAuth)
	if _, err := link.Dial(dialCtx(t), opts); !errors.Is(err, link.ErrLinkDenied) {
		t.Fatalf("err = %v, want ErrLinkDenied", err)
	}
}

// A hostname the server does not answer for fails the handshake.
func TestAgentLinkHandler_RejectsUnknownHostname(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-1", "proj-1")
	svc := core.NewAgentLinkService()
	h := pki.handler(svc).WithAllowedHosts(func(h string) bool { return h == "platypus.example.com" })
	srv := pki.startLinkServer(t, h)

	if sess, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL)); err == nil {
		sess.Close()
		t.Fatal("Dial succeeded with a hostname the server does not allow")
	}
	opts := pki.dialOptions(t, srv.URL)
	opts.Host = "platypus.example.com"
	sess, err := link.Dial(dialCtx(t), opts)
	if err != nil {
		t.Fatalf("Dial with an allowed hostname: %v", err)
	}
	sess.Close()
}
