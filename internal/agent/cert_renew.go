package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Certificate renewal. An agent's certificate lasts the server's
// --agent-cert-ttl (90 days by default). While its link is up the
// agent asks the server for a new one, for the same key, once two
// thirds of the lifetime have passed (STREAM_TYPE_CERT_RENEW), and
// swaps the certificate file. The live link keeps running on the old
// certificate; the next connect presents the new one.
//
// Only a valid certificate renews: an agent offline for longer than
// the lifetime is refused at connect and must be enrolled again
// (IdentityExpired).

// Retry delays per reject code of a CertRenewResponse. Each is capped
// at a quarter of the time the certificate has left (see retryDelay),
// so a short --agent-cert-ttl still gets several tries.
const (
	// renewRetryTooEarly follows "too_early": the server thinks it is
	// not due yet (clock skew, a changed lifetime).
	renewRetryTooEarly = 6 * time.Hour
	// renewRetry follows "refused", "unavailable" and a response the
	// agent does not accept; it also bounds the backoff after a
	// renewal stream that could not be opened or read.
	renewRetry = time.Hour
	// renewRetryMin is the shortest delay between two requests.
	renewRetryMin = time.Minute
	// renewUrgent is how close to expiry a failed renewal is logged as
	// an error rather than a warning.
	renewUrgent = 72 * time.Hour
	// renewTimeout bounds one renewal request.
	renewTimeout = time.Minute
)

// Reject codes of a CertRenewResponse (see operations.Renew*).
const (
	renewUnsupported = "unsupported_type"
	renewTooEarly    = "too_early"
)

// ErrRenewUnsupported means the server cannot renew certificates (an
// older build): the renewer stops for this link and tries on the next.
var ErrRenewUnsupported = errors.New("agent: server does not renew certificates")

// ErrCertificateExpired marks a failure caused by the agent's own
// certificate having expired: it cannot renew itself and must be
// enrolled again.
var ErrCertificateExpired = errors.New("agent: certificate expired")

// ErrIdentityReplaced means the identity on disk no longer has the key
// the renewer started with (the host was enrolled again): a renewal
// for the old key must not be saved, and the renewer stops.
var ErrIdentityReplaced = errors.New("agent: identity on disk was replaced")

// RenewAt returns when to renew leaf: two thirds into its lifetime,
// moved by up to 5% of the lifetime either way at random so a fleet
// enrolled together does not renew together. rnd returns a uniform
// value in [0, n); nil uses rand.Int64N.
func RenewAt(leaf *x509.Certificate, rnd func(n int64) int64) time.Time {
	life := leaf.NotAfter.Sub(leaf.NotBefore)
	at := leaf.NotBefore.Add(life / 3 * 2)
	if span := life / 20; span > 0 {
		if rnd == nil {
			rnd = rand.Int64N
		}
		at = at.Add(time.Duration(rnd(int64(2*span))) - span)
	}
	return at
}

// retryDelay caps d at a quarter of left, the time the certificate has
// left, and keeps it at least renewRetryMin.
func retryDelay(d, left time.Duration) time.Duration {
	return max(min(d, left/4), renewRetryMin)
}

// LinkOpener opens a stream on the link; *link.Session implements it.
type LinkOpener interface {
	OpenContext(ctx context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error)
}

// CertRenewer renews the active identity's certificate over a link.
// The zero value of every field but Root is usable.
type CertRenewer struct {
	// Root is the identity root (ResolveIdentityDir).
	Root string
	// Now is the clock; time.Now by default.
	Now func() time.Time
	// Rand returns a uniform value in [0, n); rand.Int64N by default.
	Rand func(n int64) int64
	// Wait blocks for d or until ctx ends, returning ctx.Err() then;
	// a timer by default. Tests replace it.
	Wait func(ctx context.Context, d time.Duration) error
}

// Serve renews the certificate whenever it is due, for as long as the
// link o is up (until ctx ends: the caller cancels it when the link
// closes): it sleeps until RenewAt, asks the server, checks and saves
// the new certificate, and starts over with it. A refusal, and a
// renewal stream that cannot be opened or read, is retried later (see
// the renewRetry delays). It returns nil when ctx ends,
// ErrRenewUnsupported when the server cannot renew,
// ErrIdentityReplaced when the host was enrolled again,
// ErrCertificateExpired once the certificate has expired, and the error
// when the identity cannot be loaded. Run it once per link.
func (r *CertRenewer) Serve(ctx context.Context, o LinkOpener) error {
	var key ed25519.PublicKey
	for {
		id, leaf, err := loadActiveLeaf(r.Root)
		if err != nil {
			return err
		}
		pub := id.PrivateKey.Public().(ed25519.PublicKey)
		if key == nil {
			key = pub
		} else if !key.Equal(pub) {
			return ErrIdentityReplaced
		}
		if err := r.wait(ctx, RenewAt(leaf, r.Rand).Sub(r.now())); err != nil {
			return nil
		}
		if err := r.renewOrRetry(ctx, o, id, leaf); err != nil || ctx.Err() != nil {
			return err
		}
	}
}

