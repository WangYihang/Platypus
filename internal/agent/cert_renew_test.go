package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Certificate renewal on the agent: when to renew, what a renewed
// certificate must satisfy before it replaces the file, and how the
// renewer reacts to each reject code.

// renewCA is a throwaway project CA that can sign agent leaves with
// any key, names and validity.
type renewCA struct {
	cert *x509.Certificate
	key  ed25519.PrivateKey
	pem  []byte
}

func newRenewCA(t *testing.T) *renewCA {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "renew-test-ca"},
		NotBefore:             time.Now().Add(-365 * 24 * time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatalf("CA: %v", err)
	}
	c, _ := x509.ParseCertificate(der)
	return &renewCA{cert: c, key: priv, pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

var renewSerial = big.NewInt(100)

func (ca *renewCA) leaf(t *testing.T, pub ed25519.PublicKey, agentID, projectID string, nb, na time.Time) []byte {
	t.Helper()
	agentURI, _ := url.Parse("platypus://agent/" + agentID)
	projectURI, _ := url.Parse("platypus://project/" + projectID)
	renewSerial = new(big.Int).Add(renewSerial, big.NewInt(1))
	tmpl := &x509.Certificate{
		SerialNumber: renewSerial,
		Subject:      pkix.Name{CommonName: agentID},
		NotBefore:    nb,
		NotAfter:     na,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{agentURI, projectURI},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, pub, ca.key)
	if err != nil {
		t.Fatalf("leaf: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// renewSetup enrolls an identity under a temp root whose certificate
// runs from nb to na, and returns the root, the CA, the key and the
// identity dir.
func renewSetup(t *testing.T, nb, na time.Time) (string, *renewCA, ed25519.PrivateKey, string) {
	t.Helper()
	ca := newRenewCA(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	root := t.TempDir()
	fp, err := CAFingerprint(ca.pem)
	if err != nil {
		t.Fatalf("CAFingerprint: %v", err)
	}
	dir := IdentitySubdir(root, fp)
	if err := SaveIdentity(dir, priv, ca.leaf(t, pub, "ag-1", "proj-1", nb, na), ca.pem); err != nil {
		t.Fatalf("SaveIdentity: %v", err)
	}
	if err := WriteActive(root, fp); err != nil {
		t.Fatalf("WriteActive: %v", err)
	}
	return root, ca, priv, dir
}

// fakeOpener answers each STREAM_TYPE_CERT_RENEW open with the next
// queued response (a nil one is an open error), and once the queue is
// empty fails the open and calls closed (the link went away).
type fakeOpener struct {
	mu        sync.Mutex
	responses []*v2pb.CertRenewResponse
	opened    int
	closed    func()
	// onOpen, when set, runs at every open.
	onOpen func()
}

func (o *fakeOpener) OpenContext(_ context.Context, st v2pb.StreamType, _ []byte, _ string) (io.ReadWriteCloser, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if st != v2pb.StreamType_STREAM_TYPE_CERT_RENEW {
		return nil, errors.New("unexpected stream type")
	}
	if o.onOpen != nil {
		o.onOpen()
	}
	if len(o.responses) == 0 {
		if o.closed != nil {
			o.closed()
		}
		return nil, errors.New("link closed")
	}
	resp := o.responses[0]
	if resp == nil {
		o.responses = o.responses[1:]
		return nil, errors.New("stream open failed")
	}
	o.responses = o.responses[1:]
	o.opened++
	a, b := net.Pipe()
	go func() {
		_ = link.WriteFrame(b, resp)
		_ = b.Close()
	}()
	return a, nil
}

// fakeClock records the waits the renewer asks for and advances the
// clock by them instead of sleeping.
type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Wait(ctx context.Context, d time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waits = append(c.waits, d)
	if d > 0 {
		c.now = c.now.Add(d)
	}
	return ctx.Err()
}

func noJitter(n int64) int64 { return n / 2 }

// linkCtx is the context of a link that closes when o runs out of
// responses.
func linkCtx(t *testing.T, o *fakeOpener) context.Context {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	o.closed = cancel
	return ctx
}

func readCert(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, crtFileName))
	if err != nil {
		t.Fatalf("read cert: %v", err)
	}
	return b
}

func TestRenewAt_Window(t *testing.T) {
	nb := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	leaf := &x509.Certificate{NotBefore: nb, NotAfter: nb.Add(90 * 24 * time.Hour)}
	lo, hi := nb.Add(55*24*time.Hour+12*time.Hour), nb.Add(64*24*time.Hour+12*time.Hour) // 60d ± 4.5d (5% of 90d)
	if got := RenewAt(leaf, func(int64) int64 { return 0 }); !got.Equal(lo) {
		t.Fatalf("earliest RenewAt = %s, want %s", got, lo)
	}
	if got := RenewAt(leaf, func(n int64) int64 { return n - 1 }); !got.Before(hi) || got.Before(hi.Add(-time.Second)) {
		t.Fatalf("latest RenewAt = %s, want just before %s", got, hi)
	}
	for range 100 {
		if got := RenewAt(leaf, nil); got.Before(lo) || !got.Before(hi) {
			t.Fatalf("RenewAt = %s outside [%s, %s)", got, lo, hi)
		}
	}
}

// A good renewal replaces the certificate file, keeps the key, and
// the renewer then waits for the new certificate's turn.
func TestCertRenewer_PersistsAndKeepsKey(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	root, ca, priv, dir := renewSetup(t, now.Add(-70*time.Minute), now.Add(30*time.Minute))
	keyBefore, _ := os.ReadFile(filepath.Join(dir, keyFileName))
	renewed := ca.leaf(t, priv.Public().(ed25519.PublicKey), "ag-1", "proj-1", now, now.Add(100*time.Minute))
	o := &fakeOpener{responses: []*v2pb.CertRenewResponse{{CertPem: string(renewed), CaPem: string(ca.pem)}}}
	clk := &fakeClock{now: now}
	r := &CertRenewer{Root: root, Now: clk.Now, Rand: noJitter, Wait: clk.Wait}
	if err := r.Serve(linkCtx(t, o), o); err != nil || o.opened != 1 {
		t.Fatalf("Serve = %v after %d renewals; want nil after one renewal and the link's close", err, o.opened)
	}
	if got := readCert(t, dir); string(got) != string(renewed) {
		t.Fatal("certificate file was not replaced by the renewed certificate")
	}
	if keyAfter, _ := os.ReadFile(filepath.Join(dir, keyFileName)); string(keyAfter) != string(keyBefore) {
		t.Fatal("renewal changed the key file")
	}
	id, err := LoadActiveIdentity(root)
	if err != nil || string(id.CertPEM) != string(renewed) || !id.PrivateKey.Equal(priv) {
		t.Fatalf("active identity after renewal: %v", err)
	}
	// First wait: already past RenewAt (overdue, <= 0). Second: until
	// the new certificate's RenewAt, two thirds of 100 minutes on.
	if len(clk.waits) != 2 || clk.waits[0] > 0 || clk.waits[1] <= time.Hour {
		t.Fatalf("waits = %v", clk.waits)
	}
}

// A response that fails any check leaves the file alone and is
// retried later: an hour, capped at a quarter of the 30 minutes left.
func TestCertRenewer_RejectsBadCertificates(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	later := now.Add(100 * time.Minute)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	otherCA := newRenewCA(t)
	cases := map[string]func(ca *renewCA, pub ed25519.PublicKey) (cert, caPEM []byte){
		"wrong key": func(ca *renewCA, _ ed25519.PublicKey) ([]byte, []byte) {
			return ca.leaf(t, otherPub, "ag-1", "proj-1", now, later), ca.pem
		},
		"wrong agent SAN": func(ca *renewCA, pub ed25519.PublicKey) ([]byte, []byte) {
			return ca.leaf(t, pub, "ag-2", "proj-1", now, later), ca.pem
		},
		"wrong project SAN": func(ca *renewCA, pub ed25519.PublicKey) ([]byte, []byte) {
			return ca.leaf(t, pub, "ag-1", "proj-2", now, later), ca.pem
		},
		"other CA": func(_ *renewCA, pub ed25519.PublicKey) ([]byte, []byte) {
			return otherCA.leaf(t, pub, "ag-1", "proj-1", now, later), otherCA.pem
		},
		"CA changed": func(ca *renewCA, pub ed25519.PublicKey) ([]byte, []byte) {
			return ca.leaf(t, pub, "ag-1", "proj-1", now, later), otherCA.pem
		},
		"not later": func(ca *renewCA, pub ed25519.PublicKey) ([]byte, []byte) {
			return ca.leaf(t, pub, "ag-1", "proj-1", now, now.Add(30*time.Minute)), ca.pem
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			root, ca, priv, dir := renewSetup(t, now.Add(-70*time.Minute), now.Add(30*time.Minute))
			before := readCert(t, dir)
			cert, caPEM := mk(ca, priv.Public().(ed25519.PublicKey))
			o := &fakeOpener{responses: []*v2pb.CertRenewResponse{{CertPem: string(cert), CaPem: string(caPEM)}}}
			clk := &fakeClock{now: now}
			r := &CertRenewer{Root: root, Now: clk.Now, Rand: noJitter, Wait: clk.Wait}
			_ = r.Serve(linkCtx(t, o), o)
			if got := readCert(t, dir); string(got) != string(before) {
				t.Fatal("a rejected certificate replaced the file")
			}
			want := 30 * time.Minute / 4
			if len(clk.waits) < 2 || clk.waits[1] < want || clk.waits[1] > want+want/10 {
				t.Fatalf("waits = %v; want a retry after about %s", clk.waits, want)
			}
		})
	}
}

// An older server answers the unknown stream with StreamReject
// "unsupported_type": the renewer stops for this link and leaves the
// certificate alone.
func TestCertRenewer_OldServer(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	root, _, _, dir := renewSetup(t, now.Add(-70*time.Minute), now.Add(30*time.Minute))
	before := readCert(t, dir)
	// Encode a real StreamReject: the renewer decodes it as a
	// CertRenewResponse (same field numbers).
	o := &rejectOpener{reject: &v2pb.StreamReject{Code: "unsupported_type", Message: "stream type 13 not supported"}}
	clk := &fakeClock{now: now}
	r := &CertRenewer{Root: root, Now: clk.Now, Rand: noJitter, Wait: clk.Wait}
	if err := r.Serve(t.Context(), o); !errors.Is(err, ErrRenewUnsupported) {
		t.Fatalf("Serve = %v; want ErrRenewUnsupported", err)
	}
	if got := readCert(t, dir); string(got) != string(before) {
		t.Fatal("certificate changed")
	}
}

type rejectOpener struct{ reject *v2pb.StreamReject }

func (o *rejectOpener) OpenContext(context.Context, v2pb.StreamType, []byte, string) (io.ReadWriteCloser, error) {
	a, b := net.Pipe()
	go func() {
		_ = link.WriteFrame(b, o.reject)
		_ = b.Close()
	}()
	return a, nil
}

// Each reject code waits its own delay before asking again; the
// renewal that finally succeeds is saved.
func TestCertRenewer_RetriesPerRejectCode(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	day := 24 * time.Hour
	root, ca, priv, dir := renewSetup(t, now.Add(-60*day), now.Add(30*day))
	renewed := ca.leaf(t, priv.Public().(ed25519.PublicKey), "ag-1", "proj-1", now, now.Add(90*day))
	o := &fakeOpener{responses: []*v2pb.CertRenewResponse{
		{RejectCode: "unavailable", RejectMessage: "database down"},
		{RejectCode: "too_early", RejectMessage: "not due"},
		{RejectCode: "refused", RejectMessage: "host pending"},
		{CertPem: string(renewed), CaPem: string(ca.pem)},
	}}
	clk := &fakeClock{now: now}
	r := &CertRenewer{Root: root, Now: clk.Now, Rand: noJitter, Wait: clk.Wait}
	_ = r.Serve(linkCtx(t, o), o)
	if o.opened != 4 {
		t.Fatalf("opened %d renewal streams, want 4", o.opened)
	}
	want := []time.Duration{time.Hour, 6 * time.Hour, time.Hour}
	for i, base := range want {
		got := clk.waits[i+1]
		if got < base || got > base+base/10 {
			t.Fatalf("retry %d waited %s, want %s plus up to 10%% jitter (waits %v)", i, got, base, clk.waits)
		}
	}
	if got := readCert(t, dir); string(got) != string(renewed) {
		t.Fatal("the final renewal was not saved")
	}
}

// Serve returns nil once its context ends, even mid-wait.
func TestCertRenewer_StopsWithContext(t *testing.T) {
	now := time.Now()
	root, _, _, _ := renewSetup(t, now.Add(-time.Minute), now.Add(time.Hour))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- (&CertRenewer{Root: root}).Serve(ctx, &fakeOpener{}) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after cancel")
	}
}

func TestIdentityExpired(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	root, _, _, _ := renewSetup(t, now.Add(-2*time.Hour), now.Add(-time.Hour))
	if na, expired := IdentityExpired(root, now); !expired || !na.Equal(now.Add(-time.Hour)) {
		t.Fatalf("IdentityExpired = %s, %v; want expired an hour ago", na, expired)
	}
	if _, expired := IdentityExpired(root, now.Add(-90*time.Minute)); expired {
		t.Fatal("a certificate still valid at now reported expired")
	}
	if _, expired := IdentityExpired(t.TempDir(), now); expired {
		t.Fatal("no identity reported expired")
	}
}

// SaveCertificate swaps only the certificate, leaves no temp file
// behind, and the identity loads with the new certificate.
func TestSaveCertificate_Atomic(t *testing.T) {
	now := time.Now()
	root, ca, priv, dir := renewSetup(t, now.Add(-time.Minute), now.Add(time.Hour))
	renewed := ca.leaf(t, priv.Public().(ed25519.PublicKey), "ag-1", "proj-1", now, now.Add(2*time.Hour))
	if err := SaveCertificate(dir, renewed); err != nil {
		t.Fatalf("SaveCertificate: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
	id, err := LoadActiveIdentity(root)
	if err != nil || string(id.CertPEM) != string(renewed) {
		t.Fatalf("LoadActiveIdentity after SaveCertificate: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, crtFileName)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("certificate file mode: %v %v", fi, err)
	}
	// A failed write leaves the old file in place.
	if err := SaveCertificate(filepath.Join(dir, "missing"), renewed); err == nil {
		t.Fatal("SaveCertificate into a missing dir succeeded")
	}
}

// After a renewal the next connect presents the renewed certificate.
func TestBootstrapV2_DialsWithRenewedCert(t *testing.T) {
	pki := mintLinkTestPKI(t, "agent-renewed", "proj-1")
	serverKey := mustServerKey(t)
	root := t.TempDir()
	dir := saveEnrolled(t, root, pki, link.EncodeServerKey(serverKey.Public))

	// Re-sign the same key with a later expiry; the test PKI's CA key
	// is not kept, so swap in a fresh CA for both the CA and the leaf.
	ca := newRenewCA(t)
	pub := pki.agentKey.Public().(ed25519.PublicKey)
	renewed := ca.leaf(t, pub, "agent-renewed", "proj-1", time.Now().Add(-time.Minute), time.Now().Add(2*time.Hour))
	if err := SaveCertificate(dir, renewed); err != nil {
		t.Fatalf("SaveCertificate: %v", err)
	}

	srv, certs := stubLinkServer(t, pki, serverKey, link.Welcome{Status: link.WelcomeOK})
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sess, err := BootstrapV2(ctx, BootstrapV2Options{IdentityDir: root, ServerURL: wsURL(srv)})
	if err != nil {
		t.Fatalf("BootstrapV2: %v", err)
	}
	sess.Close()
	block, _ := pem.Decode(renewed)
	if got := <-certs; string(got) != string(block.Bytes) {
		t.Fatal("the connect did not present the renewed certificate")
	}
}

// An expired identity without an install token is still returned (the
// connect is refused and main explains); with a token the agent tries
// to enroll again, and a failure says the certificate expired.
func TestLoadOrEnroll_ExpiredIdentity(t *testing.T) {
	now := time.Now()
	root, _, _, _ := renewSetup(t, now.Add(-2*time.Hour), now.Add(-time.Hour))
	if _, err := loadOrEnroll(t.Context(), root, BootstrapV2Options{}); err != nil {
		t.Fatalf("without a PAT: %v", err)
	}
	// A retry of a process that already had its chance keeps the
	// identity, token or not.
	if _, err := loadOrEnroll(t.Context(), root, BootstrapV2Options{PAT: "pat"}); err != nil {
		t.Fatalf("with a PAT but no re-enrollment: %v", err)
	}
	_, err := loadOrEnroll(t.Context(), root, BootstrapV2Options{PAT: "pat", ReenrollExpired: true})
	if !errors.Is(err, ErrCertificateExpired) {
		t.Fatalf("re-enrollment failure = %v; want ErrCertificateExpired", err)
	}
}

// With a short lifetime every retry delay is capped at a quarter of
// the time left, and never below a minute.
func TestCertRenewer_ShortTTLCapsRetries(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	// One hour, 20 minutes left: RenewAt (40 minutes in) is now.
	root, _, _, _ := renewSetup(t, now.Add(-40*time.Minute), now.Add(20*time.Minute))
	o := &fakeOpener{responses: []*v2pb.CertRenewResponse{
		{RejectCode: "too_early"},
		{RejectCode: "unavailable"},
		{RejectCode: "refused"},
		{RejectCode: "refused"},
		{RejectCode: "refused"},
		{RejectCode: "refused"},
		{RejectCode: "refused"},
		{RejectCode: "refused"},
		{RejectCode: "refused"},
	}}
	clk := &fakeClock{now: now}
	r := &CertRenewer{Root: root, Now: clk.Now, Rand: func(int64) int64 { return 0 }, Wait: clk.Wait}
	err := r.Serve(linkCtx(t, o), o)
	if !errors.Is(err, ErrCertificateExpired) && err != nil {
		t.Fatalf("Serve = %v", err)
	}
	left := 20 * time.Minute
	for i, w := range clk.waits[1:] {
		want := max(min(time.Hour, left/4), time.Minute)
		if i == 0 {
			want = left / 4 // too_early's 6 hours, capped
		}
		if w != want {
			t.Fatalf("retry %d waited %s with %s left, want %s (waits %v)", i, w, left, want, clk.waits)
		}
		left -= w
	}
	if len(clk.waits) < 4 {
		t.Fatalf("waits = %v; want several capped retries", clk.waits)
	}
}

// A renewal stream that cannot be opened (or read) does not end
// renewal on a live link: it is retried with a growing delay, and the
// renewal that then succeeds is saved.
func TestCertRenewer_StreamErrorsBackOff(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	day := 24 * time.Hour
	root, ca, priv, dir := renewSetup(t, now.Add(-60*day), now.Add(30*day))
	renewed := ca.leaf(t, priv.Public().(ed25519.PublicKey), "ag-1", "proj-1", now, now.Add(90*day))
	o := &fakeOpener{responses: []*v2pb.CertRenewResponse{nil, nil, nil, {CertPem: string(renewed), CaPem: string(ca.pem)}}}
	clk := &fakeClock{now: now}
	r := &CertRenewer{Root: root, Now: clk.Now, Rand: func(int64) int64 { return 0 }, Wait: clk.Wait}
	if err := r.Serve(linkCtx(t, o), o); err != nil {
		t.Fatalf("Serve = %v; want nil at the link's close", err)
	}
	if got := readCert(t, dir); string(got) != string(renewed) {
		t.Fatal("the renewal after the stream errors was not saved")
	}
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute}
	if len(clk.waits) < 4 || clk.waits[1] != want[0] || clk.waits[2] != want[1] || clk.waits[3] != want[2] {
		t.Fatalf("waits = %v; want backoff %v after the first", clk.waits, want)
	}
}

// An agent clock behind the server's still accepts a certificate that
// starts (by its clock) in the future; it must still outlive the
// current one.
func TestCheckRenewal_AgentClockBehind(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	root, ca, priv, _ := renewSetup(t, now.Add(-70*time.Minute), now.Add(30*time.Minute))
	id, cur, err := loadActiveLeaf(root)
	if err != nil {
		t.Fatal(err)
	}
	pub := priv.Public().(ed25519.PublicKey)
	// The server's clock is 10 minutes ahead (beyond its 5 minute
	// backdating).
	renewed := ca.leaf(t, pub, "ag-1", "proj-1", now.Add(5*time.Minute), now.Add(100*time.Minute))
	if _, err := checkRenewal(id, cur, renewed, ca.pem, now); err != nil {
		t.Fatalf("certificate from a server clock ahead: %v", err)
	}
	stale := ca.leaf(t, pub, "ag-1", "proj-1", now.Add(5*time.Minute), now.Add(20*time.Minute))
	if _, err := checkRenewal(id, cur, stale, ca.pem, now); err == nil {
		t.Fatal("a certificate that does not outlive the current one was accepted")
	}
}

// SaveCertificate refuses a certificate for another key than the one
// on disk (the host was enrolled again meanwhile) and keeps the file.
func TestSaveCertificate_KeyMismatch(t *testing.T) {
	now := time.Now()
	_, ca, _, dir := renewSetup(t, now.Add(-time.Minute), now.Add(time.Hour))
	before := readCert(t, dir)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	other := ca.leaf(t, otherPub, "ag-1", "proj-1", now, now.Add(2*time.Hour))
	if err := SaveCertificate(dir, other); !errors.Is(err, ErrIdentityReplaced) {
		t.Fatalf("SaveCertificate for another key = %v; want ErrIdentityReplaced", err)
	}
	if got := readCert(t, dir); string(got) != string(before) {
		t.Fatal("a certificate for another key replaced the file")
	}
}

// A re-enrollment while a renewal is in flight (a new key on disk)
// makes the renewer drop the old key's certificate and stop.
func TestCertRenewer_StopsWhenReenrolled(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	root, ca, priv, dir := renewSetup(t, now.Add(-70*time.Minute), now.Add(30*time.Minute))
	renewed := ca.leaf(t, priv.Public().(ed25519.PublicKey), "ag-1", "proj-1", now, now.Add(100*time.Minute))
	newPub, newPriv, _ := ed25519.GenerateKey(rand.Reader)
	reenrolled := ca.leaf(t, newPub, "ag-2", "proj-1", now, now.Add(90*time.Minute))
	o := &fakeOpener{
		responses: []*v2pb.CertRenewResponse{{CertPem: string(renewed), CaPem: string(ca.pem)}},
		onOpen: func() {
			if err := SaveIdentity(dir, newPriv, reenrolled, ca.pem); err != nil {
				t.Error(err)
			}
		},
	}
	clk := &fakeClock{now: now}
	r := &CertRenewer{Root: root, Now: clk.Now, Rand: noJitter, Wait: clk.Wait}
	if err := r.Serve(linkCtx(t, o), o); !errors.Is(err, ErrIdentityReplaced) {
		t.Fatalf("Serve = %v; want ErrIdentityReplaced", err)
	}
	if got := readCert(t, dir); string(got) != string(reenrolled) {
		t.Fatal("the old key's renewal overwrote the re-enrolled certificate")
	}
}
