package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
)

// enrollTestIdentity writes an identity whose certificate ends at
// notAfter under root, makes it active, and returns its private key.
func enrollTestIdentity(t *testing.T, root string, notAfter time.Time) ed25519.PrivateKey {
	t.Helper()
	caPub, caPriv, _ := ed25519.GenerateKey(rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: true, KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caPub, caPriv)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	leafDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "agent"},
		NotBefore: notAfter.Add(-time.Hour), NotAfter: notAfter,
		URIs: []*url.URL{{Scheme: "platypus", Host: "agent", Path: fmt.Sprintf("/agent-%x", pub[:4])}},
	}, ca, pub, caPriv)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	fp, err := agent.CAFingerprint(caPEM)
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.SaveIdentity(agent.IdentitySubdir(root, fp), priv,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), caPEM); err != nil {
		t.Fatal(err)
	}
	if err := agent.WriteActive(root, fp); err != nil {
		t.Fatal(err)
	}
	return priv
}

// enrolledDir is the data directory of an agent that pins serverKey.
func enrolledDir(t *testing.T, serverKey string) string {
	t.Helper()
	return enrolledUntil(t, serverKey, time.Hour)
}

// enrolledUntil is enrolledDir with a certificate that ends after d.
func enrolledUntil(t *testing.T, serverKey string, d time.Duration) string {
	t.Helper()
	root := t.TempDir()
	enrollTestIdentity(t, root, time.Now().Add(d))
	id, err := agent.LoadActiveIdentity(root)
	if err == nil {
		err = agent.SaveServerTrust(id.Dir, []string{serverKey}, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func newTestGuard(t *testing.T) (*expiryGuard, string) {
	root := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return newExpiryGuard(root, logger, "server:443", newInstanceLock(logger, root)), root
}

// reenrollErr is what BootstrapV2 returns when re-enrolling an expired
// identity fails with cause.
func reenrollErr(cause error) error {
	return fmt.Errorf("%w at 2026-01-01T00:00:00Z; re-enrollment with the install token failed: %w", agent.ErrCertificateExpired, cause)
}

// An expired identity whose re-enrollment is no longer allowed waits an
// hour; once another process re-enrolls the host, this one stops.
func TestExpiryGuard_ExpiredWaitsThenStopsOnForeignReenroll(t *testing.T) {
	g, root := newTestGuard(t)
	enrollTestIdentity(t, root, time.Now().Add(-time.Minute))
	denied := fmt.Errorf("dial: %w", link.ErrLinkDenied)
	g.attempted(denied) // the first connect, refused: no re-enrollment after it
	var ra *agent.RetryAfterError
	if err := g.refused(denied); !errors.As(err, &ra) || ra.D != time.Hour {
		t.Fatalf("refused = %v; want an hourly retry", err)
	}
	if err := g.stopped(context.Background()); err != nil {
		t.Fatalf("stopped with the same identity: %v", err)
	}
	enrollTestIdentity(t, root, time.Now().Add(time.Hour)) // another process
	if err := g.stopped(context.Background()); err == nil {
		t.Fatal("did not stop after another process re-enrolled the host")
	}
}

// A re-enrollment written by this process does not stop it, even after
// an earlier refusal recorded the old key.
func TestExpiryGuard_OwnReenrollDoesNotStop(t *testing.T) {
	g, root := newTestGuard(t)
	enrollTestIdentity(t, root, time.Now().Add(-time.Minute))
	_ = g.refused(fmt.Errorf("dial: %w", link.ErrLinkDenied))
	if g.key == nil {
		t.Fatal("refusal did not record the expired key")
	}
	enrollTestIdentity(t, root, time.Now().Add(time.Hour)) // this process, via BootstrapV2
	g.enrolled()
	if err := g.stopped(context.Background()); err != nil {
		t.Fatalf("stopped after this process re-enrolled: %v", err)
	}
}

// Re-enrolling an expired identity is allowed on the first connect and
// after it only while that re-enrollment fails in transport, which
// retries with the usual backoff rather than an hour later.
func TestExpiryGuard_ReenrollOnlyFirstConnect(t *testing.T) {
	g, root := newTestGuard(t)
	enrollTestIdentity(t, root, time.Now().Add(-time.Minute))
	if !g.reenroll {
		t.Fatal("first connect may not re-enroll")
	}
	transport := reenrollErr(&net.OpError{Op: "dial", Err: errors.New("connection refused")})
	g.attempted(transport)
	if !g.reenroll {
		t.Fatal("a re-enrollment that did not reach the server is not retried")
	}
	err := g.refused(transport)
	var ra *agent.RetryAfterError
	var pe *agent.PermanentError
	if errors.As(err, &ra) || errors.As(err, &pe) || err == nil {
		t.Fatalf("refused = %v; want the error itself (usual backoff)", err)
	}
	answered := reenrollErr(fmt.Errorf("%w: status 401: bad token", agent.ErrEnrollBadResponse))
	g.attempted(answered)
	if g.reenroll {
		t.Fatal("re-enrollment still allowed after the server answered")
	}
	if err := g.refused(answered); !errors.As(err, &ra) || ra.D != time.Hour {
		t.Fatalf("refused = %v; want an hourly retry", err)
	}
	// Later transport failures do not bring re-enrollment back.
	g.attempted(transport)
	if g.reenroll {
		t.Fatal("re-enrollment allowed again on a later retry")
	}
}

// A link clears the recorded key and ends re-enrollment; a hard
// refusal of a valid certificate stops for good.
func TestExpiryGuard_LinkedAndValidRefusal(t *testing.T) {
	g, root := newTestGuard(t)
	enrollTestIdentity(t, root, time.Now().Add(time.Hour))
	g.key = []byte("stale")
	g.attempted(nil)
	if g.key != nil || g.reenroll {
		t.Fatalf("after a link: key %v, reenroll %v", g.key, g.reenroll)
	}
	var pe *agent.PermanentError
	if err := g.refused(fmt.Errorf("dial: %w", link.ErrLinkDenied)); !errors.As(err, &pe) {
		t.Fatalf("refused = %v; want permanent", err)
	}
}
