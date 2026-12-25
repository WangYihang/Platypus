package server

import (
	"context"
	"crypto/x509"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	// certCheckEvery is how often a running server looks at its own
	// certificate.
	certCheckEvery = time.Minute
	// certRenewBefore is how long before its end it renews it; it
	// lasts pki.ServerCertTTL (30 days).
	certRenewBefore = 10 * 24 * time.Hour
)

func endsSoon(leaf *x509.Certificate, now time.Time) bool {
	return leaf.NotAfter.Sub(now) < certRenewBefore
}

// keepCert runs check every certCheckEvery, and at once after now, until ctx ends. A failed check
// leaves the present certificate in use; each problem is logged once,
// until another one or none takes its place.
func keepCert(ctx context.Context, name string, now <-chan struct{}, check func(context.Context) error) {
	t := time.NewTicker(certCheckEvery)
	defer t.Stop()
	problem := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-now:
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
