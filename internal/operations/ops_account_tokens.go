package operations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Personal access tokens. Only a browser session may create or revoke one
// (authz.ChangeAccount), but a token may end itself (Logout). It may have any permission that its owner holds
// somewhere; each use is judged by the owner's role there, intersected with
// the scopes of the token.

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
	// Document describes the token in place of the fields above.
	Document *accessdoc.Parsed `json:"-"`
}

func (*IssuePATRequest) scope() Scope { return Scope{} }

// NewPAT is a token just issued; Token, its plaintext, leaves the
// server only here.
type NewPAT struct {
	Token string
	PAT   *PATRow
}

// ListPATsRequest lists the caller's tokens.
type ListPATsRequest struct {
	IncludeRevoked bool
}

func (*ListPATsRequest) scope() Scope { return Scope{} }

// PATs are tokens of the caller.
type PATs struct {
	Tokens []*PATRow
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
	// Hosts are the tags of the hosts that the caller sees in the project; nil
	// for all, or if it is not one of theirs.
	Hosts storage.HostLimit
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
		Name: "issue_pat", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Additive, Audit: patAudit("pat.issue"),
	}, s.issuePAT)
	s.ListPATs = define(s, Spec{Name: "list_pats", Action: authz.Authenticated, Reach: ReachNoHosts}, s.listPATs)
	s.GetPAT = define(s, Spec{Name: "get_pat", Action: authz.Authenticated, Reach: ReachNoHosts}, s.getPAT)
	s.UpdatePAT = define(s, Spec{
		Name: "update_pat", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Destructive, Audit: patAudit("pat.update"),
	}, s.updatePAT)
	s.RevokePAT = define(s, Spec{
		Name: "revoke_pat", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Destructive, Audit: patAudit("pat.revoke"),
	}, s.revokePAT)
	s.registerConfirm()
	s.registerTokenSecrets()
	s.ListMyPermissions = define(s, Spec{Name: "list_my_permissions", Action: authz.Authenticated, Reach: ReachNoHosts}, s.listMyPermissions)
	s.GetAccess = define(s, Spec{Name: "get_access", Action: authz.Authenticated, Reach: ReachNoHosts}, s.getAccess)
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

// newPAT is the token that req asks for, and how long it works.
func (s *Service) newPAT(ctx context.Context, c *Call, req *IssuePATRequest) (*storage.PAT, time.Duration, error) {
	if req.Document != nil {
		pat := &storage.PAT{Projects: storage.TokenProjects{All: true}}
		if err := s.applyTokenDocument(ctx, c.Caller, pat, req.Document, true); err != nil {
			return nil, 0, err
		}
		ttl, err := patTTL(req.Document.Document.ExpiresInDays * 24 * 60 * 60)
		return pat, ttl, err
	}
	if req.Name == "" {
		return nil, 0, Errorf(apierror.CodeInvalidArgument, "name required")
	}
	if err := tokenNameFits(req.Name); err != nil {
		return nil, 0, err
	}
	held, err := s.authz.HeldPermissions(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, 0, &Error{Kind: apierror.CodeInternal, Msg: "lookup role", Err: err}
	}
	scopes, err := patScopes(req.Scopes, held)
	if err != nil {
		return nil, 0, err
	}
	ttl, err := patTTL(req.TTLSeconds)
	return &storage.PAT{Name: req.Name, Description: req.Description, Scopes: scopes, Projects: storage.TokenProjects{All: true}}, ttl, err
}

func (s *Service) issuePAT(ctx context.Context, c *Call, req *IssuePATRequest) (*NewPAT, error) {
	pat, ttl, err := s.newPAT(ctx, c, req)
	if err != nil {
		return nil, err
	}
	if err := s.confirmForTokens(ctx, c); err != nil {
		return nil, err
	}
	return s.storePAT(ctx, c, req, pat, ttl)
}

// storePAT makes the token of req, which newPAT has checked.
func (s *Service) storePAT(ctx context.Context, c *Call, req *IssuePATRequest, pat *storage.PAT, ttl time.Duration) (*NewPAT, error) {
	id, _, hash, plaintext, err := optoken.Generate(optoken.PATPrefix)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "generate pat", Err: err}
	}
	now := time.Now().UTC()
	pat.TokenID, pat.SecretHash, pat.UserID = id, hash, c.Caller.UserID
	pat.CreatedAt, pat.ExpiresAt = now, now.Add(ttl)
	if req.MCP {
		pat.MCPClient = new(string)
	}
	c.setTarget("user_pat", id, id)
	c.setMeta("name", pat.Name)
	c.setMeta("scopes", pat.Scopes)
	if !pat.Projects.All {
		c.setMeta("projects", pat.Projects.IDs)
	}
	if len(pat.Addresses) > 0 {
		c.setMeta("addresses", pat.Addresses)
	}
	if err := s.db.AuthTokens().CreatePAT(ctx, pat); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store pat", Err: err}
	}
	s.tellWideToken(c, nil, pat)
	rows, err := s.patRows(ctx, pat)
	if err != nil {
		return nil, err
	}
	return &NewPAT{Token: plaintext, PAT: rows[0]}, nil
}

// seesPAT: a token for chosen projects sees itself only, as the others have
// the names of other projects.
func seesPAT(c *Call, p *storage.PAT) bool {
	return !c.Caller.Limited() || p.TokenID == c.Caller.TokenID
}

func (s *Service) listPATs(ctx context.Context, c *Call, req *ListPATsRequest) (*PATs, error) {
	pats, err := s.db.AuthTokens().ListPATsForUser(ctx, c.Caller.UserID, req.IncludeRevoked)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list pats", Err: err}
	}
	pats = slices.DeleteFunc(pats, func(p *storage.PAT) bool { return !seesPAT(c, p) })
	rows, err := s.patRows(ctx, pats...)
	if err != nil {
		return nil, err
	}
	return &PATs{Tokens: rows}, nil
}

// PATDetail is a token and how it used its permissions.
type PATDetail struct {
	*PATRow
	// Uses has the permissions that it used or was refused.
	Uses []storage.PermissionUse
	// UsesSince is from when on that is known.
	UsesSince time.Time
}

func (s *Service) getPAT(ctx context.Context, c *Call, _ *PATRequest) (*PATDetail, error) {
	pat, _ := c.Object.(*storage.PAT)
	if !seesPAT(c, pat) {
		return nil, Errorf(apierror.CodeNotFound, "%s not found", PersonalPAT)
	}
	rows, err := s.patRows(ctx, pat)
	if err != nil {
		return nil, err
	}
	out := &PATDetail{PATRow: rows[0]}
	uses := s.db.PermissionUses()
	if out.Uses, err = uses.List(ctx, pat.TokenID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the uses of a token", Err: err}
	}
	since, err := uses.Since(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the uses of a token", Err: err}
	}
	out.UsesSince = since
	if pat.CreatedAt.After(since) {
		out.UsesSince = pat.CreatedAt
	}
	return out, nil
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
	if slices.Contains(held, string(authz.ProjectsRead)) {
		out.Hosts = c.visible().LimitIn(req.Project)
	}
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
