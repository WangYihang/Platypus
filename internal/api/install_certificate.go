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

	mu     sync.Mutex // held while connecting, so that one check serves all
	addr   string
	at     time.Time
	status string
}

// of tells the status of the certificate at addr (HOST:PORT). The answer for the
// last address is kept for certCheckKeep.
func (c *certificateCheck) of(ctx context.Context, addr string) string {
	if c == nil || !c.known(ctx, addr) {
		return certUnknown
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.addr != addr || time.Since(c.at) > certCheckKeep {
		// Others use the answer too, so it does not end with this request.
		status := c.look(context.WithoutCancel(ctx), addr)
		c.addr, c.at, c.status = addr, time.Now(), status
	}
	return c.status
}

func (c *certificateCheck) look(ctx context.Context, addr string) string {
	ctx, cancel := context.WithTimeout(ctx, certCheckTimeout)
	defer cancel()
	d := tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.roots}}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		_ = conn.Close()
	}
	return certStatus(err)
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
// of the certificate turned off. It never does: the strict command now carries
// the server's CA, so it checks the server whatever its certificate, and the
// switch starts off for everybody. A person turns it on themselves for a
// certificate that is expired or for another name, or a proxy whose CA the
// server cannot get; the certificate status on the page says when that is
// needed.
func skipTLSVerify(status string) bool {
	_ = status
	return false
}
