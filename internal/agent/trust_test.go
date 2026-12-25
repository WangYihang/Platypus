package agent

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"
)

func TestOuterTLSConfig_SystemRootsByDefault(t *testing.T) {
	cfg, err := OuterTLSConfig(nil)
	if err != nil {
		t.Fatalf("OuterTLSConfig: %v", err)
	}
	if cfg.RootCAs != nil {
		t.Fatal("RootCAs should be nil (system roots) without an extra CA")
	}
	if cfg.InsecureSkipVerify {
		t.Fatal("InsecureSkipVerify must stay false")
	}
	if len(cfg.Certificates) != 0 {
		t.Fatal("outer TLS must not present a client certificate")
	}
	if len(cfg.NextProtos) != 1 || cfg.NextProtos[0] != ALPNAgent {
		t.Fatalf("NextProtos = %v", cfg.NextProtos)
	}
}

func TestOuterTLSConfig_ExtraCA(t *testing.T) {
	caPEM := mustGenerateSelfSignedCA(t, "extra-ca")
	cfg, err := OuterTLSConfig(caPEM)
	if err != nil {
		t.Fatalf("OuterTLSConfig: %v", err)
	}
	if cfg.RootCAs == nil {
		t.Fatal("RootCAs nil with an extra CA")
	}
	block, _ := pem.Decode(caPEM)
	ca, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse CA: %v", err)
	}
	if _, err := ca.Verify(x509.VerifyOptions{Roots: cfg.RootCAs}); err != nil {
		t.Fatalf("extra CA not trusted: %v", err)
	}
}

func TestOuterTLSConfig_RejectsGarbage(t *testing.T) {
	if _, err := OuterTLSConfig([]byte("not a PEM")); !errors.Is(err, ErrTLSCANoCerts) {
		t.Fatalf("err = %v, want ErrTLSCANoCerts", err)
	}
}

func TestResolveTLSCA_PrefersExplicit(t *testing.T) {
	root := t.TempDir()
	if got := ResolveTLSCA(root, []byte("explicit")); string(got) != "explicit" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveTLSCA(root, nil); got != nil {
		t.Fatalf("no identity: got %q, want nil", got)
	}
}

// The new address of a server may need another CA than the old one.
func TestAddTLSCA(t *testing.T) {
	root, pki := t.TempDir(), mintLinkTestPKI(t, "agent", "project")
	saveEnrolled(t, root, pki, "key")
	a, b := mustGenerateSelfSignedCA(t, "a"), mustGenerateSelfSignedCA(t, "b")
	for _, ca := range [][]byte{a, nil, b, a} {
		if err := AddTLSCA(root, ca); err != nil {
			t.Fatal(err)
		}
	}
	if err := AddTLSCA(root, []byte("not a PEM")); err == nil {
		t.Error("took what is no certificate")
	}
	got := ResolveTLSCA(root, nil)
	if bytes.Count(got, bytes.TrimSpace(a)) != 1 || bytes.Count(got, bytes.TrimSpace(b)) != 1 {
		t.Fatalf("CAs = %s", got)
	}
	c := mustGenerateSelfSignedCA(t, "c")
	if got = ResolveTLSCA(root, c); !bytes.HasPrefix(got, bytes.TrimSpace(c)) || !bytes.Contains(got, bytes.TrimSpace(b)) {
		t.Fatalf("CAs with one that is given = %s", got)
	}
	if _, err := OuterTLSConfig(got); err != nil {
		t.Fatal(err)
	}
}

// mustGenerateSelfSignedCA mints a brand-new Ed25519 CA cert with a
// short validity.
func mustGenerateSelfSignedCA(t *testing.T, cn string) []byte {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
