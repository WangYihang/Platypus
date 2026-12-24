package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Agents renew their certificates over the live link
// (STREAM_TYPE_CERT_RENEW), with the real PKI behind the handler.

// renewEnv is a link server whose agents hold certificates of the
// project's real CA.
type renewEnv struct {
	db    *storage.DB
	admin *user.User
	proj  *storage.Project
	pki   *pki.Service
	svc   *core.AgentLinkService
	srv   *httptest.Server
	// tls carries the test server's TLS certificate and Noise key; its
	// own CA and agent certificate are not used.
	tls *agentLinkTestPKI
}

// newRenewEnv starts a link server; withPKI wires renewal.
func newRenewEnv(t *testing.T, withPKI bool) *renewEnv {
	t.Helper()
	db, admin, proj := seedProjectWithCA(t)
	e := &renewEnv{db: db, admin: admin, proj: proj, pki: pki.New(db), svc: core.NewAgentLinkService()}
	e.tls = mintAgentLinkPKI(t, "unused", proj.ID)
	h := NewAgentLinkHandler(e.svc, NewCAPool(db).ProjectCAFn(), link.StaticKeys(e.tls.serverKey)).WithDB(db)
	if withPKI {
		h = h.WithPKI(e.pki)
	}
	e.srv = e.tls.startLinkServer(t, h)
	return e
}

// renewAgent is an agent with a key and its current certificate.
type renewAgent struct {
	id   string
	key  ed25519.PrivateKey
	cert *pki.IssueResult
	der  []byte
}

// enroll issues agentID a certificate for a fresh key, valid for ttl
// (0: the default lifetime), and records its approved host.
func (e *renewEnv) enroll(t *testing.T, agentID string, ttl time.Duration) *renewAgent {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	cert, err := e.pki.IssueAgentCert(context.Background(), pki.IssueInput{
		ProjectID: e.proj.ID, AgentID: agentID, AgentPubKey: key.Public().(ed25519.PublicKey), TTL: ttl,
	})
	if err != nil {
		t.Fatalf("IssueAgentCert: %v", err)
	}
	seedHost(t, e.db, e.proj.ID, agentID, storage.HostApprovalApproved)
	return &renewAgent{id: agentID, key: key, cert: cert, der: pemDER(t, cert.CertPEM)}
}

func pemDER(t *testing.T, s string) []byte {
	t.Helper()
	block, _ := pem.Decode([]byte(s))
	if block == nil {
		t.Fatal("PEM does not decode")
	}
	return block.Bytes
}

// dial connects as a with certificate der and waits for the link to
// register.
func (e *renewEnv) dial(t *testing.T, a *renewAgent, der []byte) *link.Session {
	t.Helper()
	opts := e.tls.dialOptions(t, e.srv.URL)
	static, err := link.StaticKeyFromEd25519(a.key)
	if err != nil {
		t.Fatal(err)
	}
	opts.Static, opts.Cert = static, der
	sess, err := link.Dial(dialCtx(t), opts)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	if !waitRegistered(e.svc, a.id) {
		t.Fatal("agent not registered")
	}
	return sess
}

// askRenewal opens the renewal stream and reads the answer.
func askRenewal(t *testing.T, sess *link.Session) *v2pb.CertRenewResponse {
	t.Helper()
	stream, err := sess.OpenContext(dialCtx(t), v2pb.StreamType_STREAM_TYPE_CERT_RENEW, nil, "test")
	if err != nil {
		t.Fatalf("open renewal stream: %v", err)
	}
	defer func() { _ = stream.Close() }()
	var resp v2pb.CertRenewResponse
	if err := link.ReadFrame(stream, &resp); err != nil {
		t.Fatalf("read renewal response: %v", err)
	}
	return &resp
}

// shortTTL makes a certificate past half its lifetime at once: the
// lifetime is ttl plus 5 minutes of backdating, ttl of it ahead.
const shortTTL = 2 * time.Minute

