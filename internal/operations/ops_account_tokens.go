package operations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Personal access tokens. Only a browser session may create or revoke one
// (authz.ChangeAccount), but a token may end itself (Logout). It may have any permission that its owner holds
// somewhere; each use is judged by the owner's role there, intersected with
// the scopes of the token (authz.ScopeMode).

// PAT lifetime bounds. TTLs above MaxPATTTL clamp; below MinPATTTL
// are refused so a client cannot mint near-expired tokens.
const (
	DefaultPATTTL = 90 * 24 * time.Hour
	MinPATTTL     = 1 * time.Minute
	MaxPATTTL     = 365 * 24 * time.Hour
)

// IssuePATRequest issues a token for the caller.
type IssuePATRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Scopes      []string `json:"scopes"`
	TTLSeconds  int      `json:"ttl_seconds"`
	// MCP marks a token made for an AI agent.
	MCP bool `json:"mcp"`
}

func (*IssuePATRequest) scope() Scope { return Scope{} }

// NewPAT is a token just issued; Token, its plaintext, leaves the
// server only here.
type NewPAT struct {
	Token string
	PAT   *storage.PAT
}

// ListPATsRequest lists the caller's tokens.
type ListPATsRequest struct {
	IncludeRevoked bool
}

func (*ListPATsRequest) scope() Scope { return Scope{} }

// PATs are tokens of the caller.
type PATs struct {
	Tokens []*storage.PAT
}

// PATRequest names one of the caller's tokens.
type PATRequest struct {
	TokenID string
}

func (r *PATRequest) scope() Scope {
	return Scope{Personal: &ObjectRef{Kind: PersonalPAT, ID: r.TokenID}}
}

// HeldPermissions are the permissions the caller holds somewhere: what
// a token it issues may carry.
type HeldPermissions struct {
	Permissions []string
	// Catalog is every permission there is, held or not, with what it is
	// for.
	Catalog []*storage.Permission
}

// AccessRequest asks what the caller may do on the server and, when
// Project names one, in that project.
type AccessRequest struct {
	Project string
}

func (*AccessRequest) scope() Scope { return Scope{} }

// Access is every permission there is and whether the caller may use it.
type Access struct {
	Permissions []PermissionAccess
}

// PermissionAccess is one permission, and whether the caller may use it.
type PermissionAccess struct {
	Slug        string
	Description string
	Held        bool
}

func patAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAdmin, Action: action}
}

func (s *Service) registerAccountTokens() {
	s.IssuePAT = define(s, Spec{
		Name: "issue_pat", Action: authz.ChangeAccount, SideEffect: Additive, Audit: patAudit("pat.issue"),
	}, s.issuePAT)
	s.ListPATs = define(s, Spec{Name: "list_pats", Action: authz.Authenticated}, s.listPATs)
	s.GetPAT = define(s, Spec{Name: "get_pat", Action: authz.Authenticated}, s.getPAT)
	s.RevokePAT = define(s, Spec{
		Name: "revoke_pat", Action: authz.ChangeAccount, SideEffect: Destructive, Audit: patAudit("pat.revoke"),
	}, s.revokePAT)
	s.ListMyPermissions = define(s, Spec{Name: "list_my_permissions", Action: authz.Authenticated}, s.listMyPermissions)
	s.GetAccess = define(s, Spec{Name: "get_access", Action: authz.Authenticated}, s.getAccess)
}

// patScopes checks the requested scopes against what the caller
// holds; none requested means all of it.
func patScopes(requested, held []string) ([]string, error) {
	if len(requested) == 0 {
		requested = held
	}
	for _, sc := range requested {
		if !slices.Contains(held, sc) {
			return nil, Errorf(apierror.CodeForbidden, "scope not held by caller: %s", sc)
		}
	}
	if len(requested) == 0 {
		return nil, Errorf(apierror.CodeInvalidArgument, "no scopes available for caller")
	}
	return requested, nil
}

// patTTL applies the lifetime bounds; zero is the default.
func patTTL(seconds int) (time.Duration, error) {
	ttl := time.Duration(seconds) * time.Second
	switch {
	case seconds == 0:
		return DefaultPATTTL, nil
	case ttl < MinPATTTL:
		return 0, Errorf(apierror.CodeInvalidArgument, "ttl below minimum")
	case ttl > MaxPATTTL:
		return MaxPATTTL, nil
	}
	return ttl, nil
}

