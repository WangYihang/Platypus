package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/ingress"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// ingressCert is the certificate of the public listener. An operator's
// cert.pem / key.pem in the data directory is only ever read; the
// server's own pair is renewed, at a start and while it runs. Both keep
// the project CA, which is what installed agents trust.
type ingressCert struct {
	cfg *config.Options
	pki *pki.Service
	// addresses are those of the server that agents use, for the names.
	addresses func(context.Context) []string
	cur       atomic.Pointer[tls.Certificate]
	changed   func(*tls.Certificate) // called after a change while running
}

// load picks the certificate to start with: the pair on disk when it is
// an operator's or still good, else a new one from the project CA, else
// a stand-alone self-signed one.
func (c *ingressCert) load(ctx context.Context) error {
	disk, err := c.onDisk()
	if err != nil {
		return err
	}
	if disk != nil && c.good(ctx, disk.Leaf) {
		c.use(disk, "disk")
		return nil
	}
	issueErr := c.renew(ctx)
	if issueErr == nil {
		return nil
	}
	log.L.Warn("ingress_tls_autoissue_failed", "error", issueErr.Error())
	if disk != nil && c.namesHosts(ctx, disk.Leaf) && time.Now().Before(disk.Leaf.NotAfter) {
		c.use(disk, "disk")
		return nil
	}
	// The fallback persists its own PEM so it survives restarts.
	fallback, err := ingress.BuildTLSConfig(ingress.CertSource{
		PersistTo: ingress.PersistTarget{CertPath: c.cfg.CertPath(), KeyPath: c.cfg.KeyPath()},
	}, ingress.DefaultProtocols)
	if err != nil {
		return err
	}
	c.use(&fallback.Certificates[0], "self-signed")
	return nil
}

// check takes over a pair that changed on disk, or renews the server's
// own. Whatever fails leaves the present certificate in use.
func (c *ingressCert) check(ctx context.Context) error {
	cur := c.cur.Load()
	disk, err := c.onDisk()
	if err == nil && disk != nil && !bytes.Equal(disk.Certificate[0], cur.Certificate[0]) && c.good(ctx, disk.Leaf) {
		c.use(disk, "disk")
		return nil
	}
	// A stand-alone certificate names no host, and is what agents may trust.
	unnamed := cur.Leaf.Subject.CommonName == ingressCertName && !c.namesHosts(ctx, cur.Leaf)
	if err == nil && (unnamed || autoIssued(cur.Leaf) && endsSoon(cur.Leaf, time.Now())) {
		return c.renew(ctx)
	}
	return err
}

// onDisk loads the pair in the data directory: nil when there is none,
// or when it is a broken one of the server's own.
func (c *ingressCert) onDisk() (*tls.Certificate, error) {
	certPath, keyPath := c.cfg.CertPath(), c.cfg.KeyPath()
	if !fileExists(certPath) || !fileExists(keyPath) {
		return nil, nil
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		if leaf := readLeaf(certPath); leaf != nil && autoIssued(leaf) {
			return nil, nil
		}
		return nil, fmt.Errorf("load cert %q / key %q: %w", certPath, keyPath, err)
	}
	return &pair, nil
}

// renew issues a certificate from the project CA and writes it over the
// server's own pair.
func (c *ingressCert) renew(ctx context.Context) error {
	pair, certPEM, keyPEM, err := issueIngressLeafFromProjectCA(ctx, c.pki, c.cfg, c.hosts(ctx))
	if err != nil {
		return err
	}
	persistAutoIssuedLeaf(c.cfg.CertPath(), c.cfg.KeyPath(), certPEM, keyPEM)
	c.use(pair, "project CA")
	return nil
}

func (c *ingressCert) use(cert *tls.Certificate, source string) {
	if c.cur.Swap(cert) != nil && c.changed != nil {
		c.changed(cert)
	}
	logIngressCertFingerprint(cert, source)
	host, leaf := hostOf(c.cfg.ExternalAddr), cert.Leaf
	if autoIssued(leaf) {
		return
	}
	if host != "" && leaf.VerifyHostname(host) != nil {
		log.L.Warn("ingress_tls_cert_name_mismatch", "external_addr", c.cfg.ExternalAddr, "dns_names", leaf.DNSNames,
			"hint", "clients that verify the certificate will refuse the connection")
	}
	if time.Now().After(leaf.NotAfter) {
		log.L.Warn("ingress_tls_cert_expired", "valid_until", leaf.NotAfter.UTC().Format(time.RFC3339))
	}
}

// good tells whether to serve the pair on disk: an operator's always,
// the server's own while it names the hosts and does not end soon.
func (c *ingressCert) good(ctx context.Context, leaf *x509.Certificate) bool {
	return !autoIssued(leaf) || c.namesHosts(ctx, leaf) && !endsSoon(leaf, time.Now())
}

func (c *ingressCert) namesHosts(ctx context.Context, leaf *x509.Certificate) bool {
	return certCoversHosts(leaf, c.hosts(ctx))
}

// hosts are the names that the server's own certificate has to have.
func (c *ingressCert) hosts(ctx context.Context) []string {
	if c.addresses == nil {
		return certHostsForSAN(c.cfg.ExternalAddr)
	}
	return certHostsForSAN(c.cfg.ExternalAddr, c.addresses(ctx)...)
}

// tlsConfig is the listener's configuration, which follows cur.
func (c *ingressCert) tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		NextProtos: ingress.DefaultProtocols,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return c.cur.Load(), nil
		},
	}
}

// ingressCertName is the common name that pki.Service.IssueServerCert gives.
const ingressCertName = "platypus-ingress"

