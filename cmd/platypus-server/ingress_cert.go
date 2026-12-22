package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"slices"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/ingress"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

const (
	// renewIngressBefore is how long before its end the server replaces
	// its own certificate, which lasts pki.ServerCertTTL (30 days).
	renewIngressBefore = 10 * 24 * time.Hour
	// ingressCertCheck is how often a running server looks at cert.pem
	// and key.pem, and at the end of its own certificate.
	ingressCertCheck = time.Minute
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
	problem string                 // the last one logged, so that each is logged once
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

// run keeps the certificate current until ctx ends.
func (c *ingressCert) run(ctx context.Context) {
	t := time.NewTicker(ingressCertCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.check(ctx)
		}
	}
}

// check takes over a pair that changed on disk, or renews the server's
// own. Whatever fails leaves the present certificate in use.
func (c *ingressCert) check(ctx context.Context) {
	cur := c.cur.Load()
	disk, err := c.onDisk()
	if err == nil && disk != nil && !bytes.Equal(disk.Certificate[0], cur.Certificate[0]) && c.good(disk.Leaf) {
		c.use(disk, "disk")
		return
	}
	if err == nil && autoIssued(cur.Leaf) && endsSoon(cur.Leaf) {
		err = c.renew(ctx)
	}
	c.report(err)
}

// report logs a problem once, until another one or none takes its place.
func (c *ingressCert) report(err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if msg != "" && msg != c.problem {
		log.L.Warn("ingress_tls_cert_not_updated", "error", msg, "hint", "the present certificate stays in use")
	}
	c.problem = msg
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
	c.problem = ""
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
	return !autoIssued(leaf) || c.namesHosts() && !endsSoon(leaf)
}

func (c *ingressCert) namesHosts() bool {
	return certCoversHosts(c.cfg.CertPath(), certHostsForSAN(c.cfg))
}

func endsSoon(leaf *x509.Certificate) bool {
	return time.Until(leaf.NotAfter) < renewIngressBefore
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
