package operations

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A project's PKI: its CA, the agent certificates it
// issued and its CRL. All of it is projects:pki in the project. The
// PKI is optional: without its key (PLATYPUS_CA_KEK) the operations
// that sign answer unavailable rather than failing obscurely.

// ListCertsRequest lists a project's issued certificates.
type ListCertsRequest struct {
	Project string
	// ActiveOnly hides revoked and expired certificates.
	ActiveOnly bool
	ListPage
}

func (r *ListCertsRequest) scope() Scope { return Scope{Project: r.Project} }

// IssuedCerts are certificates a project's CA issued.
type IssuedCerts struct {
	Certs []*storage.IssuedCert
	// NextCursor is the cursor of the next page, "" on the last.
	NextCursor string
	// At is the time the list was taken, for each certificate's
	// active flag.
	At time.Time
}

// RevokeCertRequest revokes an issued certificate.
type RevokeCertRequest struct {
	Project string
	Serial  int64
	Reason  string
}

func (r *RevokeCertRequest) scope() Scope { return Scope{Project: r.Project} }

// CRL is a project's DER-encoded certificate revocation list.
type CRL struct {
	DER []byte
}

func (s *Service) registerPKI() {
	pkiSpec := func(name string, se SideEffect, audit string) Spec {
		sp := Spec{Name: name, Action: authz.ProjectsPKI, Reach: ReachRefused, SideEffect: se}
		if audit != "" {
			sp.Audit = &AuditSpec{Category: storage.CategoryAdmin, Action: audit}
		}
		return sp
	}
	s.GetCA = define(s, pkiSpec("get_project_ca", ReadOnly, ""), s.getCA)
	s.InitCA = define(s, pkiSpec("init_project_ca", Additive, "ca.init"), s.initCA)
	s.ListCerts = define(s, pkiSpec("list_issued_certs", ReadOnly, ""), s.listCerts)
	s.RevokeCert = define(s, pkiSpec("revoke_issued_cert", Destructive, "cert.revoke"), s.revokeCert)
	s.BuildCRL = define(s, pkiSpec("build_crl", ReadOnly, ""), s.buildCRL)
}

// errCANotInitialised answers for a project without a CA.
func errCANotInitialised() error { return Errorf(apierror.CodeNotFound, "project CA not initialised") }

// pkiError maps a PKI failure: a missing or malformed key is
// unavailable, anything else msg.
func pkiError(err error, msg string) error {
	if errors.Is(err, pki.ErrKEKMissing) || errors.Is(err, pki.ErrKEKMalformed) {
		return &Error{Kind: apierror.CodeNotConfigured, Msg: "PKI not configured: " + err.Error(), Err: err}
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}

// needPKI returns the PKI service, or unavailable.
func (s *Service) needPKI() (*pki.Service, error) {
	if s.pki == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "PKI not configured")
	}
	return s.pki, nil
}

func (s *Service) getCA(ctx context.Context, _ *Call, req *ProjectRequest) (*storage.ProjectCA, error) {
	ca, err := s.db.ProjectCA().Get(ctx, req.Project)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errCANotInitialised()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "get ca", Err: err}
	}
	return ca, nil
}

// initCA creates the project's CA, or returns the one it has.
func (s *Service) initCA(ctx context.Context, c *Call, req *ProjectRequest) (*storage.ProjectCA, error) {
	c.setTarget("project_ca", req.Project, req.Project)
	svc, err := s.needPKI()
	if err != nil {
		return nil, err
	}
	ca, err := svc.EnsureCA(ctx, req.Project, c.Caller.UserID)
	if err != nil {
		return nil, pkiError(err, "init ca")
	}
	return ca, nil
}

func (s *Service) listCerts(ctx context.Context, _ *Call, req *ListCertsRequest) (*IssuedCerts, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	certs, next, err := s.db.IssuedCerts().ListByProject(ctx, req.Project, req.ActiveOnly, now, page)
	if err != nil {
		return nil, listError("list certs", err)
	}
	return &IssuedCerts{Certs: certs, NextCursor: next, At: now}, nil
}

// revokeCert revokes a certificate and every other certificate of its
// key (its renewals, and the one it renewed), and closes the links
// that proved any of them. Idempotent.
func (s *Service) revokeCert(ctx context.Context, c *Call, req *RevokeCertRequest) (*Done, error) {
	target := req.Project + "/" + strconv.FormatInt(req.Serial, 10)
	c.setTarget("issued_cert", target, target)
	c.setMeta("reason", req.Reason)
	serials, err := s.db.IssuedCerts().RevokeKey(ctx, req.Project, req.Serial, c.Caller.UserID, req.Reason, time.Now().UTC())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "cert not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke cert", Err: err}
	}
	if len(serials) > 1 {
		c.setMeta("serials", serials)
	}
	for _, serial := range serials {
		s.endCertLinks(ctx, req.Project, serial)
	}
	s.db.Relay().Notify()
	return &Done{}, nil
}

// endCertLinks closes the live links that proved the revoked
// certificate, on every replica: the revocation must not wait for the
// agent to reconnect.
func (s *Service) endCertLinks(ctx context.Context, project string, serial int64) {
	if s.links == nil {
		return
	}
	var agentID string
	if row, err := s.db.IssuedCerts().Get(ctx, project, serial); err == nil {
		agentID = row.AgentID
	}
	s.links.RevokeCert(project, serial, agentID)
}

func (s *Service) buildCRL(ctx context.Context, _ *Call, req *ProjectRequest) (*CRL, error) {
	svc, err := s.needPKI()
	if err != nil {
		return nil, err
	}
	der, err := svc.BuildCRL(ctx, req.Project)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errCANotInitialised()
	}
	if err != nil {
		return nil, pkiError(err, "build crl")
	}
	return &CRL{DER: der}, nil
}
