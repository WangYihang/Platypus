package operations

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"net"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// renewFixture: the operations fixture with a PKI, project A's CA, the
// approved host of ag-web-a and a certificate issued to it.
type renewFixture struct {
	*fixture
	pki  *pki.Service
	cert *pki.IssueResult
	der  []byte
	leaf *x509.Certificate
}

func newRenewFixture(t *testing.T) *renewFixture {
	t.Helper()
	f := newFixture(t)
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))
	ctx := context.Background()
	svc := pki.New(f.db)
	if _, err := svc.EnsureCA(ctx, "A", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Hosts().Approve(ctx, f.hostA.ID, "u-global-admin", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	// An hour, so renewals (which the PKI dates from the real clock and
	// gives the default 90 days) clearly outlive it.
	cert, err := svc.IssueAgentCert(ctx, pki.IssueInput{ProjectID: "A", AgentID: "ag-web-a", AgentPubKey: pub, TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode([]byte(cert.CertPEM))
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	f.svc = New(Deps{DB: f.db, PKI: svc})
	return &renewFixture{fixture: f, pki: svc, cert: cert, der: block.Bytes, leaf: leaf}
}

// at sets the clock to the given fraction of the certificate's
// lifetime.
func (f *renewFixture) at(frac float64) {
	life := f.leaf.NotAfter.Sub(f.leaf.NotBefore)
	now := f.leaf.NotBefore.Add(time.Duration(float64(life) * frac))
	f.svc.now = func() time.Time { return now }
}

func (f *renewFixture) renew(c *Caller, agentID string) (*RenewedCert, error) {
	return f.svc.RenewAgentCert.Do(context.Background(), c, &RenewAgentCertRequest{Project: "A", AgentID: agentID, Cert: f.der})
}

// renew_agent_cert is the agent's own: users, even admins, and other
// agents are refused.
func TestRenewAgentCert_Authorization(t *testing.T) {
	f := newRenewFixture(t)
	f.at(0.7)
	for _, role := range []string{"viewer", "operator", "admin", "global-admin", "non-member"} {
		if _, err := f.renew(f.callers[role], "ag-web-a"); !Refused(err) {
			t.Errorf("%s: %v, want refused", role, err)
		}
	}
	if _, err := f.renew(agentCaller("ag-db-a", "A"), "ag-web-a"); !Refused(err) {
		t.Errorf("another agent: %v, want refused", err)
	}
	if _, err := f.renew(agentCaller("ag-web-a", "B"), "ag-web-a"); !Refused(err) {
		t.Errorf("wrong project: %v, want refused", err)
	}
	res, err := f.renew(agentCaller("ag-web-a", "A"), "ag-web-a")
	if err != nil {
		t.Fatalf("own certificate: %v", err)
	}
	if res.Cert.Serial == f.cert.Serial {
		t.Fatal("renewal reused the serial")
	}
}

// Renewal waits for half the lifetime and never renews an expired
// certificate (strict mode).
func TestRenewAgentCert_Window(t *testing.T) {
	f := newRenewFixture(t)
	agent := agentCaller("ag-web-a", "A")

	f.at(0.4)
	_, err := f.renew(agent, "ag-web-a")
	if renewRejectCode(err) != RenewTooEarly {
		t.Fatalf("at 40%%: %v (%s), want too_early", err, renewRejectCode(err))
	}
	f.at(1.0001)
	_, err = f.renew(agent, "ag-web-a")
	if renewRejectCode(err) != RenewRefused || KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("expired: %v, want refused", err)
	}
	f.at(0.55)
	res, err := f.renew(agent, "ag-web-a")
	if err != nil {
		t.Fatalf("at 55%%: %v", err)
	}
	row, err := f.db.IssuedCerts().Get(context.Background(), "A", res.Cert.Serial)
	if err != nil || row.IssuedReason != "rotation" || row.PubKeyPEM == "" {
		t.Fatalf("renewed row %+v, %v", row, err)
	}
}

// The database decides: a revoked or unknown certificate, a rejected,
// pending or archived host are refused; no PKI is unavailable.
func TestRenewAgentCert_AdmissionRules(t *testing.T) {
	ctx := context.Background()
	agent := agentCaller("ag-web-a", "A")
	cases := map[string]func(f *renewFixture){
		"revoked": func(f *renewFixture) {
			if err := f.db.IssuedCerts().Revoke(ctx, "A", f.cert.Serial, "u-global-admin", "", time.Now()); err != nil {
				t.Fatal(err)
			}
		},
		"rejected host": func(f *renewFixture) {
			if err := f.db.Hosts().Reject(ctx, f.hostA.ID, "u-global-admin", "", time.Now()); err != nil {
				t.Fatal(err)
			}
		},
		"archived host": func(f *renewFixture) {
			if err := f.db.Hosts().Archive(ctx, f.hostA.ID, "u-global-admin", "", time.Now()); err != nil {
				t.Fatal(err)
			}
		},
		"unknown serial": func(f *renewFixture) {
			if _, err := f.db.ExecContext(ctx, `DELETE FROM issued_certs WHERE serial = ?`, f.cert.Serial); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newRenewFixture(t)
			f.at(0.7)
			mutate(f)
			_, err := f.renew(agent, "ag-web-a")
			if renewRejectCode(err) != RenewRefused {
				t.Fatalf("%v (%s), want refused", err, renewRejectCode(err))
			}
		})
	}
	t.Run("pending host", func(t *testing.T) {
		f := newRenewFixture(t)
		f.at(0.7)
		if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET approval_status = 'pending' WHERE id = ?`, f.dbA.ID); err != nil {
			t.Fatal(err)
		}
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		cert, err := f.pki.IssueAgentCert(ctx, pki.IssueInput{ProjectID: "A", AgentID: "ag-db-a", AgentPubKey: pub})
		if err != nil {
			t.Fatal(err)
		}
		block, _ := pem.Decode([]byte(cert.CertPEM))
		f.svc.now = func() time.Time { return cert.NotBefore.Add(cert.NotAfter.Sub(cert.NotBefore) * 2 / 3) }
		_, err = f.svc.RenewAgentCert.Do(ctx, agentCaller("ag-db-a", "A"), &RenewAgentCertRequest{Project: "A", AgentID: "ag-db-a", Cert: block.Bytes})
		if renewRejectCode(err) != RenewRefused || err.Error() != "awaiting admin approval" {
			t.Fatalf("%v, want refused", err)
		}
	})
	t.Run("no PKI", func(t *testing.T) {
		f := newRenewFixture(t)
		f.svc = New(Deps{DB: f.db})
		_, err := f.renew(agent, "ag-web-a")
		if renewRejectCode(err) != RenewUnavailable {
			t.Fatalf("%v, want unavailable", err)
		}
	})
}

// The link answers the renewal stream with one CertRenewResponse.
func TestAgentLink_CertRenewStream(t *testing.T) {
	f := newRenewFixture(t)
	f.at(0.7)
	ag := authz.Agent{AgentID: "ag-web-a", ProjectID: "A"}
	hdr := &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_CERT_RENEW}
	read := func(l *AgentLink) *v2pb.CertRenewResponse {
		agent, srv := net.Pipe()
		go l.dispatchStream(context.Background(), hdr, srv)
		var resp v2pb.CertRenewResponse
		if err := link.ReadFrame(agent, &resp); err != nil {
			t.Fatal(err)
		}
		return &resp
	}
	resp := read(&AgentLink{s: f.svc, agent: ag, cert: f.der})
	if resp.GetRejectCode() != "" || resp.GetCertPem() == "" || resp.GetCaPem() != f.cert.CAPem {
		t.Fatalf("renewal: %v", resp)
	}
	resp = read(&AgentLink{s: New(Deps{DB: f.db}), agent: ag, cert: f.der})
	if resp.GetRejectCode() != RenewUnavailable {
		t.Fatalf("no PKI: %v", resp)
	}
}

// renewedLeaf parses a renewal's certificate.
func renewedLeaf(t *testing.T, res *RenewedCert) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode([]byte(res.Cert.CertPEM))
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

// A link outlives its certificate's renewal: the second renewal on the
// same link (still presenting the first certificate, expired by then)
// extends the newest certificate of the key, not the link's.
func TestRenewAgentCert_SecondRenewalOnSameLink(t *testing.T) {
	f := newRenewFixture(t)
	agent := agentCaller("ag-web-a", "A")
	f.at(0.6)
	first, err := f.renew(agent, "ag-web-a")
	if err != nil {
		t.Fatalf("first renewal: %v", err)
	}
	next := renewedLeaf(t, first)
	// Past the link certificate's expiry, at 60% of the renewal's life.
	now := next.NotBefore.Add(next.NotAfter.Sub(next.NotBefore) * 6 / 10)
	if now.Before(f.leaf.NotAfter) {
		t.Fatal("test clock does not pass the link certificate's expiry")
	}
	f.svc.now = func() time.Time { return now }
	second, err := f.renew(agent, "ag-web-a")
	if err != nil {
		t.Fatalf("second renewal on the same link: %v", err)
	}
	if second.Cert.Serial == first.Cert.Serial {
		t.Fatal("second renewal reused the serial")
	}
	if renewedLeaf(t, second).NotAfter.Before(next.NotAfter) {
		t.Fatal("second renewal does not outlive the first")
	}
}

// Repeated requests issue one certificate per half lifetime: once the
// link certificate is renewed, asking again is too early (and is not
// audited), even while the link certificate itself is past half-life.
func TestRenewAgentCert_NoRepeatedIssuance(t *testing.T) {
	f := newRenewFixture(t)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	agent := agentCaller("ag-web-a", "A")
	f.at(0.6)
	if _, err := f.renew(agent, "ag-web-a"); err != nil {
		t.Fatalf("renewal: %v", err)
	}
	for i := range 5 {
		if _, err := f.renew(agent, "ag-web-a"); renewRejectCode(err) != RenewTooEarly {
			t.Fatalf("request %d after the renewal: %v, want too_early", i, err)
		}
	}
	f.at(0.9)
	if _, err := f.renew(agent, "ag-web-a"); renewRejectCode(err) != RenewTooEarly {
		t.Fatalf("at 90%% of the link certificate: %v, want too_early", err)
	}
	rows, _, err := f.db.IssuedCerts().ListByProject(context.Background(), "A", false, time.Now(), storage.PageOpts{})
	if err != nil || len(rows) != 2 {
		t.Fatalf("issued %d certificates, %v; want the original and one renewal", len(rows), err)
	}
	rec.Close()
	var audited int
	if err := f.db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM activities WHERE action = 'cert.renew'`).Scan(&audited); err != nil {
		t.Fatal(err)
	}
	if audited != 1 {
		t.Fatalf("%d cert.renew activity rows, want 1 (too_early is not audited)", audited)
	}
}

// A certificate the server has no record of, of a key it knows, renews by its
// own dates: the known one may have expired.
func TestRenewAgentCert_ForgottenByRestore(t *testing.T) {
	f := newRenewFixture(t)
	ctx := context.Background()
	forgotten, err := f.pki.IssueAgentCert(ctx, pki.IssueInput{ProjectID: "A", AgentID: "ag-web-a",
		AgentPubKey: f.leaf.PublicKey.(ed25519.PublicKey), TTL: 10 * time.Hour, Parent: f.cert.Serial})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `DELETE FROM issued_certs WHERE serial = ?`, forgotten.Serial); err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode([]byte(forgotten.CertPEM))
	f.der = block.Bytes
	f.svc.now = func() time.Time { return forgotten.NotAfter.Add(-3 * time.Hour) }
	res, err := f.renew(agentCaller("ag-web-a", "A"), "ag-web-a")
	if err != nil || res.Cert.Serial <= forgotten.Serial {
		t.Fatalf("renewal = %+v, %v", res, err)
	}
}
