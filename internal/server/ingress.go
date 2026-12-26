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
	"github.com/WangYihang/Platypus/internal/settings"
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
	// cert is the certificate in use, nil for plain HTTP.
	cert func() *tls.Certificate
}

// openIngress opens the public listener: TLS with the server's own
// certificate by default, or plain HTTP with --listen-plain for a
// trusted TLS-terminating proxy in front. Exits the process on a
// failure that leaves nothing to serve.
func openIngress(ctx context.Context, cfg *config.Options, pkiSvc *pki.Service, db *storage.DB, settingsReg *settings.Registry) ingressListener {
	raw, err := ingress.Listen(ctx, cfg.Listen)
	if err != nil {
		log.Error("ingress: listen %s: %v", cfg.Listen, err)
		os.Exit(1)
	}
	if cfg.ListenPlain {
		log.L.Warn("ingress_plain_http",
			"listen", cfg.Listen,
			"hint", "serving plain HTTP for a TLS-terminating proxy; agent links stay end-to-end encrypted, the Web UI and API rely on the proxy's TLS",
		)
		return ingressListener{Listener: raw}
	}
	cert := &ingressCert{cfg: cfg, pki: pkiSvc, addresses: settingsReg.Addresses}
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
	addressesChanged := make(chan struct{}, 1)
	settingsReg.OnChange(func(key string) {
		if key == settings.KeyServerAddresses {
			select {
			case addressesChanged <- struct{}{}:
			default:
			}
		}
	})
	go keepCert(ctx, "ingress", addressesChanged, cert.check)
	return ingressListener{
		Listener:     tls.NewListener(raw, cert.tlsConfig()),
		installTLSCA: anchor,
		customCert:   !autoIssued(served.Leaf),
		cert:         cert.cur.Load,
	}
}

// installTLSAnchor decides which CA the install command gives agents for HTTPS
// to the server's own listener: none if the system verifies the certificate,
// the project's CA if that issued it, else the last certificate of the chain.
//
// This is only about reaching the server. Its identity is the pinned link key,
// so a wrong CA can at worst fail the connection.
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

// projectCAIssuing returns the PEM of the --server-cert-project's CA when it verifies
// leaf, else "".
func projectCAIssuing(ctx context.Context, db *storage.DB, cfg *config.Options, leaf *x509.Certificate, opts x509.VerifyOptions) string {
	projectID := cfg.ServerCertProject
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
