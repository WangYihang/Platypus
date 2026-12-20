package authn_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

type meshEnv struct {
	db  *storage.DB
	pki *pki.Service
	v   *authn.AgentVerifier
}

func newMeshEnv(t *testing.T) *meshEnv {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	t.Setenv(cryptobox.EnvVar, "")
	prev := cryptobox.FilePath
	cryptobox.FilePath = filepath.Join(t.TempDir(), "ca.kek")
	t.Cleanup(func() { cryptobox.FilePath = prev })
	ctx := context.Background()
	if err := db.Users().Create(ctx, &user.User{ID: "u-admin", Username: "admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"p1", "p2"} {
		if err := db.Projects().Create(ctx, &storage.Project{ID: id, Name: id, Slug: id, CreatedAt: time.Now().UTC(), CreatedBy: "u-admin"}); err != nil {
			t.Fatal(err)
		}
	}
	return &meshEnv{db: db, pki: pki.New(db), v: authn.NewAgentVerifier(authn.ProjectCA(db), db)}
}

func (e *meshEnv) issue(t *testing.T, project, agent string) *x509.Certificate {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pki.EnsureCA(context.Background(), project, "u-admin"); err != nil {
		t.Fatal(err)
	}
	certPEM, _, err := e.pki.IssueForAgent(context.Background(), project, agent, pub, "admin")
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode([]byte(certPEM))
	leaf, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

// TestVerifyMeshPeer pins a mesh peer to the mesh project's CA and to
// certificates this server issued and has not revoked.
func TestVerifyMeshPeer(t *testing.T) {
	e := newMeshEnv(t)
	ctx := context.Background()
	good := e.issue(t, "p1", "a1")
	other := e.issue(t, "p2", "a2")
	revoked := e.issue(t, "p1", "a3")
	if err := e.db.IssuedCerts().Revoke(ctx, "p1", revoked.SerialNumber.Int64(), "u-admin", "test", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	if err := e.v.VerifyMeshPeer(ctx, "p1", good); err != nil {
		t.Fatalf("issued p1 cert refused: %v", err)
	}
	for name, leaf := range map[string]*x509.Certificate{"other project": other, "revoked": revoked} {
		err := e.v.VerifyMeshPeer(ctx, "p1", leaf)
		if !errors.Is(err, authn.ErrAgentDenied) {
			t.Errorf("%s: err = %v, want ErrAgentDenied", name, err)
		}
	}
}

// TestVerifyMeshPeer_NotIssuedHere: a certificate the project CA
// signed but this server has no record of (a forged or restored
// row) is refused.
func TestVerifyMeshPeer_NotIssuedHere(t *testing.T) {
	e := newMeshEnv(t)
	ctx := context.Background()
	leaf := e.issue(t, "p1", "a1")
	if _, err := e.db.ExecContext(ctx, `DELETE FROM issued_certs WHERE serial = ?`, leaf.SerialNumber.Int64()); err != nil {
		t.Fatal(err)
	}
	if err := e.v.VerifyMeshPeer(ctx, "p1", leaf); !errors.Is(err, authn.ErrAgentDenied) {
		t.Fatalf("err = %v, want ErrAgentDenied", err)
	}
}

// TestProjectPoolFn: the mesh link's pool holds one project's CA, and
// none (nil, refused by the handler) for a project without a CA.
func TestProjectPoolFn(t *testing.T) {
	e := newMeshEnv(t)
	p1 := e.issue(t, "p1", "a1")
	p2 := e.issue(t, "p2", "a2")
	pools := authn.NewCAPool(e.db)
	pool := pools.ProjectPoolFn("p1")()
	if pool == nil {
		t.Fatal("nil pool for p1")
	}
	opts := x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
	if _, err := p1.Verify(opts); err != nil {
		t.Fatalf("p1 cert does not chain to p1 pool: %v", err)
	}
	if _, err := p2.Verify(opts); err == nil {
		t.Fatal("p2 cert chains to p1 pool")
	}
	if pools.ProjectPoolFn("no-such-project")() != nil {
		t.Fatal("pool for a project without a CA is not nil")
	}
}
