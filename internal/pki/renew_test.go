package pki_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

func parseLeaf(t *testing.T, certPEM string) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		t.Fatal("certificate PEM does not decode")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	return leaf
}

// A renewal (Parent set) issues a new serial for the same key, recorded
// as a rotation, and leaves the parent active.
func TestIssueAgentCert_RotationWithParent(t *testing.T) {
	svc, db, admin, proj := setup(t)
	ctx := context.Background()
	if _, err := svc.EnsureCA(ctx, proj.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	first, err := svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub, Reason: "enroll"})
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	renewed, err := svc.IssueAgentCert(ctx, pki.IssueInput{
		ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub, Reason: "rotation", Parent: first.Serial,
	})
	if err != nil {
		t.Fatalf("rotation: %v", err)
	}
	if renewed.Serial == first.Serial {
		t.Fatal("rotation reused the serial")
	}
	if !parseLeaf(t, renewed.CertPEM).PublicKey.(ed25519.PublicKey).Equal(pub) {
		t.Fatal("rotation changed the key")
	}
	row, err := db.IssuedCerts().Get(ctx, proj.ID, renewed.Serial)
	if err != nil || row.IssuedReason != "rotation" {
		t.Fatalf("rotation row: %+v, %v", row, err)
	}
	if parent, _ := db.IssuedCerts().Get(ctx, proj.ID, first.Serial); parent.RevokedAt != nil {
		t.Fatal("rotation revoked the parent")
	}
	// The parent renews once: a second renewal of it is refused, one of
	// the renewal is not.
	if _, err := svc.IssueAgentCert(ctx, pki.IssueInput{
		ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub, Reason: "rotation", Parent: first.Serial,
	}); !errors.Is(err, pki.ErrParentSuperseded) {
		t.Fatalf("second renewal of the parent: %v, want ErrParentSuperseded", err)
	}
	if _, err := svc.IssueAgentCert(ctx, pki.IssueInput{
		ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub, Reason: "rotation", Parent: renewed.Serial,
	}); err != nil {
		t.Fatalf("renewal of the renewal: %v", err)
	}
}

// A revoked (or another agent's) parent refuses the renewal and leaves
// nothing behind: no row, no serial used.
func TestIssueAgentCert_InactiveParent(t *testing.T) {
	svc, db, admin, proj := setup(t)
	ctx := context.Background()
	if _, err := svc.EnsureCA(ctx, proj.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	first, err := svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: proj.ID, AgentID: "b", AgentPubKey: pub, Parent: first.Serial}); !errors.Is(err, pki.ErrParentInactive) {
		t.Fatalf("another agent's parent: %v, want ErrParentInactive", err)
	}
	if err := db.IssuedCerts().Revoke(ctx, proj.ID, first.Serial, admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub, Parent: first.Serial}); !errors.Is(err, pki.ErrParentInactive) {
		t.Fatalf("revoked parent: %v, want ErrParentInactive", err)
	}
	rows, _, err := db.IssuedCerts().ListByProject(ctx, proj.ID, false, time.Now(), storage.PageOpts{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("issued rows = %d, %v; want only the parent", len(rows), err)
	}
	next, err := svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub})
	if err != nil || next.Serial != first.Serial+1 {
		t.Fatalf("next serial = %v, %v; want %d (refused renewals use none)", next, err, first.Serial+1)
	}
}

// Issuance uses the configured lifetime unless the input names one;
// the default is 90 days.
func TestIssueAgentCert_ConfiguredTTL(t *testing.T) {
	svc, _, admin, proj := setup(t)
	ctx := context.Background()
	if _, err := svc.EnsureCA(ctx, proj.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	if svc.AgentCertTTL() != 90*24*time.Hour {
		t.Fatalf("default lifetime %s, want 90 days", svc.AgentCertTTL())
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	lifetime := func(res *pki.IssueResult) time.Duration {
		leaf := parseLeaf(t, res.CertPEM)
		if !leaf.NotAfter.Equal(res.NotAfter.Truncate(time.Second)) {
			t.Fatalf("certificate NotAfter %s, result %s", leaf.NotAfter, res.NotAfter)
		}
		return res.NotAfter.Sub(res.NotBefore)
	}
	// NotBefore is backdated 5 minutes for clock skew.
	const grace = 5 * time.Minute

	svc.WithAgentCertTTL(48 * time.Hour)
	res, err := svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub})
	if err != nil || lifetime(res) != 48*time.Hour+grace {
		t.Fatalf("configured lifetime: %v, %v", res, err)
	}
	res, err = svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: proj.ID, AgentID: "a", AgentPubKey: pub, TTL: time.Hour})
	if err != nil || lifetime(res) != time.Hour+grace {
		t.Fatalf("explicit lifetime: %v, %v", res, err)
	}
	// Enrollment (from a CSR) uses the configured lifetime too.
	csrDER, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, priv)
	res, err = svc.IssueAgentLeafFromCSR(ctx, pki.CSRInput{
		ProjectID: proj.ID, AgentID: "a", CSRPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}),
	})
	if err != nil || lifetime(res) != 48*time.Hour+grace {
		t.Fatalf("CSR lifetime: %v, %v", res, err)
	}
}
