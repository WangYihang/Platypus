package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"sync"
	"time"
)

// What a new host will make of the certificate at the address in its install
// command.
const (
	certTrusted   = "trusted"
	certUntrusted = "untrusted" // self-signed, a private CA, or an incomplete chain
	certWrongName = "wrong_name"
	certExpired   = "expired" // or not valid yet
	certUnknown   = "unknown" // no certificate was seen, or no address of the server
	// certCarriedCA: the certificate at the address is the server's own, so
	// the command carries the server's CA and a new host trusts the server
	// through it — whatever the system's public roots make of it.
	certCarriedCA = "carried_ca"
)

const (
	certCheckTimeout = 3 * time.Second
	certCheckKeep    = time.Minute
)

// certificateCheck connects to an address of the server as a new host would.
// The listener's own certificate does not tell: a proxy or a tunnel in front
// may end TLS with another one.
type certificateCheck struct {
	roots *x509.CertPool // nil: the system's
	// known tells the server's own addresses, with the port. The one in a
	// request can be any port of the server's network, so no other is tried.
	known func(ctx context.Context, addr string) bool
	// ownCA gives the server's own CA (PEM), "" for a public certificate. Read
	// each time, because the trust is set after the handler is built. nil: none.
	ownCA func() string

	mu     sync.Mutex // held while connecting, so that one check serves all
	addr   string
	at     time.Time
	status string
	carry  bool // the certificate at addr chains to the server's own CA
}

// ensure refreshes the cached status and carry for addr, keeping the last
// answer for certCheckKeep so one check serves every request.
func (c *certificateCheck) ensure(ctx context.Context, addr string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.addr != addr || time.Since(c.at) > certCheckKeep {
		// Others use the answer too, so it does not end with this request.
		status, carry := c.look(context.WithoutCancel(ctx), addr)
		c.addr, c.at, c.status, c.carry = addr, time.Now(), status, carry
	}
	return c.status, c.carry
}

// of tells the status of the certificate at addr (HOST:PORT).
func (c *certificateCheck) of(ctx context.Context, addr string) string {
	if c == nil || !c.known(ctx, addr) {
		return certUnknown
	}
	status, _ := c.ensure(ctx, addr)
	return status
}

// carriedCA returns the server's own CA (PEM) when the command should carry it
// — only when the certificate at addr actually chains to it, so a public
// certificate, a proxy's certificate, or a plaintext listener carries nothing
// (and the command then leans on the system's roots). "" for none.
func (c *certificateCheck) carriedCA(ctx context.Context, addr string) string {
	if c == nil || c.ownCA == nil || !c.known(ctx, addr) {
		return ""
	}
	if _, carry := c.ensure(ctx, addr); carry {
		return c.ownCA()
	}
	return ""
}

// look dials addr and reports what a new host makes of its certificate against
// the system's roots, and whether it chains to the server's own CA.
func (c *certificateCheck) look(ctx context.Context, addr string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, certCheckTimeout)
	defer cancel()
	sysErr := c.dial(ctx, addr, c.roots)
	status := certStatus(sysErr)
	if c.ownCA != nil {
		if pem := c.ownCA(); pem != "" {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM([]byte(pem)) && c.dial(ctx, addr, pool) == nil {
				// The certificate is the server's own: carrying the CA is
				// what a new host should trust it by, so say so whatever the
				// public roots think.
				return certCarriedCA, true
			}
			// No certificate was seen at all — the server cannot reach its own
			// address to look (loopback, a firewall), as against seeing a
			// certificate it cannot vouch for (a public proxy, an impostor).
			// A new host can reach the address, so carry the CA: if the address
			// is in fact the server's own, the host trusts it; the status stays
			// unknown and the page warns that a public-certificate proxy in
			// front would make the download fail, so skipping the check is not
			// the first thing to reach for.
			if !sawCertificate(sysErr) {
				return certUnknown, true
			}
		}
	}
	return status, false
}

// sawCertificate reports whether the dial reached TLS and the server presented
// a certificate (accepted, or rejected on verification) — as against failing to
// connect at all, where no certificate was seen.
func sawCertificate(err error) bool {
	if err == nil {
		return true
	}
	var seen *tls.CertificateVerificationError
	return errors.As(err, &seen)
}

// dial opens a TLS connection to addr, verifying against roots (nil: system's),
// and returns the verification error, nil when the certificate is accepted.
func (c *certificateCheck) dial(ctx context.Context, addr string, roots *x509.CertPool) error {
	d := tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		_ = conn.Close()
	}
	return err
}

func certStatus(err error) string {
	var (
		seen    *tls.CertificateVerificationError
		name    x509.HostnameError
		invalid x509.CertificateInvalidError
		noRoots x509.SystemRootsError
	)
	switch {
	case err == nil:
		return certTrusted
	case !errors.As(err, &seen), errors.As(err, &noRoots):
		return certUnknown
	case errors.As(err, &name):
		return certWrongName
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return certExpired
	default:
		return certUntrusted
	}
}

// skipTLSVerify tells whether an install command should start with the check
// of the certificate turned off. It never does: the command checks the server,
// against the server's own CA when the certificate is the server's own
// (certCarriedCA) and against the system's public roots otherwise, so the
// switch starts off for everybody. A person turns it on themselves for a
// certificate that is expired or for another name, or a proxy whose CA the
// server does not have; the certificate status on the page says when that is
// needed.
func skipTLSVerify(status string) bool {
	_ = status
	return false
}
