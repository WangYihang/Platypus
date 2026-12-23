package main

import (
	"bytes"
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
	cfg     *config.Options
	pki     *pki.Service
	cur     atomic.Pointer[tls.Certificate]
	changed func(*tls.Certificate) // called after a change while running
}

// load picks the certificate to start with: the pair on disk when it is
// an operator's or still good, else a new one from the project CA, else
// a stand-alone self-signed one.
func (c *ingressCert) load(ctx context.Context) error {
	disk, err := c.onDisk()
	if err != nil {
		return err
	}
	if disk != nil && c.good(disk.Leaf) {
		c.use(disk, "disk")
		return nil
	}
	issueErr := c.renew(ctx)
	if issueErr == nil {
		return nil
	}
	log.L.Warn("ingress_tls_autoissue_failed", "error", issueErr.Error())
	if disk != nil && c.namesHosts() && time.Now().Before(disk.Leaf.NotAfter) {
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
	if err == nil && disk != nil && !bytes.Equal(disk.Certificate[0], cur.Certificate[0]) && c.good(disk.Leaf) {
		c.use(disk, "disk")
		return nil
	}
	if err == nil && autoIssued(cur.Leaf) && endsSoon(cur.Leaf, time.Now()) {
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
	pair, certPEM, keyPEM, err := issueIngressLeafFromProjectCA(ctx, c.pki, c.cfg)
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
func (c *ingressCert) good(leaf *x509.Certificate) bool {
	return !autoIssued(leaf) || c.namesHosts() && !endsSoon(leaf, time.Now())
}

func (c *ingressCert) namesHosts() bool {
	return certCoversHosts(c.cfg.CertPath(), certHostsForSAN(c.cfg))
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

// autoIssued tells a certificate the server made itself, from the
// project CA or as the stand-alone fallback, from an operator's.
func autoIssued(leaf *x509.Certificate) bool {
	return leaf.Subject.CommonName == "platypus-ingress" ||
		// internal/utils/crypto.Generate, which names no host.
		slices.Equal(leaf.Subject.Organization, []string{"Acme Co"}) && slices.Equal(leaf.DNSNames, []string{""})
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

// tryStartServerMesh self-issues a cert-bound mesh identity for the
// server against the configured project CA and starts the mesh
// node. Any step failure is logged and returns nil — mesh is
// optional; we never abort server startup over it.
//
// issueIngressLeafFromProjectCA self-issues a server TLS leaf from
// the project CA. Agents do not need to trust it for identity (the
// link authenticates the server by its pinned Noise key); install
// scripts hand it to agents as the extra CA for the HTTPS hop. Returns
// nil, err if the project CA isn't available yet (e.g. KEK
// misconfigured) — the caller logs the error and falls back to the
// stand-alone self-signed leaf. Hosts for the SAN come from
// cfg.ExternalAddr (split off the port).
func issueIngressLeafFromProjectCA(ctx context.Context, pkiSvc *pki.Service, cfg *config.Options) (*tls.Certificate, string, string, error) {
	projectID := cfg.MeshProjectID
	if projectID == "" {
		projectID = storage.DefaultProjectID
	}
	// EnsureCA first so the private bits exist before the IssueServerCert
	// path tries to unseal them. createdBy is the seeded system user.
	if _, err := pkiSvc.EnsureCA(ctx, projectID, storage.SystemUserID); err != nil {
		return nil, "", "", fmt.Errorf("ensure project CA: %w", err)
	}
	hosts := certHostsForSAN(cfg)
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

// certHostsForSAN returns the SAN list the auto-issued ingress leaf
// should cover: cfg.ExternalAddr's host plus the loopback names so the
// `curl https://localhost:9443/...` bootstrap path and the `curl
// https://127.0.0.1:.../api/v1/install/...` path verify against the
// same leaf without the operator having to line up hostnames with
// public_addr. Returns an empty slice when ExternalAddr is unset.
func certHostsForSAN(cfg *config.Options) []string {
	addr := cfg.ExternalAddr
	if addr == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr // no port — treat the whole string as the hostname
	}
	hosts := []string{host}
	for _, extra := range []string{"localhost", "127.0.0.1", "::1"} {
		if extra != host {
			hosts = append(hosts, extra)
		}
	}
	return hosts
}

// certCoversHosts returns true iff the leaf cert at certPath covers
// every host in `wants` via DNSNames or IPAddresses. Any read / parse
// failure also returns false so the caller re-issues — better to mint
// a fresh cert than to keep serving an unparseable one.
func certCoversHosts(certPath string, wants []string) bool {
	if len(wants) == 0 {
		return true
	}
	pemBytes, err := os.ReadFile(certPath)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return false
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	have := make(map[string]struct{}, len(leaf.DNSNames)+len(leaf.IPAddresses))
	for _, d := range leaf.DNSNames {
		have[strings.ToLower(d)] = struct{}{}
	}
	for _, ip := range leaf.IPAddresses {
		have[ip.String()] = struct{}{}
	}
	for _, w := range wants {
		key := strings.ToLower(w)
		if _, ok := have[key]; ok {
			continue
		}
		// IP literals are stored canonicalised on the cert side
		// (`net.IP.String()`); compare again that way to catch
		// "::1" vs "0:0:0:0:0:0:0:1" style differences.
		if ip := net.ParseIP(w); ip != nil {
			if _, ok := have[ip.String()]; ok {
				continue
			}
		}
		return false
	}
	return true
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
