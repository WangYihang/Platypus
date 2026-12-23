package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"

	"github.com/WangYihang/Platypus/internal/ingress"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// ingressListener is the public listener plus what install commands
// need to know about its TLS.
type ingressListener struct {
	net.Listener
	// installTLSCA is the extra trust anchor (PEM) agents need for the
	// outer HTTPS hop to this listener, or "" when the system roots
	// suffice (a public certificate, or plain HTTP behind a proxy).
	installTLSCA string
	customCert   bool
}

// openIngress opens the public listener: TLS with the server's own
// certificate by default, or plain HTTP with --listen-plain for a
// trusted TLS-terminating proxy in front. Exits the process on a
// failure that leaves nothing to serve.
func openIngress(ctx context.Context, cfg *config.Options, pkiSvc *pki.Service, db *storage.DB) ingressListener {
	raw, err := ingress.Listen(ctx, cfg.Listen)
	if err != nil {
		log.Error("ingress: listen %s: %v", cfg.Listen, err)
		os.Exit(1)
	}
	if cfg.ListenPlain {
		log.L.Warn("ingress_plain_http",
			"listen", cfg.Listen,
			"hint", "serving plain HTTP for a TLS-terminating proxy; agent links stay end-to-end encrypted, the Web UI and API rely on the proxy's TLS; mesh links to the server are unavailable",
		)
		return ingressListener{Listener: raw}
	}
	cert := &ingressCert{cfg: cfg, pki: pkiSvc}
	if err := cert.load(ctx); err != nil {
		log.Error("ingress: %v", err)
		os.Exit(1)
	}
	served := cert.cur.Load()
	anchor := installTLSAnchor(ctx, served, db, cfg)
	cert.changed = func(now *tls.Certificate) {
		if installTLSAnchor(ctx, now, db, cfg) != anchor {
			log.L.Warn("ingress_tls_trust_changed",
				"hint", "restart the server so that new install commands name the CA of the new certificate")
		}
	}
	go keepCert(ctx, "ingress", cert.check)
	return ingressListener{
		Listener:     tls.NewListener(raw, askMeshPeers(cert.tlsConfig())),
		installTLSCA: anchor,
		customCert:   !autoIssued(served.Leaf),
	}
}

// askMeshPeers asks mesh peers for their certificate, which the
// /api/v1/mesh/link handler checks against the live project CA, and nobody
// else: Safari then asks its user to pick a certificate, and WebKit on
// Linux waits forever. A peer dials a WebSocket with net/http, which names
// no protocol (ALPN) for that; a browser always does. The agent link needs
// no client certificate: agents authenticate inside it (Noise).
func askMeshPeers(cfg *tls.Config) *tls.Config {
	peers := cfg.Clone()
	peers.ClientAuth = tls.RequestClientCert
	cfg.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if len(hello.SupportedProtos) == 0 {
			return peers, nil
		}
		return nil, nil
	}
	return cfg
}

// installTLSAnchor decides which trust anchor install commands hand
// agents for the outer HTTPS hop to the server's own TLS listener:
//
//   - none, when the system roots already verify the certificate;
//   - the project CA, when it issued the certificate (the default
//     auto-issued leaf);
//   - otherwise the top certificate of the served chain (for a
//     self-signed leaf, the leaf itself).
//
// This only concerns reaching the server: its identity is the pinned
// link key, so a wrong anchor can at worst fail the connection.
func installTLSAnchor(ctx context.Context, cert *tls.Certificate, db *storage.DB, cfg *config.Options) string {
	chain := servedChain(cert)
	if len(chain) == 0 {
		return ""
	}
	opts := x509.VerifyOptions{DNSName: hostOf(cfg.ExternalAddr), Intermediates: x509.NewCertPool()}
	for _, c := range chain[1:] {
		opts.Intermediates.AddCert(c)
	}
	if _, err := chain[0].Verify(opts); err == nil {
		return ""
	}
	if caPEM := projectCAIssuing(ctx, db, cfg, chain[0], opts); caPEM != "" {
		return caPEM
	}
	top := chain[len(chain)-1]
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: top.Raw}))
}

// projectCAIssuing returns the mesh project's CA PEM when it verifies
// leaf, else "".
func projectCAIssuing(ctx context.Context, db *storage.DB, cfg *config.Options, leaf *x509.Certificate, opts x509.VerifyOptions) string {
	projectID := cfg.MeshProjectID
	if projectID == "" {
		projectID = storage.DefaultProjectID
	}
	ca, err := db.ProjectCA().Get(ctx, projectID)
	if err != nil {
		return ""
	}
	opts.Roots = x509.NewCertPool()
	if !opts.Roots.AppendCertsFromPEM([]byte(ca.CertPEM)) {
		return ""
	}
	if _, err := leaf.Verify(opts); err != nil {
		return ""
	}
	return ca.CertPEM
}

// servedChain parses the certificate chain the listener presents.
func servedChain(cert *tls.Certificate) []*x509.Certificate {
	var out []*x509.Certificate
	for _, der := range cert.Certificate {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil
		}
		out = append(out, c)
	}
	return out
}

// hostOf strips the port from a host:port string.
func hostOf(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}