func TestCertRenew_OverLink(t *testing.T) {
	e := newRenewEnv(t, true)
	a := e.enroll(t, "agent-renew", shortTTL)
	sess := e.dial(t, a, a.der)

	resp := askRenewal(t, sess)
	if resp.GetRejectCode() != "" {
		t.Fatalf("renewal refused: %s: %s", resp.GetRejectCode(), resp.GetRejectMessage())
	}
	ca, err := e.db.ProjectCA().Get(context.Background(), e.proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetCaPem() != ca.CertPEM {
		t.Fatal("response CA is not the project CA")
	}
	der := pemDER(t, resp.GetCertPem())
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(ca.CertPEM))
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("renewed certificate does not chain to the CA: %v", err)
	}
	if !leaf.PublicKey.(ed25519.PublicKey).Equal(a.key.Public()) {
		t.Fatal("renewed certificate is for another key")
	}
	if leaf.SerialNumber.Int64() == a.cert.Serial {
		t.Fatal("renewed certificate reuses the serial")
	}
	row, err := e.db.IssuedCerts().Get(context.Background(), e.proj.ID, leaf.SerialNumber.Int64())
	if err != nil || row.IssuedReason != "rotation" {
		t.Fatalf("renewed row: %+v, %v", row, err)
	}
	if old, _ := e.db.IssuedCerts().Get(context.Background(), e.proj.ID, a.cert.Serial); old.RevokedAt != nil {
		t.Fatal("renewal revoked the old certificate")
	}
	if got, ok := e.svc.Get(a.id); !ok || got == nil {
		t.Fatal("renewal ended the link")
	}

	// The next connect presents the new certificate.
	_ = sess.Close()
	waitGone(t, e.svc, a.id)
	e.dial(t, a, der)
}

func TestCertRenew_TooEarly(t *testing.T) {
	e := newRenewEnv(t, true)
	a := e.enroll(t, "agent-early", 0)
	if resp := askRenewal(t, e.dial(t, a, a.der)); resp.GetRejectCode() != operations.RenewTooEarly {
		t.Fatalf("fresh certificate: %v, want too_early", resp)
	}
}

// What the link was let in with is re-checked against the database:
// changes made behind the link's back refuse the renewal. (Through the
// operations they would also have closed the link.)
func TestCertRenew_Refused(t *testing.T) {
	ctx := context.Background()
	for name, mutate := range map[string]func(e *renewEnv, a *renewAgent) error{
		"revoked serial": func(e *renewEnv, a *renewAgent) error {
			return e.db.IssuedCerts().Revoke(ctx, e.proj.ID, a.cert.Serial, e.admin.ID, "", time.Now())
		},
		"rejected host": func(e *renewEnv, a *renewAgent) error {
			return e.db.Hosts().Reject(ctx, hostIDOf(t, e.db, a.id), e.admin.ID, "", time.Now())
		},
		"archived host": func(e *renewEnv, a *renewAgent) error {
			return e.db.Hosts().Archive(ctx, hostIDOf(t, e.db, a.id), e.admin.ID, "", time.Now())
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRenewEnv(t, true)
			a := e.enroll(t, "agent-refused", shortTTL)
			sess := e.dial(t, a, a.der)
			if err := mutate(e, a); err != nil {
				t.Fatal(err)
			}
			if resp := askRenewal(t, sess); resp.GetRejectCode() != operations.RenewRefused {
				t.Fatalf("%v, want refused", resp)
			}
		})
	}
}

// Strict mode: a link that came up while its certificate was valid
// cannot renew it once it has expired.
func TestCertRenew_ExpiredRefused(t *testing.T) {
	e := newRenewEnv(t, true)
	a := e.enroll(t, "agent-expired", 3*time.Second)
	sess := e.dial(t, a, a.der)
	time.Sleep(time.Until(a.cert.NotAfter) + time.Second)
	resp := askRenewal(t, sess)
	if resp.GetRejectCode() != operations.RenewRefused || !strings.Contains(resp.GetRejectMessage(), "expired") {
		t.Fatalf("%v, want refused: expired", resp)
	}
}

func TestCertRenew_NoPKIUnavailable(t *testing.T) {
	e := newRenewEnv(t, false)
	a := e.enroll(t, "agent-nopki", shortTTL)
	if resp := askRenewal(t, e.dial(t, a, a.der)); resp.GetRejectCode() != operations.RenewUnavailable {
		t.Fatalf("%v, want unavailable", resp)
	}
}

