package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/internal/utils/crypto"
)

// A start keeps an operator's certificate whatever it names, and
// replaces the server's own when it runs out soon or the address changed.
func TestIngressCert_Start(t *testing.T) {
	svc, _ := certTestPKI(t)
	const day = 24 * time.Hour
	all := []string{"platypus.example.com", "localhost", "127.0.0.1", "::1"}
	for _, tc := range []struct {
		name   string
		cn     string
		names  []string
		left   time.Duration
		wanted bool // the pair on disk stays
	}{
		{"operator, public name only", "platypus.example.com", all[:1], 80 * day, true},
		{"operator, wildcard", "*.example.com", []string{"*.example.com"}, 80 * day, true},
		{"operator, another name", "other", []string{"other.example.org"}, 80 * day, true},
		{"operator, runs out soon", "platypus.example.com", all[:1], day, true},
		{"own", "platypus-ingress", all, 29 * day, true},
		{"own, runs out soon", "platypus-ingress", all, 9 * day, false},
		{"own, expired", "platypus-ingress", all, -day, false},
		{"own, another address", "platypus-ingress", []string{"old.example.com", "localhost", "127.0.0.1", "::1"}, 29 * day, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Options{DataDir: t.TempDir(), ExternalAddr: "platypus.example.com:9443"}
			certPEM, keyPEM := testPair(t, tc.cn, tc.names, tc.left)
			checkPair(t, svc, cfg, certPEM, keyPEM, tc.wanted)
		})
	}
	t.Run("own, stand-alone fallback", func(t *testing.T) {
		cfg := &config.Options{DataDir: t.TempDir(), ExternalAddr: "platypus.example.com:9443"}
		var cert, key strings.Builder
		crypto.Generate(&cert, &key)
		checkPair(t, svc, cfg, []byte(cert.String()), []byte(key.String()), false)
	})
}

func checkPair(t *testing.T, svc *pki.Service, cfg *config.Options, certPEM, keyPEM []byte, stays bool) {
	t.Helper()
	writePair(t, cfg, certPEM, keyPEM)
	c := &ingressCert{cfg: cfg, pki: svc}
	if err := c.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	gotCert, _ := os.ReadFile(cfg.CertPath())
	gotKey, _ := os.ReadFile(cfg.KeyPath())
	if same := bytes.Equal(gotCert, certPEM) && bytes.Equal(gotKey, keyPEM); same != stays {
		t.Fatalf("pair on disk unchanged = %v, want %v", same, stays)
	}
	servesDisk(t, c)
}

// servesDisk fails unless the certificate in use is the pair on disk.
func servesDisk(t *testing.T, c *ingressCert) {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(c.cfg.CertPath(), c.cfg.KeyPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.cur.Load().Certificate[0], pair.Certificate[0]) {
		t.Fatal("the certificate served is not the one on disk")
	}
}

// A pair that does not match: an operator's stops the start and stays,
// the server's own (a crash between the two files) is made again.
func TestIngressCert_StartBrokenPair(t *testing.T) {
	svc, _ := certTestPKI(t)
	for cn, wantErr := range map[string]bool{"platypus.example.com": true, "platypus-ingress": false} {
		cfg := &config.Options{DataDir: t.TempDir(), ExternalAddr: "platypus.example.com:9443"}
		certPEM, _ := testPair(t, cn, []string{"platypus.example.com"}, 80*24*time.Hour)
		_, keyPEM := testPair(t, cn, []string{"platypus.example.com"}, 80*24*time.Hour)
		writePair(t, cfg, certPEM, keyPEM)
		c := &ingressCert{cfg: cfg, pki: svc}
		if err := c.load(context.Background()); (err != nil) != wantErr {
			t.Fatalf("%s: err = %v, want an error: %v", cn, err, wantErr)
		}
		if wantErr {
			if got, _ := os.ReadFile(cfg.KeyPath()); !bytes.Equal(got, keyPEM) {
				t.Fatal("the operator's key changed")
			}
			continue
		}
		servesDisk(t, c)
	}
}

