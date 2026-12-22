package operations

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Agent certificate renewal over the link (STREAM_TYPE_CERT_RENEW). The
// agent asks on its live link, which proved its key and certificate;
// renew_agent_cert re-applies the admission rules from the database
// and signs a new certificate for the same key. The old certificate
// is not revoked: it expires on its own, and revoking either revokes
// both (storage.IssuedCertRepo.RevokeKey).
//
// Strict mode: only a certificate that is still valid renews. An agent
// whose certificate expired cannot connect, so it never gets here; it
// must be enrolled again.

// Reject codes of a CertRenewResponse.
const (
	// RenewUnsupported: the server has no renewal (an older build
	// answers StreamReject with it). The agent stops asking on this
	// link.
	RenewUnsupported = "unsupported_type"
	// RenewTooEarly: more than half of the certificate's lifetime
	// remains.
	RenewTooEarly = "too_early"
	// RenewRefused: the certificate or its host may not be renewed
	// (revoked, unknown, another agent's, expired; host rejected,
	// pending or archived).
	RenewRefused = "refused"
	// RenewUnavailable: the server could not sign one now (no PKI, a
	// database or CA failure).
	RenewUnavailable = "unavailable"
)

// errRenewTooEarly marks a renewal asked for too early.
var errRenewTooEarly = errors.New("certificate renewal too early")

// RenewAgentCertRequest is an agent asking, on its live link, for a
// new certificate for the key it proved.
type RenewAgentCertRequest struct {
	Project string
	AgentID string
	// Cert is the DER certificate the link was let in with.
	Cert []byte
}

func (r *RenewAgentCertRequest) scope() Scope {
	return Scope{Project: r.Project, OwnAgent: r.AgentID}
}

// RenewedCert is the agent's new certificate.
type RenewedCert struct {
	Cert *pki.IssueResult
}

func (s *Service) registerCertRenew() {
	s.RenewAgentCert = define(s, Spec{
		Name: "renew_agent_cert", Action: authz.AgentLink, SideEffect: Additive,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "cert.renew"},
	}, s.renewAgentCert)
}

// renewAgentCert issues the agent a new certificate for the key of
// the one it holds. The link certificate proves the agent and its key;
// the renewal extends the newest unrevoked certificate of that key
// (the link may predate earlier renewals), once at least half of that
// one's lifetime has passed and while it is still valid. So each
// certificate renews once: a request while the newest one is not due
// is too early, whatever certificate the link was let in with.
func (s *Service) renewAgentCert(ctx context.Context, c *Call, req *RenewAgentCertRequest) (*RenewedCert, error) {
	leaf, err := x509.ParseCertificate(req.Cert)
	if err != nil || !leaf.SerialNumber.IsInt64() {
		return nil, Errorf(apierror.CodeInvalidArgument, "unreadable link certificate")
	}
	serial := leaf.SerialNumber.Int64()
	target := req.Project + "/" + strconv.FormatInt(serial, 10)
	c.setTarget("issued_cert", target, target)
	svc, err := s.needPKI()
	if err != nil {
		return nil, err
	}
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, Errorf(apierror.CodeInvalidArgument, "link certificate key is %T, want Ed25519", leaf.PublicKey)
	}
	basis, err := s.renewable(ctx, c, req, serial)
	if err != nil {
		return nil, err
	}
	now := s.now()
	notBefore, notAfter := validity(basis)
	if !now.Before(notAfter) {
		return nil, Errorf(apierror.CodeForbidden, "certificate expired at %s", notAfter.UTC().Format(time.RFC3339))
	}
	if left, lifetime := notAfter.Sub(now), notAfter.Sub(notBefore); left > lifetime/2 {
		c.skipAudit()
		return nil, &Error{Kind: apierror.CodeConflict, Err: errRenewTooEarly,
			Msg: fmt.Sprintf("certificate valid until %s; renew after %s", notAfter.UTC().Format(time.RFC3339),
				notAfter.Add(-lifetime/2).UTC().Format(time.RFC3339))}
	}
	issued, err := svc.IssueAgentCert(ctx, pki.IssueInput{
		ProjectID: req.Project, AgentID: req.AgentID, AgentPubKey: pub,
		Reason: "rotation", Parent: basis.Serial,
	})
	switch {
	case errors.Is(err, pki.ErrParentSuperseded): // a concurrent renewal won
		c.skipAudit()
		return nil, &Error{Kind: apierror.CodeConflict, Err: errRenewTooEarly,
			Msg: fmt.Sprintf("certificate serial %d was just renewed", basis.Serial)}
	case errors.Is(err, pki.ErrParentInactive):
		return nil, Errorf(apierror.CodeForbidden, "certificate serial %d is no longer active", basis.Serial)
	case err != nil:
		return nil, pkiError(err, "renew certificate")
	}
	c.setMeta("serial", issued.Serial)
	c.setMeta("parent_serial", basis.Serial)
	return &RenewedCert{Cert: issued}, nil
}