// Revoking the old certificate revokes its renewal too, and closes the
// link that proved the renewal.
func TestCertRenew_RevokeOldClosesRenewedLink(t *testing.T) {
	e := newRenewEnv(t, true)
	a := e.enroll(t, "agent-revoke-old", shortTTL)
	sess := e.dial(t, a, a.der)
	resp := askRenewal(t, sess)
	if resp.GetRejectCode() != "" {
		t.Fatalf("renewal refused: %v", resp)
	}
	_ = sess.Close()
	waitGone(t, e.svc, a.id)
	e.dial(t, a, pemDER(t, resp.GetCertPem()))

	ops, admin := adminOps(t, e.db, e.svc)
	if _, err := ops.RevokeCert.Do(context.Background(), admin, &operations.RevokeCertRequest{
		Project: e.proj.ID, Serial: a.cert.Serial, Reason: "compromised",
	}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	waitGone(t, e.svc, a.id)
	renewed, err := x509.ParseCertificate(pemDER(t, resp.GetCertPem()))
	if err != nil {
		t.Fatal(err)
	}
	if row, _ := e.db.IssuedCerts().Get(context.Background(), e.proj.ID, renewed.SerialNumber.Int64()); row.RevokedAt == nil {
		t.Fatal("the renewed certificate was not revoked with its key")
	}
}

// A renewal racing a revocation of the same key never leaves a
// certificate of a revoked key unrevoked: either the renewal is
// refused, or the revocation sweeps what it issued.
func TestCertRenew_ConcurrentRevoke(t *testing.T) {
	e := newRenewEnv(t, true)
	ctx := context.Background()
	ops := operations.New(operations.Deps{DB: e.db, PKI: e.pki, Links: e.svc})
	admin := &operations.Caller{UserID: e.admin.ID, Username: e.admin.Username, Role: user.RoleAdmin, Origin: operations.OriginREST}
	const agentID = "agent-race"
	agent := &operations.Caller{Agent: &authz.Agent{AgentID: agentID, ProjectID: e.proj.ID}, Origin: operations.OriginREST}
	seedHost(t, e.db, e.proj.ID, agentID, storage.HostApprovalApproved)

	renewed := 0
	for i := range 50 {
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		cert, err := e.pki.IssueAgentCert(ctx, pki.IssueInput{
			ProjectID: e.proj.ID, AgentID: agentID, AgentPubKey: key.Public().(ed25519.PublicKey), TTL: shortTTL,
		})
		if err != nil {
			t.Fatal(err)
		}
		var (
			wg       sync.WaitGroup
			renewErr error
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, renewErr = ops.RenewAgentCert.Do(ctx, agent, &operations.RenewAgentCertRequest{
				Project: e.proj.ID, AgentID: agentID, Cert: pemDER(t, cert.CertPEM),
			})
		}()
		go func() {
			defer wg.Done()
			if _, err := ops.RevokeCert.Do(ctx, admin, &operations.RevokeCertRequest{Project: e.proj.ID, Serial: cert.Serial}); err != nil {
				t.Errorf("round %d: revoke: %v (%v)", i, err, errors.Unwrap(err))
			}
		}()
		wg.Wait()
		if renewErr == nil {
			renewed++
		} else if operations.KindOf(renewErr) != apierror.CodeForbidden {
			t.Fatalf("round %d: renewal failed otherwise than refused: %v", i, renewErr)
		}
	}
	certs, _, err := e.db.IssuedCerts().ListByProject(ctx, e.proj.ID, false, time.Now(), storage.PageOpts{Limit: storage.MaxPageLimit})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range certs {
		if c.AgentID != agentID {
			continue
		}
		n++
		if c.RevokedAt == nil {
			t.Errorf("serial %d (%s) of a revoked key is not revoked", c.Serial, c.IssuedReason)
		}
	}
	if n != 50+renewed {
		t.Fatalf("%d certificates of the agent, want %d", n, 50+renewed)
	}
	t.Logf("renewals that won the race: %d of 50", renewed)
}

// The periodic re-check closes a link once the certificate of its
// handshake expires, even though the agent renewed it over that
// link. The agent takes the close as an ordinary disconnect, not a
// refusal: it reconnects at once with the renewed certificate (the one
// it saved to disk), and that link survives the same re-check.
func TestRecheckLinks_ExpiredCertReconnectsRenewed(t *testing.T) {
	e := newRenewEnv(t, true)
	a := e.enroll(t, "agent-expiry-close", shortTTL)
	opts := e.tls.dialOptions(t, e.srv.URL)
	static, err := link.StaticKeyFromEd25519(a.key)
	if err != nil {
		t.Fatal(err)
	}
	opts.Static = static

	// onDisk is the certificate the agent dials with.
	var onDisk atomic.Pointer[[]byte]
	onDisk.Store(&a.der)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sessions := make(chan *link.Session, 4)
	connect := func() (time.Duration, error) {
		o := opts
		o.Cert = *onDisk.Load()
		sess, err := link.Dial(ctx, o)
		if err != nil {
			return 0, err
		}
		defer func() { _ = sess.Close() }()
		stop := context.AfterFunc(ctx, func() { _ = sess.Close() })
		defer stop()
		start := time.Now()
		sessions <- sess
		for {
			_, stream, err := sess.Accept()
			if err != nil {
				return time.Since(start), err
			}
			_ = stream.Close()
		}
	}
	done := make(chan error, 1)
	go func() { done <- agent.ReconnectLoop(ctx, agent.NewBackoff(), connect, nil) }()

	nextSession := func() *link.Session {
		t.Helper()
		select {
		case s := <-sessions:
			return s
		case err := <-done:
			t.Fatalf("reconnect loop stopped: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("agent did not connect")
		}
		return nil
	}
	resp := askRenewal(t, nextSession())
	if resp.GetRejectCode() != "" {
		t.Fatalf("renewal refused: %s: %s", resp.GetRejectCode(), resp.GetRejectMessage())
	}
	renewed := pemDER(t, resp.GetCertPem())
	onDisk.Store(&renewed)
	leaf, err := x509.ParseCertificate(renewed)
	if err != nil {
		t.Fatal(err)
	}

	expiry := a.cert.NotAfter
	if n := operations.RecheckLinksAt(ctx, e.db, e.svc, expiry); n != 1 {
		t.Fatalf("recheck at expiry closed %d links, want 1", n)
	}
	nextSession()
	waitTrackedSerials(t, e.svc, leaf.SerialNumber.Int64())
	if n := operations.RecheckLinksAt(ctx, e.db, e.svc, expiry); n != 0 {
		t.Fatalf("recheck closed %d links on the renewed certificate", n)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("reconnect loop stopped for good: %v", err)
	}
}

// waitTrackedSerials polls until the tracked links are exactly one,
// proving serial.
func waitTrackedSerials(t *testing.T, svc *core.AgentLinkService, serial int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if tr := svc.Tracked(); len(tr) == 1 && tr[0].Serial == serial {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("tracked links %+v, want one with serial %d", svc.Tracked(), serial)
}

type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// Until its certificate is checked, an agent can be anybody.
func TestRefusedLinkIsLoggedShort(t *testing.T) {
	e := newRenewEnv(t, true)
	a := e.enroll(t, "agent-known", 0)
	id := strings.Repeat("x", 9000)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), URIs: []*url.URL{
		{Scheme: "platypus", Host: "agent", Path: "/" + id}, {Scheme: "platypus", Host: "project", Path: "/" + id},
	}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, a.key.Public(), a.key)
	if err != nil {
		t.Fatal(err)
	}
	opts := e.tls.dialOptions(t, e.srv.URL)
	if opts.Static, err = link.StaticKeyFromEd25519(a.key); err != nil {
		t.Fatal(err)
	}
	opts.Cert = der
	var logged lockedLog
	log.SetHandler(slog.NewTextHandler(&logged, nil))
	t.Cleanup(func() { _ = log.Init(log.FileConfig{}) })
	if _, err := link.Dial(dialCtx(t), opts); !errors.Is(err, link.ErrLinkDenied) {
		t.Fatal(err)
	}
	if got := logged.String(); !strings.Contains(got, "link.refused") || len(got) > 2048 {
		t.Errorf("%d bytes: %.300s", len(got), got)
	}
}