// A running server renews its own certificate, and an agent that was
// installed before (it trusts the project CA) still connects.
func TestIngressCert_RenewsWhileRunning(t *testing.T) {
	svc, db := certTestPKI(t)
	ctx := context.Background()
	cfg := &config.Options{DataDir: t.TempDir(), ExternalAddr: "127.0.0.1:9443"}
	c := &ingressCert{cfg: cfg, pki: svc}
	if err := c.load(ctx); err != nil {
		t.Fatal(err)
	}
	first := c.cur.Load()
	agentTLS, err := agent.OuterTLSConfig([]byte(installTLSAnchor(ctx, first, db, cfg)))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", c.tlsConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.(*tls.Conn).Handshake()
			_ = conn.Close()
		}
	}()
	served := func() []byte {
		t.Helper()
		conn, err := tls.Dial("tcp", ln.Addr().String(), agentTLS)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		return conn.ConnectionState().PeerCertificates[0].Raw
	}

	_ = c.check(ctx)
	if !bytes.Equal(served(), first.Certificate[0]) {
		t.Fatal("renewed a certificate that is still good")
	}

	all := []string{"localhost", "127.0.0.1", "::1"}
	certPEM, keyPEM := testPair(t, "platypus-ingress", all, 9*24*time.Hour)
	writePair(t, cfg, certPEM, keyPEM)
	old, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	c.cur.Store(&old)
	_ = c.check(ctx)
	if got := served(); bytes.Equal(got, old.Certificate[0]) || bytes.Equal(got, first.Certificate[0]) {
		t.Fatal("not renewed")
	}
	servesDisk(t, c)
	c.addresses = func(context.Context) []string { return []string{"new.test:443"} }
	_ = c.check(ctx)
	if err := c.cur.Load().Leaf.VerifyHostname("new.test"); err != nil {
		t.Fatalf("after another address was added: %v", err)
	}
	if left := time.Until(c.cur.Load().Leaf.NotAfter); left < 29*24*time.Hour {
		t.Fatalf("the new certificate lasts %s", left)
	}
}

// A running server takes over an operator's renewed files, not half of
// them, and never writes to them.
func TestIngressCert_OperatorFilesWhileRunning(t *testing.T) {
	svc, _ := certTestPKI(t)
	ctx := context.Background()
	names := []string{"platypus.example.com"}
	cfg := &config.Options{DataDir: t.TempDir(), ExternalAddr: "platypus.example.com:9443"}
	oldCert, oldKey := testPair(t, names[0], names, time.Hour)
	writePair(t, cfg, oldCert, oldKey)
	c := &ingressCert{cfg: cfg, pki: svc}
	if err := c.load(ctx); err != nil {
		t.Fatal(err)
	}
	first := c.cur.Load()
	_ = c.check(ctx) // ends within the hour: not ours to renew
	if c.cur.Load() != first {
		t.Fatal("replaced an operator's certificate")
	}
	changes := 0
	c.changed = func(*tls.Certificate) { changes++ }

	newCert, newKey := testPair(t, names[0], names, 80*24*time.Hour)
	writePair(t, cfg, newCert, oldKey)
	if err := c.check(ctx); err == nil || c.cur.Load() != first {
		t.Fatal("took over a certificate without its key, or said nothing")
	}
	writePair(t, cfg, newCert, newKey)
	_ = c.check(ctx)
	_ = c.check(ctx)
	servesDisk(t, c)
	if got, _ := os.ReadFile(cfg.KeyPath()); !bytes.Equal(got, newKey) || changes != 1 {
		t.Fatalf("key on disk changed, or %d changes reported, want 1", changes)
	}
}

func certTestPKI(t *testing.T) (*pki.Service, *storage.DB) {
	t.Helper()
	db, _ := newBootstrapTestDB(t)
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))
	return pki.New(db), db
}

func writePair(t *testing.T, cfg *config.Options, certPEM, keyPEM []byte) {
	t.Helper()
	for path, b := range map[string][]byte{cfg.CertPath(): certPEM, cfg.KeyPath(): keyPEM} {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func testPair(t *testing.T, cn string, names []string, left time.Duration) (certPEM, keyPEM []byte) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-60 * 24 * time.Hour),
		NotAfter:     time.Now().Add(left),
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}
