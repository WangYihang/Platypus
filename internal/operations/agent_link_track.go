package operations

import (
	"crypto/x509"
	"io"

	"github.com/WangYihang/Platypus/internal/core"
)

// Track remembers that conn is this agent's live link, let in with the
// certificate accept_agent_link was given, so revoking the certificate
// (or any other of its key), rejecting or archiving the host, or the
// periodic re-check (RecheckLinks) ends it. Call the returned func
// when the link ends.
func (l *AgentLink) Track(conn io.Closer) (untrack func()) {
	if l.s.links == nil {
		return func() {}
	}
	return l.s.links.Track(core.LinkCredential{
		AgentID: l.agent.AgentID, ProjectID: l.agent.ProjectID, Serial: certSerial(l.cert),
	}, conn)
}

// certSerial is the serial of a DER certificate, 0 when it does not
// parse or does not fit (the verifier refused those).
func certSerial(der []byte) int64 {
	leaf, err := x509.ParseCertificate(der)
	if err != nil || !leaf.SerialNumber.IsInt64() {
		return 0
	}
	return leaf.SerialNumber.Int64()
}