// renewOrRetry asks until a new certificate is saved (nil), waiting
// the delay each failure calls for. It returns nil as well when ctx
// ends, and the error that ends Serve.
func (r *CertRenewer) renewOrRetry(ctx context.Context, o LinkOpener, id *Identity, leaf *x509.Certificate) error {
	backoff := renewRetryMin
	for {
		retry, err := r.renew(ctx, o, id, leaf)
		if ctx.Err() != nil {
			return nil
		}
		switch {
		case errors.Is(err, ErrRenewUnsupported), errors.Is(err, ErrIdentityReplaced):
			return err
		case err == nil && retry == 0:
			return nil
		}
		left := leaf.NotAfter.Sub(r.now())
		if left <= 0 {
			log.L.Error("agent: certificate renewal stops: " + ExpiredCertificateHelp(leaf.NotAfter))
			return fmt.Errorf("%w at %s", ErrCertificateExpired, leaf.NotAfter.UTC().Format(time.RFC3339))
		}
		if err != nil { // the stream failed: back off while the link lasts
			retry, backoff = backoff, min(2*backoff, renewRetry)
			r.logRefusal(left, "stream_failed", err.Error(), retryDelay(retry, left))
		}
		retry = retryDelay(retry, left)
		if err := r.wait(ctx, retry+r.jitter(retry/10)); err != nil {
			return nil
		}
	}
}

// renew asks once. It returns 0 once the new certificate is saved, the
// delay before asking again after a refusal (logged), the error of a
// renewal stream that failed, ErrRenewUnsupported, or
// ErrIdentityReplaced.
func (r *CertRenewer) renew(ctx context.Context, o LinkOpener, id *Identity, leaf *x509.Certificate) (time.Duration, error) {
	resp, err := requestRenewal(ctx, o)
	if err != nil {
		return 0, err
	}
	left := leaf.NotAfter.Sub(r.now())
	switch code := resp.GetRejectCode(); code {
	case "":
	case renewUnsupported:
		log.L.Info("agent: server does not renew certificates; renew by upgrading the server",
			"not_after", leaf.NotAfter.UTC().Format(time.RFC3339))
		return 0, ErrRenewUnsupported
	case renewTooEarly:
		r.logRefusal(left, code, resp.GetRejectMessage(), retryDelay(renewRetryTooEarly, left))
		return renewRetryTooEarly, nil
	default:
		r.logRefusal(left, code, resp.GetRejectMessage(), retryDelay(renewRetry, left))
		return renewRetry, nil
	}
	certPEM := []byte(resp.GetCertPem())
	newLeaf, err := checkRenewal(id, leaf, certPEM, []byte(resp.GetCaPem()), r.now())
	if err != nil {
		r.logRefusal(left, "invalid_response", err.Error(), retryDelay(renewRetry, left))
		return renewRetry, nil
	}
	if err := SaveCertificate(id.Dir, certPEM); err != nil {
		if errors.Is(err, ErrIdentityReplaced) {
			log.L.Warn("agent: identity was replaced (re-enrolled); not saving the renewed certificate of the old key")
			return 0, ErrIdentityReplaced
		}
		r.logRefusal(left, "save_failed", err.Error(), retryDelay(renewRetry, left))
		return renewRetry, nil
	}
	log.L.Info("agent: certificate renewed; the next connect uses it",
		"serial", newLeaf.SerialNumber.String(), "not_after", newLeaf.NotAfter.UTC().Format(time.RFC3339))
	return 0, nil
}

// logRefusal logs a failed renewal: a warning, or an error once the
// certificate has less than renewUrgent left.
func (r *CertRenewer) logRefusal(left time.Duration, code, msg string, retry time.Duration) {
	level := slog.LevelWarn
	if left < renewUrgent {
		level = slog.LevelError
	}
	log.L.Log(context.Background(), level, "agent: certificate renewal failed; retrying",
		"code", code, "reason", msg, "expires_in", left.Round(time.Minute).String(), "retry_in", retry.String())
}