// checkPAT is what a token for req may do and how long it lives, or why the
// caller cannot have it.
func (s *Service) checkPAT(ctx context.Context, c *Call, req *IssuePATRequest) (scopes []string, ttl time.Duration, err error) {
	if req.Name == "" {
		return nil, 0, Errorf(apierror.CodeInvalidArgument, "name required")
	}
	if err = nameFits("name", req.Name); err != nil {
		return nil, 0, err
	}
	held, err := s.authz.HeldPermissions(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, 0, &Error{Kind: apierror.CodeInternal, Msg: "lookup role", Err: err}
	}
	if scopes, err = patScopes(req.Scopes, held); err != nil {
		return nil, 0, err
	}
	ttl, err = patTTL(req.TTLSeconds)
	return scopes, ttl, err
}

func (s *Service) issuePAT(ctx context.Context, c *Call, req *IssuePATRequest) (*NewPAT, error) {
	scopes, ttl, err := s.checkPAT(ctx, c, req)
	if err != nil {
		return nil, err
	}
	id, _, hash, plaintext, err := optoken.Generate(optoken.PATPrefix)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "generate pat", Err: err}
	}
	now := time.Now().UTC()
	pat := &storage.PAT{
		TokenID: id, SecretHash: hash, UserID: c.Caller.UserID,
		Name: req.Name, Description: req.Description, Scopes: scopes,
		CreatedAt: now, ExpiresAt: now.Add(ttl),
		// Its scopes bind on REST as well as MCP.
		ScopesEnforced: true,
	}
	if req.MCP {
		pat.MCPClient = new(string)
	}
	c.setTarget("user_pat", id, id)
	c.setMeta("name", req.Name)
	c.setMeta("scopes", scopes)
	if err := s.db.AuthTokens().CreatePAT(ctx, pat); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store pat", Err: err}
	}
	return &NewPAT{Token: plaintext, PAT: pat}, nil
}

func (s *Service) listPATs(ctx context.Context, c *Call, req *ListPATsRequest) (*PATs, error) {
	pats, err := s.db.AuthTokens().ListPATsForUser(ctx, c.Caller.UserID, req.IncludeRevoked)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list pats", Err: err}
	}
	return &PATs{Tokens: pats}, nil
}

func (s *Service) getPAT(_ context.Context, c *Call, _ *PATRequest) (*storage.PAT, error) {
	pat, _ := c.Object.(*storage.PAT)
	return pat, nil
}

// revokePAT revokes one of the caller's tokens. Idempotent.
func (s *Service) revokePAT(ctx context.Context, c *Call, req *PATRequest) (*Done, error) {
	c.setTarget("user_pat", req.TokenID, req.TokenID)
	err := s.db.AuthTokens().Revoke(ctx, req.TokenID, c.Caller.UserID, "user-revoked", time.Now().UTC())
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke pat", Err: err}
	}
	s.tokenRevoked(req.TokenID)
	return &Done{}, nil
}

func (s *Service) listMyPermissions(ctx context.Context, c *Call, _ *AuthRequest) (*HeldPermissions, error) {
	held, err := s.authz.HeldPermissions(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup role", Err: err}
	}
	catalog, err := s.db.Permissions().List(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list permissions", Err: err}
	}
	return &HeldPermissions{Permissions: held, Catalog: catalog}, nil
}

// getAccess answers for a project the caller is not in as for one that
// does not exist: nothing there is held.
func (s *Service) getAccess(ctx context.Context, c *Call, req *AccessRequest) (*Access, error) {
	catalog, err := s.db.Permissions().List(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list permissions", Err: err}
	}
	slugs := make([]string, len(catalog))
	for i, p := range catalog {
		slugs[i] = p.Slug
	}
	held, err := s.authz.HeldIn(ctx, &c.Caller.Principal, req.Project, slugs)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup role", Err: err}
	}
	out := &Access{Permissions: make([]PermissionAccess, len(catalog))}
	for i, p := range catalog {
		out.Permissions[i] = PermissionAccess{Slug: p.Slug, Description: p.Description, Held: slices.Contains(held, p.Slug)}
	}
	return out, nil
}

// RecordMCPClient keeps which AI client connected with the caller's
// personal access token; without one it does nothing. sure is false when
// client is a guess, which does not replace a name. Like the time of a
// token's last use this is no action of the caller, so it is no operation
// of its own, and a failure is only logged.
func (s *Service) RecordMCPClient(ctx context.Context, caller *Caller, client string, sure bool) {
	if caller == nil || caller.TokenID == "" {
		return
	}
	if err := s.db.AuthTokens().SetMCPClient(ctx, caller.TokenID, client, !sure); err != nil {
		log.L.Warn("mcp_client_not_recorded", "token_id", caller.TokenID, "error", err.Error())
	}
}
