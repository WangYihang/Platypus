package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

const forgottenSerial = 500

// forgottenCert starts a server restored from a backup: it has the certificate
// that agent-1 enrolled with, not the renewal for the same key that the agent
// dials with.
func forgottenCert(t *testing.T) (*agentLinkTestPKI, *storage.DB, *core.AgentLinkService, func() error) {
	t.Helper()
	pki := mintAgentLinkPKI(t, "agent-1", "proj-1")
	db, srv, svc := startApprovalLinkServer(t, pki)
	pki.recordIssued(t, db, "agent-1")
	seedHost(t, db, "proj-1", "agent-1", storage.HostApprovalApproved)
	opts := pki.dialOptions(t, srv.URL)
	opts.Cert = pki.mintLeaf(t, "agent-1", "proj-1", pki.agentKey.Public().(ed25519.PublicKey), forgottenSerial, x509.ExtKeyUsageClientAuth)
	return pki, db, svc, func() error {
		sess, err := link.Dial(dialCtx(t), opts)
		if err == nil {
			t.Cleanup(func() { _ = sess.Close() })
		}
		return err
	}
}

func recordedCerts(t *testing.T, db *storage.DB) int {
	t.Helper()
	rows, _, err := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"cert.record"}})
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

// The agent is let in, and its certificate is recorded once, so that revoking
// the key ends both.
func TestAgentLinkHandler_ForgottenCertAccepted(t *testing.T) {
	pki, db, _, dial := forgottenCert(t)
	ctx := context.Background()
	rec := activity.New(db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	for range 2 {
		if err := dial(); err != nil {
			t.Fatalf("Dial: %v", err)
		}
	}
	row, err := db.IssuedCerts().Get(ctx, "proj-1", forgottenSerial)
	if err != nil || row.AgentID != "agent-1" || row.IssuedReason != "rotation" {
		t.Fatalf("recorded row %+v, %v", row, err)
	}
	rec.Close()
	if n := recordedCerts(t, db); n != 1 {
		t.Fatalf("%d activity rows, want 1", n)
	}
	if _, err := db.IssuedCerts().RevokeKey(ctx, "proj-1", pki.serial, storage.SystemUserID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := dial(); !errors.Is(err, link.ErrLinkDenied) {
		t.Fatalf("after revoking the key: %v, want ErrLinkDenied", err)
	}
}

// A serial that another agent has by now does not lock the agent out, and the
// other's record stays as it is and does not count for it.
func TestAgentLinkHandler_ForgottenCertSerialTaken(t *testing.T) {
	pki, db, svc, dial := forgottenCert(t)
	ctx := context.Background()
	other := *pki
	_, other.agentKey, _ = ed25519.GenerateKey(rand.Reader)
	other.serial = forgottenSerial
	other.recordIssued(t, db, "agent-2")

	if err := dial(); err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if row, err := db.IssuedCerts().Get(ctx, "proj-1", forgottenSerial); err != nil || row.AgentID != "agent-2" {
		t.Fatalf("the other agent's row %+v, %v", row, err)
	}
	waitTrackedSerials(t, svc, forgottenSerial)
	if n := operations.RecheckLinks(ctx, db, svc); n != 0 {
		t.Fatalf("recheck closed %d links", n)
	}
	if _, err := db.IssuedCerts().RevokeKey(ctx, "proj-1", pki.serial, storage.SystemUserID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := dial(); !errors.Is(err, link.ErrLinkDenied) {
		t.Fatalf("after revoking the key: %v, want ErrLinkDenied", err)
	}
}

// Without an unrevoked certificate of this agent and key the certificate stays
// unknown, and is not recorded.
func TestAgentLinkHandler_ForgottenCertDenied(t *testing.T) {
	ctx := context.Background()
	exec := func(t *testing.T, db *storage.DB, q string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(*testing.T, *agentLinkTestPKI, *storage.DB){
		"another key": func(t *testing.T, _ *agentLinkTestPKI, db *storage.DB) {
			exec(t, db, `UPDATE issued_certs SET pubkey_pem = 'another'`)
		},
		"another agent": func(t *testing.T, _ *agentLinkTestPKI, db *storage.DB) {
			exec(t, db, `UPDATE issued_certs SET agent_id = 'agent-2'`)
		},
		"revoked": func(t *testing.T, pki *agentLinkTestPKI, db *storage.DB) {
			if _, err := db.IssuedCerts().RevokeKey(ctx, "proj-1", pki.serial, storage.SystemUserID, "", time.Now()); err != nil {
				t.Fatal(err)
			}
		},
		"removed host": func(t *testing.T, _ *agentLinkTestPKI, db *storage.DB) {
			h, err := db.Hosts().GetByAgentID(ctx, "agent-1")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Hosts().Remove(ctx, h.ID, storage.SystemUserID, "", time.Now()); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			pki, db, _, dial := forgottenCert(t)
			change(t, pki, db)
			if err := dial(); !errors.Is(err, link.ErrLinkDenied) {
				t.Fatalf("err = %v, want ErrLinkDenied", err)
			}
			if _, err := db.IssuedCerts().Get(ctx, "proj-1", forgottenSerial); !errors.Is(err, storage.ErrNotFound) {
				t.Fatalf("a refused certificate was recorded: %v", err)
			}
		})
	}
}
