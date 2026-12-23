package server

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/mesh"
)

const (
	// certCheckEvery is how often a running server looks at its own
	// certificates (the ingress one and the mesh one).
	certCheckEvery = time.Minute
	// certRenewBefore is how long before their end it renews them; they
	// last pki.ServerCertTTL (30 days).
	certRenewBefore = 10 * 24 * time.Hour
)

func endsSoon(leaf *x509.Certificate, now time.Time) bool {
	return leaf.NotAfter.Sub(now) < certRenewBefore
}

// keepCert runs check every certCheckEvery until ctx ends. A failed check
// leaves the present certificate in use; each problem is logged once,
// until another one or none takes its place.
func keepCert(ctx context.Context, name string, check func(context.Context) error) {
	t := time.NewTicker(certCheckEvery)
	defer t.Stop()
	problem := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		err := check(ctx)
		if err == nil {
			problem = ""
		} else if msg := err.Error(); msg != problem {
			problem = msg
			log.L.Warn("server_cert_not_updated", "certificate", name, "error", msg,
				"hint", "the present certificate stays in use")
		}
	}
}

// renewMeshCert gives node a new certificate from issue, for the same key
// and node id, when the one it has ends soon.
func renewMeshCert(ctx context.Context, node *mesh.Node, now time.Time, issue func(context.Context) (certPEM string, err error)) error {
	block, _ := pem.Decode(node.CertPEM())
	if block == nil {
		return errors.New("mesh: no certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !endsSoon(leaf, now) {
		return err
	}
	certPEM, err := issue(ctx)
	if err != nil {
		return err
	}
	if err := node.SetCertificate([]byte(certPEM)); err != nil {
		return err
	}
	log.L.Info("mesh_cert_renewed", "node_id", node.NodeID())
	return nil
}
