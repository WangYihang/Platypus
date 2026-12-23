package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The server's mesh leaf lasts pki.ServerCertTTL (30 days), not the
// agent certificate lifetime --agent-cert-ttl configures.
func TestIssueServerMeshLeaf_ServerTTL(t *testing.T) {
	db, sysID := newBootstrapTestDB(t)
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))
	ctx := context.Background()
	svc := pki.New(db).WithAgentCertTTL(2 * time.Hour)
	if _, err := svc.EnsureCA(ctx, storage.DefaultProjectID, sysID); err != nil {
		t.Fatalf("EnsureCA: %v", err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	leaf, err := issueServerMeshLeaf(ctx, svc, storage.DefaultProjectID, pub)
	if err != nil {
		t.Fatalf("issueServerMeshLeaf: %v", err)
	}
	// NotBefore is backdated 5 minutes for clock skew.
	if got := leaf.NotAfter.Sub(leaf.NotBefore); got != pki.ServerCertTTL+5*time.Minute {
		t.Fatalf("server mesh leaf lasts %s, want %s", got, pki.ServerCertTTL+5*time.Minute)
	}
	if pki.ServerCertTTL != 30*24*time.Hour {
		t.Fatalf("ServerCertTTL = %s, want 30 days", pki.ServerCertTTL)
	}
}