// requestRenewal opens the renewal stream and reads the server's one
// answer.
func requestRenewal(ctx context.Context, o LinkOpener) (*v2pb.CertRenewResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, renewTimeout)
	defer cancel()
	stream, err := o.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_CERT_RENEW, nil, "cert-renew")
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	var resp v2pb.CertRenewResponse
	if err := link.ReadFrame(stream, &resp); err != nil {
		return nil, fmt.Errorf("agent: read renewal response: %w", err)
	}
	return &resp, nil
}

// checkRenewal accepts a renewed certificate only if it is for the
// agent's own key, names the same agent and project, chains to the
// project CA the agent holds (which the server must not have changed)
// and outlives the current one.
func checkRenewal(id *Identity, cur *x509.Certificate, certPEM, caPEM []byte, now time.Time) (*x509.Certificate, error) {
	leaf, err := parseCertPEM(certPEM)
	if err != nil {
		return nil, fmt.Errorf("certificate: %w", err)
	}
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	if !ok || !pub.Equal(id.PrivateKey.Public()) {
		return nil, errors.New("certificate is not for this agent's key")
	}
	gotAgent, gotProject := agentSANs(leaf)
	wantAgent, wantProject := agentSANs(cur)
	if gotAgent == "" || gotAgent != wantAgent || gotProject != wantProject {
		return nil, fmt.Errorf("certificate names agent %q in project %q, want %q in %q", gotAgent, gotProject, wantAgent, wantProject)
	}
	ca, err := parseCertPEM(id.CAPEM)
	if err != nil {
		return nil, fmt.Errorf("project CA on disk: %w", err)
	}
	sent, err := parseCertPEM(caPEM)
	if err != nil || !bytes.Equal(sent.Raw, ca.Raw) {
		return nil, errors.New("server sent a different project CA")
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	// At the certificate's start at the earliest: an agent clock
	// behind the server's must not reject a certificate that is not
	// valid yet by it (freshness is the NotAfter check below).
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, CurrentTime: maxTime(now, leaf.NotBefore), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		return nil, fmt.Errorf("certificate does not chain to the project CA: %w", err)
	}
	if !leaf.NotAfter.After(cur.NotAfter) {
		return nil, fmt.Errorf("certificate expires %s, not after the current one", leaf.NotAfter.UTC().Format(time.RFC3339))
	}
	return leaf, nil
}

// IdentityExpired reports whether the active identity under root holds
// a certificate that has expired at now, and when it expired. Any
// failure to read one is "not expired".
func IdentityExpired(root string, now time.Time) (notAfter time.Time, expired bool) {
	_, leaf, err := loadActiveLeaf(root)
	if err != nil {
		return time.Time{}, false
	}
	return leaf.NotAfter, !now.Before(leaf.NotAfter)
}

// ExpiredCertificateHelp is the actionable explanation of an expired
// agent certificate.
func ExpiredCertificateHelp(notAfter time.Time) string {
	return fmt.Sprintf("certificate expired at %s (offline longer than its lifetime, or installed by a version without renewal); "+
		"it cannot renew itself; re-run the install command from the web UI to re-enroll this host",
		notAfter.UTC().Format(time.RFC3339))
}

// loadActiveLeaf loads the active identity and parses its certificate.
func loadActiveLeaf(root string) (*Identity, *x509.Certificate, error) {
	id, err := LoadActiveIdentity(root)
	if err != nil {
		return nil, nil, err
	}
	leaf, err := parseCertPEM(id.CertPEM)
	if err != nil {
		return nil, nil, fmt.Errorf("agent: identity certificate: %w", err)
	}
	return id, leaf, nil
}

func parseCertPEM(b []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("not a CERTIFICATE PEM block")
	}
	return x509.ParseCertificate(block.Bytes)
}

// agentSANs returns the agent and project ids of the URI SANs
// platypus://agent/<id> and platypus://project/<id>.
func agentSANs(c *x509.Certificate) (agentID, projectID string) {
	for _, u := range c.URIs {
		if u.Scheme != "platypus" {
			continue
		}
		v, err := url.PathUnescape(strings.TrimPrefix(u.EscapedPath(), "/"))
		if err != nil {
			continue
		}
		switch u.Host {
		case "agent":
			agentID = v
		case "project":
			projectID = v
		}
	}
	return agentID, projectID
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (r *CertRenewer) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *CertRenewer) jitter(n time.Duration) time.Duration {
	if n <= 0 {
		return 0
	}
	rnd := r.Rand
	if rnd == nil {
		rnd = rand.Int64N
	}
	return time.Duration(rnd(int64(n)))
}

func (r *CertRenewer) wait(ctx context.Context, d time.Duration) error {
	if r.Wait != nil {
		return r.Wait(ctx, d)
	}
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
