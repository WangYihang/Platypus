package operations

import (
	"crypto/x509"
	"errors"
	"io"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/pki"
)

// Track remembers conn as the live link of this agent. It is closed when its
// certificate or another of the same key is revoked, the host is rejected or
// archived, or RecheckLinks finds the certificate expired. Call untrack when
// the link ends.
func (l *AgentLink) Track(conn io.Closer) (untrack func()) {
	if l.s.links == nil {
		return func() {}
	}
	cred := core.LinkCredential{AgentID: l.agent.AgentID, ProjectID: l.agent.ProjectID}
	if leaf, key, err := linkCert(l.cert); err == nil {
		cred.Serial, cred.Key, cred.NotAfter = leaf.SerialNumber.Int64(), key, leaf.NotAfter
	}
	return l.s.links.Track(cred, conn)
}

// certSerial is the serial of a DER certificate, 0 when it does not
// parse or does not fit (the verifier refused those).
func certSerial(der []byte) int64 {
	leaf, _, err := linkCert(der)
	if err != nil {
		return 0
	}
	return leaf.SerialNumber.Int64()
}

// linkCert parses the DER certificate of a link and returns its public key as
// issued_certs stores it. The serial fits an int64.
func linkCert(der []byte) (leaf *x509.Certificate, key string, err error) {
	leaf, err = x509.ParseCertificate(der)
	if err != nil {
		return nil, "", err
	}
	if !leaf.SerialNumber.IsInt64() {
		return nil, "", errors.New("certificate serial out of range")
	}
	key, err = pki.PublicKeyPEM(leaf.PublicKey)
	return leaf, key, err
}