// renewable re-applies the link's admission rules from the database:
// the certificate is one this server issued to this agent and has not
// revoked, and the agent's host is recorded and neither rejected,
// pending nor archived. It returns the certificate a renewal extends:
// the newest unrevoked one of the same agent and key.
func (s *Service) renewable(ctx context.Context, c *Call, req *RenewAgentCertRequest, serial int64) (*storage.IssuedCert, error) {
	row, err := s.db.IssuedCerts().Get(ctx, req.Project, serial)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return nil, Errorf(apierror.CodeForbidden, "certificate serial %d was not issued by this server", serial)
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "look up issued certificate", Err: err}
	case row.AgentID != req.AgentID:
		return nil, Errorf(apierror.CodeForbidden, "certificate serial %d belongs to another agent", serial)
	case row.RevokedAt != nil:
		return nil, Errorf(apierror.CodeForbidden, "certificate serial %d is revoked", serial)
	}
	h := c.Host
	switch {
	case h == nil:
		return nil, Errorf(apierror.CodeForbidden, "host not recorded yet")
	case h.ApprovalStatus == storage.HostApprovalRejected:
		return nil, Errorf(apierror.CodeForbidden, "enrollment rejected by administrator")
	case h.ApprovalStatus == storage.HostApprovalPending:
		return nil, Errorf(apierror.CodeForbidden, "awaiting admin approval")
	case h.ArchivedAt != nil:
		return nil, Errorf(apierror.CodeForbidden, "host archived")
	}
	if row.PubKeyPEM == "" { // a row without its key names no renewals
		return row, nil
	}
	latest, err := s.db.IssuedCerts().LatestActiveForKey(ctx, req.Project, req.AgentID, row.PubKeyPEM)
	switch {
	case errors.Is(err, storage.ErrNotFound): // revoked since
		return nil, Errorf(apierror.CodeForbidden, "certificate serial %d is revoked", serial)
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "look up issued certificate", Err: err}
	}
	return latest, nil
}

// validity is the validity window of the certificate c records, as
// the certificate states it (the row's times are not truncated to the
// second).
func validity(c *storage.IssuedCert) (notBefore, notAfter time.Time) {
	if block, _ := pem.Decode([]byte(c.CertPEM)); block != nil {
		if leaf, err := x509.ParseCertificate(block.Bytes); err == nil {
			return leaf.NotBefore, leaf.NotAfter
		}
	}
	return c.NotBefore, c.NotAfter
}

// renewRejectCode maps a renew_agent_cert failure to the reject code
// the agent acts on.
func renewRejectCode(err error) string {
	switch {
	case errors.Is(err, errRenewTooEarly):
		return RenewTooEarly
	case KindOf(err) == apierror.CodeUnavailable, KindOf(err) == apierror.CodeNotConfigured, KindOf(err) == apierror.CodeInternal:
		return RenewUnavailable
	}
	return RenewRefused
}

// serveCertRenew answers the agent's renewal stream with one
// CertRenewResponse.
func (l *AgentLink) serveCertRenew(ctx context.Context, stream io.Writer) {
	caller := l.caller
	if caller == nil {
		ag := l.agent
		caller = &Caller{Principal: authz.Principal{Agent: &ag}, Origin: OriginREST}
	}
	resp := &v2pb.CertRenewResponse{}
	res, err := l.s.RenewAgentCert.Do(ctx, caller, &RenewAgentCertRequest{
		Project: l.agent.ProjectID, AgentID: l.agent.AgentID, Cert: l.cert,
	})
	fields := []any{"agent_id", l.agent.AgentID, "project_id", l.agent.ProjectID, "serial", certSerial(l.cert)}
	if err != nil {
		resp.RejectCode, resp.RejectMessage = renewRejectCode(err), err.Error()
		log.L.Info("link.cert_renew_refused", append(fields, "code", resp.RejectCode, "reason", err.Error())...)
	} else {
		resp.CertPem, resp.CaPem = res.Cert.CertPEM, res.Cert.CAPem
		log.L.Info("link.cert_renewed", append(fields, "new_serial", res.Cert.Serial,
			"not_after", res.Cert.NotAfter.Format(time.RFC3339))...)
	}
	if err := link.WriteFrame(stream, resp); err != nil {
		log.L.Debug("link.cert_renew_write_failed", append(fields, "error", err.Error())...)
	}
}
