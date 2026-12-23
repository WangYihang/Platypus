package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/mesh"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

// meshTestNode starts a mesh node of agentID whose certificate lasts ttl.
func meshTestNode(t *testing.T, svc *pki.Service, agentID, role string, ttl time.Duration) (*mesh.Node, *x509.CertPool) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	leaf, err := svc.IssueAgentCert(t.Context(), pki.IssueInput{
		ProjectID: storage.DefaultProjectID, AgentID: agentID, AgentPubKey: pub, Reason: "admin", TTL: ttl,
	})
	must(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	must(t, err)
	id, err := mesh.LoadIdentityFromCert([]byte(leaf.CertPEM), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	must(t, err)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(leaf.CAPem))
	node, err := mesh.NewNode(mesh.Config{Identity: id, TrustedCAs: pool, Role: role, ProjectID: storage.DefaultProjectID}, nil)
	must(t, err)
	must(t, node.Start(t.Context()))
	return node, pool
}

// meshTestPeer is an agent's node with a listener; it returns the address.
func meshTestPeer(t *testing.T, svc *pki.Service, agentID string) (*mesh.Node, string) {
	t.Helper()
	node, pool := meshTestNode(t, svc, agentID, "agent", 24*time.Hour)
	pl, err := mesh.NewPeerListener("127.0.0.1:0", node.Identity(), pool, mesh.NewLinkHandler(node, func() *x509.CertPool { return pool }))
	must(t, err)
	go func() { _ = pl.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = pl.Shutdown(ctx)
	})
	return node, pl.Addr()
}

// The server's mesh certificate is renewed when 10 of its 30 days are
// left, for the same key and node id.
func TestRenewMeshCert_Clock(t *testing.T) {
	svc, _ := certTestPKI(t)
	ctx := t.Context()
	_, err := svc.EnsureCA(ctx, storage.DefaultProjectID, storage.SystemUserID)
	must(t, err)
	node, _ := meshTestNode(t, svc, "server", "server", pki.ServerCertTTL)
	issued := 0
	issue := func(ctx context.Context) (string, error) {
		issued++
		leaf, err := issueServerMeshLeaf(ctx, svc, storage.DefaultProjectID, node.Identity().PublicKey)
		if err != nil {
			return "", err
		}
		return leaf.CertPEM, nil
	}
	first := node.CertPEM()
	must(t, renewMeshCert(ctx, node, time.Now().Add(19*24*time.Hour), issue))
	if issued != 0 || !bytes.Equal(node.CertPEM(), first) {
		t.Fatal("renewed with 11 days left")
	}
	must(t, renewMeshCert(ctx, node, time.Now().Add(21*24*time.Hour), issue))
	if issued != 1 || bytes.Equal(node.CertPEM(), first) {
		t.Fatal("not renewed with 9 days left")
	}

	other, _, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	wrong, err := issueServerMeshLeaf(ctx, svc, storage.DefaultProjectID, other)
	must(t, err)
	if node.SetCertificate([]byte(wrong.CertPEM)) == nil {
		t.Fatal("accepted a certificate for another key")
	}
}

// A peer that is linked stays linked across a renewal and learns the new
// certificate. A peer that comes later refuses the expired one, and links
// once it is renewed.
func TestRenewMeshCert_Peers(t *testing.T) {
	svc, _ := certTestPKI(t)
	ctx := t.Context()
	_, err := svc.EnsureCA(ctx, storage.DefaultProjectID, storage.SystemUserID)
	must(t, err)
	early, earlyAddr := meshTestPeer(t, svc, "early")
	late, lateAddr := meshTestPeer(t, svc, "late")

	const life = 4 * time.Second
	server, _ := meshTestNode(t, svc, "server", "server", life)
	expiry := time.Now().Add(life)
	server.EnsurePeer(ctx, "early", []string{earlyAddr})
	waitFor(t, "the first link", func() bool { return linked(server, "early") && linked(early, "server") })
	link := linkAddr(early, "server")

	time.Sleep(time.Until(expiry) + 500*time.Millisecond)
	server.EnsurePeer(ctx, "late", []string{lateAddr})
	time.Sleep(time.Second)
	if linked(late, "server") {
		t.Fatal("linked with an expired certificate")
	}

	must(t, renewMeshCert(ctx, server, time.Now(), func(ctx context.Context) (string, error) {
		leaf, err := issueServerMeshLeaf(ctx, svc, storage.DefaultProjectID, server.Identity().PublicKey)
		if err != nil {
			return "", err
		}
		return leaf.CertPEM, nil
	}))
	waitFor(t, "the linked peer to learn the certificate", func() bool {
		rec := early.Registry().Get("server")
		return rec != nil && bytes.Equal(rec.CertPEM, server.CertPEM())
	})
	waitFor(t, "the late peer to link", func() bool { return linked(server, "late") && linked(late, "server") })
	if linkAddr(early, "server") != link || !linked(early, "server") {
		t.Fatal("the link of the first peer did not survive")
	}
}

// linkAddr is the remote address of node's link to peer, "" without one.
// The listening side sees the dialer's port, which a new link changes.
func linkAddr(node *mesh.Node, peer string) string {
	for _, l := range node.LinkStats() {
		if l.PeerNodeID == peer {
			return l.RemoteAddr
		}
	}
	return ""
}

func linked(node *mesh.Node, peer string) bool { return linkAddr(node, peer) != "" }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
