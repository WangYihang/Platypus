package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
)

// GenerateCSR returns a new Ed25519 key and its certificate request, for
// EnrollRequest.csr_pem. The subject is empty: the server ignores it and takes
// the agent's id from the PAT. Keep the key with the certificate.
func GenerateCSR() ([]byte, ed25519.PrivateKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("agent: ed25519 keygen: %w", err)
	}

	// An empty template is the intended usage: x509 fills in the
	// signature algorithm from the key type and everything else is
	// overwritten by the CA anyway.
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, priv)
	if err != nil {
		return nil, nil, fmt.Errorf("agent: build CSR: %w", err)
	}
	csrPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
	return csrPEM, priv, nil
}
