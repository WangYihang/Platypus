package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Revoking an agent's access ends its live link at once, not at its
// next reconnect.

// connectApproved starts a link server, connects an approved agent and
// waits for its link to register.
func connectApproved(t *testing.T, agentID string) (*storage.DB, *core.AgentLinkService, *link.Session, *agentLinkTestPKI) {
	t.Helper()
	pki := mintAgentLinkPKI(t, agentID, "proj-1")
	db, srv, svc := startApprovalLinkServer(t, pki)
	pki.recordIssued(t, db, agentID)
	seedHost(t, db, "proj-1", agentID, storage.HostApprovalApproved)
	sess, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	if !waitRegistered(svc, agentID) {
		t.Fatal("agent not registered")
	}
	return db, svc, sess, pki
}

// waitGone polls until agentID's link is unregistered.
func waitGone(t *testing.T, svc *core.AgentLinkService, agentID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := svc.Get(agentID); !ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("link of %s still up", agentID)
}

// adminOps is the operations service with the link registry, and a
// global admin calling it.
func adminOps(t *testing.T, db *storage.DB, svc *core.AgentLinkService) (*operations.Service, *operations.Caller) {
	t.Helper()
	u := &user.User{ID: uuid.NewString(), Username: "root-" + uuid.NewString()[:8], PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(context.Background(), u); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	ops := operations.New(operations.Deps{DB: db, Links: svc})
	return ops, &operations.Caller{Principal: authz.Principal{UserID: u.ID, Username: u.Username, Role: user.RoleAdmin}, Origin: operations.OriginREST}
}

func hostIDOf(t *testing.T, db *storage.DB, agentID string) string {
	t.Helper()
	h, err := db.Hosts().GetByAgentID(context.Background(), agentID)
	if err != nil {
		t.Fatalf("host of %s: %v", agentID, err)
	}
	return h.ID
}

func TestRevokeCert_ClosesLiveLink(t *testing.T) {
	db, svc, _, pki := connectApproved(t, "agent-live-revoke")
	ops, admin := adminOps(t, db, svc)
	if _, err := ops.RevokeCert.Do(context.Background(), admin, &operations.RevokeCertRequest{
		Project: "proj-1", Serial: pki.serial, Reason: "compromised",
	}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	waitGone(t, svc, "agent-live-revoke")
}

// Revoking another certificate of the same agent for another key (an
// older enrollment it no longer uses) leaves the link it holds alone.
func TestRevokeCert_OtherCertKeepsLink(t *testing.T) {
	db, svc, _, pki := connectApproved(t, "agent-other-cert")
	older := *pki
	older.serial = pki.serial + 100
	_, older.agentKey, _ = ed25519.GenerateKey(rand.Reader)
	older.agentCert = older.mintLeaf(t, "agent-other-cert", "proj-1", older.agentKey.Public().(ed25519.PublicKey), older.serial, x509.ExtKeyUsageClientAuth)
	older.recordIssued(t, db, "agent-other-cert")
	ops, admin := adminOps(t, db, svc)
	if _, err := ops.RevokeCert.Do(context.Background(), admin, &operations.RevokeCertRequest{
		Project: "proj-1", Serial: older.serial,
	}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, ok := svc.Get("agent-other-cert"); !ok {
		t.Fatal("revoking the agent's other certificate closed its link")
	}
}

func TestRejectHost_ClosesLiveLink(t *testing.T) {
	db, svc, _, _ := connectApproved(t, "agent-live-reject")
	ops, admin := adminOps(t, db, svc)
	if _, err := ops.RejectHost.Do(context.Background(), admin, &operations.HostDecisionRequest{
		HostTarget: operations.HostTarget{Project: "proj-1", Host: hostIDOf(t, db, "agent-live-reject")},
	}); err != nil {
		t.Fatalf("reject: %v", err)
	}
	waitGone(t, svc, "agent-live-reject")
}

func TestArchiveHost_ClosesLiveLink(t *testing.T) {
	db, svc, _, _ := connectApproved(t, "agent-live-archive")
	ops, admin := adminOps(t, db, svc)
	if _, err := ops.ArchiveHost.Do(context.Background(), admin, &operations.HostDecisionRequest{
		HostTarget: operations.HostTarget{Project: "proj-1", Host: hostIDOf(t, db, "agent-live-archive")},
	}); err != nil {
		t.Fatalf("archive: %v", err)
	}
	waitGone(t, svc, "agent-live-archive")
}

// The periodic re-check closes a link whose certificate was revoked
// without the live revocation reaching this replica.
func TestRecheckLinks_ClosesRevokedCert(t *testing.T) {
	db, svc, _, pki := connectApproved(t, "agent-recheck")
	ctx := context.Background()
	if n := operations.RecheckLinks(ctx, db, svc); n != 0 {
		t.Fatalf("recheck closed %d healthy links", n)
	}
	if err := db.IssuedCerts().Revoke(ctx, "proj-1", pki.serial, storage.SystemUserID, "test", time.Now()); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if n := operations.RecheckLinks(ctx, db, svc); n != 1 {
		t.Fatalf("recheck closed %d links, want 1", n)
	}
	waitGone(t, svc, "agent-recheck")
}

// The re-check also closes the link of a host rejected behind its
// back.
func TestRecheckLinks_ClosesRejectedHost(t *testing.T) {
	db, svc, _, _ := connectApproved(t, "agent-recheck-host")
	ctx := context.Background()
	if err := db.Hosts().Reject(ctx, hostIDOf(t, db, "agent-recheck-host"), storage.SystemUserID, "", time.Now()); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if n := operations.RecheckLinks(ctx, db, svc); n != 1 {
		t.Fatalf("recheck closed %d links, want 1", n)
	}
	waitGone(t, svc, "agent-recheck-host")
}
