package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The approval gate and revocation run inside the encrypted channel:
// the handler answers the authenticated agent with a welcome status
// that link.Dial maps to ErrPendingApproval / ErrApprovalRejected /
// ErrLinkDenied.

func TestAgentLinkHandler_PendingApproval(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-pending", "proj-1")
	db, srv, _ := startApprovalLinkServer(t, pki)
	pki.recordIssued(t, db, "agent-pending")
	seedHost(t, db, "proj-1", "agent-pending", storage.HostApprovalPending)

	_, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if !errors.Is(err, link.ErrPendingApproval) {
		t.Fatalf("err = %v, want ErrPendingApproval", err)
	}
}

func TestAgentLinkHandler_Rejected(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-rejected", "proj-1")
	db, srv, _ := startApprovalLinkServer(t, pki)
	pki.recordIssued(t, db, "agent-rejected")
	seedHost(t, db, "proj-1", "agent-rejected", storage.HostApprovalRejected)

	_, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if !errors.Is(err, link.ErrApprovalRejected) {
		t.Fatalf("err = %v, want ErrApprovalRejected", err)
	}
}

func TestAgentLinkHandler_ApprovedAcceptsLink(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-approved", "proj-1")
	db, srv, svc := startApprovalLinkServer(t, pki)
	pki.recordIssued(t, db, "agent-approved")
	seedHost(t, db, "proj-1", "agent-approved", storage.HostApprovalApproved)

	sess, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer sess.Close()
	if !waitRegistered(svc, "agent-approved") {
		t.Fatal("approved agent not registered")
	}
}

// A revoked certificate is denied even though it chains to the
// project CA and its host is approved.
func TestAgentLinkHandler_RevokedCertDenied(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-revoked", "proj-1")
	db, srv, svc := startApprovalLinkServer(t, pki)
	pki.recordIssued(t, db, "agent-revoked")
	seedHost(t, db, "proj-1", "agent-revoked", storage.HostApprovalApproved)
	if err := db.IssuedCerts().Revoke(context.Background(), "proj-1", pki.serial, storage.SystemUserID, "test", time.Now()); err != nil {
		t.Fatalf("Revoke: %v", err)
	}

	_, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if !errors.Is(err, link.ErrLinkDenied) || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("err = %v, want revocation denial", err)
	}
	if _, ok := svc.Get("agent-revoked"); ok {
		t.Fatal("revoked agent registered")
	}
}

// A certificate the server has no record of issuing is denied.
func TestAgentLinkHandler_UnissuedCertDenied(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-ghost", "proj-1")
	db, srv, _ := startApprovalLinkServer(t, pki)
	seedHost(t, db, "proj-1", "agent-ghost", storage.HostApprovalApproved)

	_, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if !errors.Is(err, link.ErrLinkDenied) {
		t.Fatalf("err = %v, want ErrLinkDenied", err)
	}
}

// A certificate whose project differs from the host row's project is
// denied.
func TestAgentLinkHandler_HostProjectMismatchDenied(t *testing.T) {
	pki := mintAgentLinkPKI(t, "agent-moved", "proj-1")
	db, srv, _ := startApprovalLinkServer(t, pki)
	pki.recordIssued(t, db, "agent-moved")
	seedHost(t, db, "proj-2", "agent-moved", storage.HostApprovalApproved)

	_, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if !errors.Is(err, link.ErrLinkDenied) {
		t.Fatalf("err = %v, want ErrLinkDenied", err)
	}
}

// seedHost inserts a hosts row with the given approval state.
func seedHost(t *testing.T, db *storage.DB, projectID, agentID string, approval storage.HostApprovalStatus) {
	t.Helper()
	if _, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: projectID, AgentID: agentID,
		MachineID: "m-" + agentID, Fingerprint: "fp-" + agentID,
		Hostname:        agentID + "-host",
		SeenAt:          time.Now().UTC(),
		InitialApproval: approval,
	}); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
}

// startApprovalLinkServer wires an in-memory DB (projects proj-1 and
// proj-2) into a fresh AgentLinkHandler + httptest TLS listener.
func startApprovalLinkServer(t *testing.T, pki *agentLinkTestPKI) (*storage.DB, *httptest.Server, *core.AgentLinkService) {
	t.Helper()

	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	systemUserID, err := storage.EnsureSystemUser(ctx, db)
	if err != nil {
		t.Fatalf("EnsureSystemUser: %v", err)
	}
	for _, id := range []string{"proj-1", "proj-2"} {
		if err := db.Projects().Create(ctx, &storage.Project{
			ID: id, Slug: id, Name: "Approval test " + id,
			CreatedAt: time.Now().UTC(), CreatedBy: systemUserID,
		}); err != nil {
			t.Fatalf("Projects.Create: %v", err)
		}
	}

	svc := core.NewAgentLinkService()
	srv := pki.startLinkServer(t, pki.handler(svc).WithDB(db))
	return db, srv, svc
}
