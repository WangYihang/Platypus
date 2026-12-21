package operations

import (
	"crypto/x509"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
)

// Track remembers that conn is this agent's live link, let in with the
// certificate accept_agent_link was given, so revoking the certificate
// (or any other of its key), rejecting or archiving the host, or the
// periodic re-check (RecheckLinks, which also ends it once that
// certificate expires) ends it. Call the returned func when the link
// ends.
func (l *AgentLink) Track(conn io.Closer) (untrack func()) {
	if l.s.links == nil {
		return func() {}
	}
	serial, notAfter := certSerialExpiry(l.cert)
	return l.s.links.Track(core.LinkCredential{
		AgentID: l.agent.AgentID, ProjectID: l.agent.ProjectID, Serial: serial, NotAfter: notAfter,
	}, conn)
}

// certSerial is the serial of a DER certificate, 0 when it does not
// parse or does not fit (the verifier refused those).
func certSerial(der []byte) int64 {
	serial, _ := certSerialExpiry(der)
	return serial
}

// certSerialExpiry is the serial and NotAfter of a DER certificate,
// 0 and the zero time when it does not parse or its serial does not
// fit (the verifier refused those).
func certSerialExpiry(der []byte) (int64, time.Time) {
	leaf, err := x509.ParseCertificate(der)
	if err != nil || !leaf.SerialNumber.IsInt64() {
		return 0, time.Time{}
	}
	return leaf.SerialNumber.Int64(), leaf.NotAfter
}
