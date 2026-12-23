package agent

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
)

// ALPNAgent is the ALPN value the agent advertises on its outbound
// HTTPS connections. WebSocket over h2 needs extended CONNECT (which
// coder/websocket doesn't implement), so we pin http/1.1.
const ALPNAgent = "http/1.1"

// ErrTLSCANoCerts is returned when an extra outer-TLS CA bundle holds
// no parseable CERTIFICATE block.
var ErrTLSCANoCerts = errors.New("agent: TLS CA bundle holds no valid CERTIFICATE block")

// OuterTLSConfig returns the TLS configuration of the HTTPS hop to the server,
// which may end at any proxy: the system roots, plus extraCAPEM for a private
// CA. It is the pinned Noise key inside that tells who the server is.
func OuterTLSConfig(extraCAPEM []byte) (*tls.Config, error) {
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{ALPNAgent},
	}
	if len(extraCAPEM) == 0 {
		return cfg, nil // nil RootCAs = system roots
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !appendCerts(pool, extraCAPEM) {
		return nil, ErrTLSCANoCerts
	}
	cfg.RootCAs = pool
	return cfg, nil
}

// appendCerts adds every parseable CERTIFICATE block in pemBytes to
// pool and reports whether at least one was added.
func appendCerts(pool *x509.CertPool, pemBytes []byte) bool {
	added := false
	for rest := pemBytes; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return added
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		pool.AddCert(cert)
		added = true
	}
}

// ResolveTLSCA picks the extra outer-TLS CA to use: the explicitly
// configured bundle when there is one, otherwise the one the active
// enrollment under root persisted at install time.
func ResolveTLSCA(root string, explicit []byte) []byte {
	if len(explicit) > 0 {
		return explicit
	}
	if id, err := LoadActiveIdentity(root); err == nil {
		return id.TLSCAPEM
	}
	return nil
}
