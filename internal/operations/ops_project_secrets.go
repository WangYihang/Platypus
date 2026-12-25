package operations

import (
	"context"
	"errors"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Project secrets: the at-rest encrypted values plugin
// configs reference by id. Listing, creating and revoking them needs
// projects:secrets; a secret must belong to the project it is reached
// through (authz). No operation ever returns a secret's value.

// ProjectSecrets are a project's secrets, redacted, newest first.
type ProjectSecrets struct {
	Secrets []storage.ProjectSecretRedacted
}

// CreateSecretRequest stores a new secret. Value is the plaintext; it
// is sealed at once and never echoed or audited.
type CreateSecretRequest struct {
	Project     string `json:"project"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Value       string `json:"value"`
}

func (r *CreateSecretRequest) scope() Scope { return Scope{Project: r.Project} }

// ProjectSecret is one secret, redacted.
type ProjectSecret struct {
	Secret storage.ProjectSecretRedacted
}

// RevokeSecretRequest revokes a secret; revoking a revoked one
// succeeds.
type RevokeSecretRequest struct {
	Project  string `json:"project"`
	SecretID string `json:"secret_id"`
	Reason   string `json:"reason,omitempty"`
}

func (r *RevokeSecretRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectSecret, ID: r.SecretID}}
}

func secretAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAdmin, Action: action}
}

func (s *Service) registerProjectSecrets() {
	s.ListSecrets = define(s, Spec{Name: "list_project_secrets", Action: authz.ProjectsSecrets, Reach: ReachRefused}, s.listSecrets)
	s.CreateSecret = define(s, Spec{
		Name: "create_project_secret", Action: authz.ProjectsSecrets, Reach: ReachRefused, SideEffect: Additive,
		Audit: secretAudit("project_secret.create"),
	}, s.createSecret)
	s.RevokeSecret = define(s, Spec{
		Name: "revoke_project_secret", Action: authz.ProjectsSecrets, Reach: ReachRefused, SideEffect: Destructive,
		Audit: secretAudit("project_secret.revoke"),
	}, s.revokeSecret)
}

func (s *Service) listSecrets(ctx context.Context, c *Call, _ *ProjectRequest) (*ProjectSecrets, error) {
	rows, err := s.db.ProjectSecrets().ListByProject(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list secrets", Err: err}
	}
	return &ProjectSecrets{Secrets: rows}, nil
}

func (s *Service) createSecret(ctx context.Context, c *Call, req *CreateSecretRequest) (*ProjectSecret, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "name is required")
	}
	if req.Value == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "value is required")
	}
	plaintext := []byte(req.Value)
	req.Value = ""
	c.setTarget("project_secret", "", req.Name)
	row, err := s.db.ProjectSecrets().Create(ctx, c.Resource.ProjectID, req.Name, req.Description, c.Caller.UserID, plaintext)
	if err != nil {
		if storage.IsUniqueViolation(err) {
			return nil, Errorf(apierror.CodeAlreadyExists, "a secret with that name is already active in this project (revoke the old one first)")
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create secret", Err: err}
	}
	c.setTarget("project_secret", row.SecretID, req.Name)
	s.secretChanged(ctx, row.ProjectID, row.Name)
	return &ProjectSecret{Secret: row.Redacted()}, nil
}

func (s *Service) revokeSecret(ctx context.Context, c *Call, req *RevokeSecretRequest) (*Done, error) {
	sec := c.Object.(*storage.ProjectSecret)
	c.setTarget("project_secret", sec.SecretID, sec.Name)
	err := s.db.ProjectSecrets().Revoke(ctx, sec.SecretID, c.Caller.UserID, req.Reason)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "secret not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke secret", Err: err}
	}
	s.secretChanged(ctx, sec.ProjectID, sec.Name)
	return &Done{}, nil
}