// autoIssued tells a certificate the server made itself, from the
// project CA or as the stand-alone fallback, from an operator's.
func autoIssued(leaf *x509.Certificate) bool {
	return leaf.Subject.CommonName == ingressCertName ||
		// internal/utils/crypto.Generate, which names no host.
		slices.Equal(leaf.Subject.Organization, []string{"Acme Co"}) && slices.Equal(leaf.DNSNames, []string{""})
}

// certProject is the project whose CA the server's own certificate comes from,
// "" when it has none: behind a proxy, or with an operator's certificate.
// Agents trust that CA, so the project has to stay.
func certProject(cfg *config.Options) string {
	if leaf := readLeaf(cfg.CertPath()); cfg.ListenPlain || leaf != nil && !autoIssued(leaf) {
		return ""
	}
	return cmp.Or(cfg.ServerCertProject, storage.DefaultProjectID)
}

// readLeaf parses the first certificate of a PEM file, nil on any error.
func readLeaf(path string) *x509.Certificate {
	b, err := os.ReadFile(path) //nolint:gosec // G304: operator-given data dir
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	return leaf
}

// issueIngressLeafFromProjectCA issues the server's TLS certificate from the
// project's CA, for hosts. The install command gives
// agents that CA for HTTPS. On an error, as without a KEK, the caller falls
// back to a self-signed one.
func issueIngressLeafFromProjectCA(ctx context.Context, pkiSvc *pki.Service, cfg *config.Options, hosts []string) (*tls.Certificate, string, string, error) {
	projectID := cfg.ServerCertProject
	if projectID == "" {
		projectID = storage.DefaultProjectID
	}
	// EnsureCA first so the private bits exist before the IssueServerCert
	// path tries to unseal them. createdBy is the seeded system user.
	if _, err := pkiSvc.EnsureCA(ctx, projectID, storage.SystemUserID); err != nil {
		return nil, "", "", fmt.Errorf("ensure project CA: %w", err)
	}
	if len(hosts) == 0 {
		return nil, "", "", errors.New("--external-addr is empty")
	}
	res, err := pkiSvc.IssueServerCert(ctx, projectID, hosts, storage.SystemUserID)
	if err != nil {
		return nil, "", "", err
	}
	leaf, err := tls.X509KeyPair([]byte(res.CertPEM), []byte(res.KeyPEM))
	if err != nil {
		return nil, "", "", fmt.Errorf("parse self-issued leaf: %w", err)
	}
	return &leaf, res.CertPEM, res.KeyPEM, nil
}

// certHostsForSAN returns the host of external, the names of loopback, so that
// https://localhost works too, and the hosts of more. Empty without external.
func certHostsForSAN(external string, more ...string) []string {
	if external == "" {
		return nil
	}
	hosts := []string{hostOf(external)}
	for _, h := range append([]string{"localhost", "127.0.0.1", "::1"}, more...) {
		if h = hostOf(h); !slices.ContainsFunc(hosts, func(have string) bool { return strings.EqualFold(have, h) }) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// certCoversHosts reports whether leaf names every host of wants.
func certCoversHosts(leaf *x509.Certificate, wants []string) bool {
	return !slices.ContainsFunc(wants, func(w string) bool {
		if ip := net.ParseIP(w); ip != nil {
			return !slices.ContainsFunc(leaf.IPAddresses, ip.Equal)
		}
		return !slices.ContainsFunc(leaf.DNSNames, func(have string) bool { return strings.EqualFold(have, w) })
	})
}

// persistAutoIssuedLeaf writes the freshly-minted leaf to disk so the
// next startup reuses it, each file replaced as a whole and the key
// first. Best-effort: if the data dir is read-only we log and carry on
// with the in-memory copy. A pair that does not match, after a crash in
// between, is replaced by the next start.
func persistAutoIssuedLeaf(certPath, keyPath, certPEM, keyPEM string) {
	for _, f := range []struct {
		path, body string
		mode       os.FileMode
	}{{keyPath, keyPEM, 0o600}, {certPath, certPEM, 0o644}} { // the cert is public
		tmp := f.path + ".tmp"
		err := os.WriteFile(tmp, []byte(f.body), f.mode)
		if err == nil {
			err = os.Rename(tmp, f.path)
		}
		if err != nil {
			_ = os.Remove(tmp)
			log.L.Warn("ingress_tls_persist_failed", "path", f.path, "error", err.Error())
			return
		}
	}
	log.L.Info("ingress_tls_cert_persisted",
		"cert_path", certPath, "key_path", keyPath)
}

// logIngressCertFingerprint emits a one-line SHA-256 fingerprint of
// the active leaf so operators can cross-check it against the
// "thumbprint" their browser shows on the cert warning page.
func logIngressCertFingerprint(leaf *tls.Certificate, source string) {
	sum := sha256.Sum256(leaf.Certificate[0])
	parsed, _ := x509.ParseCertificate(leaf.Certificate[0])
	fields := []any{
		"sha256", fmt.Sprintf("%X", sum), "source", source,
	}
	if parsed != nil {
		fields = append(fields,
			"valid_from", parsed.NotBefore.UTC().Format(time.RFC3339),
			"valid_until", parsed.NotAfter.UTC().Format(time.RFC3339),
			"dns_names", parsed.DNSNames,
		)
	}
	log.L.Info("ingress_tls_cert_fingerprint", fields...)
}

// fileExists is a tiny test seam that returns true when path exists
// and is readable as a regular file. Used by the cert.pem / key.pem
// file-convention probes during startup.
func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}
