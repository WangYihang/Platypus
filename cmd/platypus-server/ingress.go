package main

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
	raw, err := net.Listen("tcp", cfg.Listen)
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
	tlsCfg, customCert := buildIngressTLS(ctx, cfg, pkiSvc)
	// Mesh peers + the /api/v1/mesh/link handler re-verify the chain
	// against a live project-CA pool, so we accept client certs when
	// presented but don't force them on every connection. The agent
	// link no longer uses client certificates: agents authenticate
	// inside the link (Noise), so it works through TLS-terminating
	// proxies.
	tlsCfg.ClientAuth = tls.RequestClientCert
	return ingressListener{
		Listener:     tls.NewListener(raw, tlsCfg),
		installTLSCA: installTLSAnchor(ctx, tlsCfg, db, cfg),
		customCert:   customCert,
	}
}

// buildIngressTLS picks the server's own TLS certificate: cert.pem /
// key.pem under the data dir when present (an operator certificate,
// or the leaf a previous start persisted), else a leaf self-issued
// from the project CA, else a stand-alone self-signed one.
func buildIngressTLS(ctx context.Context, cfg *config.Options, pkiSvc *pki.Service) (*tls.Config, bool) {
	certPath, keyPath := cfg.CertPath(), cfg.KeyPath()
	wantHosts := certHostsForSAN(cfg)
	// SAN drift: if the operator changed --external-addr after the
	// previous run, the on-disk cert no longer covers the new host.
	// Drop the stale leaf so the auto-issue path below mints a fresh
	// one with the right SAN.
	if fileExists(certPath) && fileExists(keyPath) && !certCoversHosts(certPath, wantHosts) {
		log.L.Info("ingress_tls_cert_san_mismatch_reissue",
			"path", certPath,
			"want_hosts", wantHosts,
			"hint", "external-addr changed since last run; the auto-managed leaf will be re-issued",
		)
		_ = os.Remove(certPath)
		_ = os.Remove(keyPath)
	}
	customCert := fileExists(certPath) && fileExists(keyPath)
	certSource := ingress.CertSource{}
	switch {
	case customCert:
		certSource.CertFile = certPath
		certSource.KeyFile = keyPath
	default:
		issued, certPEM, keyPEM, err := issueIngressLeafFromProjectCA(ctx, pkiSvc, cfg)
		if err != nil {
			log.L.Warn("ingress_tls_autoissue_failed",
				"error", err.Error(),
				"hint", "falling back to stand-alone self-signed cert",
			)
			// The fallback persists its own PEM so it survives
			// restarts.
			certSource.PersistTo = ingress.PersistTarget{CertPath: certPath, KeyPath: keyPath}
			break
		}
		certSource.InMemoryCert = issued
		persistAutoIssuedLeaf(certPath, keyPath, certPEM, keyPEM)
	}
	tlsCfg, err := ingress.BuildTLSConfig(certSource, ingress.DefaultProtocols)
	if err != nil {
		log.Error("ingress: build tls config: %v", err)
		os.Exit(1)
	}
	logIngressCertFingerprint(tlsCfg)
	return tlsCfg, customCert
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
func installTLSAnchor(ctx context.Context, tlsCfg *tls.Config, db *storage.DB, cfg *config.Options) string {
	chain := servedChain(tlsCfg)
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
func servedChain(tlsCfg *tls.Config) []*x509.Certificate {
	if tlsCfg == nil || len(tlsCfg.Certificates) == 0 {
		return nil
	}
	var out []*x509.Certificate
	for _, der := range tlsCfg.Certificates[0].Certificate {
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
