package operations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Personal access tokens as documents (docs/design/access-policies.md):
// a new one, and changing one.

// PATRow is a token with the slugs of its projects.
type PATRow struct {
	*storage.PAT
	ProjectSlugs []string
}

// Document describes the token.
func (r *PATRow) Document() accessdoc.Document {
	scopes := slices.Clone(r.Scopes)
	slices.Sort(scopes)
	return accessdoc.Document{
		Kind: accessdoc.KindToken, Name: r.Name, Description: r.Description,
		AllProjects: r.Projects.All, Projects: r.ProjectSlugs, Addresses: r.Addresses, Permissions: scopes,
	}
}

// ETag changes with the document.
func (r *PATRow) ETag() string { return r.Document().ETag() }

// patRows adds the slugs of their projects to pats.
func (s *Service) patRows(ctx context.Context, pats ...*storage.PAT) ([]*PATRow, error) {
	var ids []string
	for _, p := range pats {
		ids = append(ids, p.Projects.IDs...)
	}
	slugs, err := s.db.Projects().Slugs(ctx, ids)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "look up projects", Err: err}
	}
	out := make([]*PATRow, len(pats))
	for i, p := range pats {
		out[i] = &PATRow{PAT: p}
		for _, id := range p.Projects.IDs {
			if slug := slugs[id]; slug != "" {
				out[i].ProjectSlugs = append(out[i].ProjectSlugs, slug)
			}
		}
		slices.Sort(out[i].ProjectSlugs)
	}
	return out, nil
}

// UpdatePATRequest changes one of the caller's tokens to what Document says.
type UpdatePATRequest struct {
	TokenID  string
	Document *accessdoc.Parsed
	// IfMatch, when set, is the ETag of what the change was made from.
	IfMatch string
}

func (r *UpdatePATRequest) scope() Scope {
	return Scope{Personal: &ObjectRef{Kind: PersonalPAT, ID: r.TokenID}}
}

func (s *Service) updatePAT(ctx context.Context, c *Call, req *UpdatePATRequest) (*PATRow, error) {
	c.setTarget("user_pat", req.TokenID, req.TokenID)
	now, _ := c.Object.(*storage.PAT)
	if err := patUsable(now); err != nil {
		return nil, err
	}
	next := *now
	if err := s.applyTokenDocument(ctx, c.Caller, &next, req.Document, false); err != nil {
		return nil, err
	}
	rows, err := s.patRows(ctx, now, &next)
	if err != nil {
		return nil, err
	}
	// It holds for the change, which is only made to a token that is as now.
	if widens(now, &next) {
		if err := s.confirmForTokens(ctx, c); err != nil {
			return nil, err
		}
	}
	err = s.db.AuthTokens().UpdatePAT(ctx, req.TokenID, func(p *storage.PAT) error {
		// Its slugs are those of now, or it has changed since.
		cur := PATRow{PAT: p, ProjectSlugs: rows[0].ProjectSlugs}
		if err := patUsable(p); err != nil {
			return err
		}
		if cur.ETag() != rows[0].ETag() || !slices.Equal(p.Projects.IDs, now.Projects.IDs) || req.IfMatch != "" && req.IfMatch != cur.ETag() {
			return errChangedMeanwhile()
		}
		p.Name, p.Description, p.Scopes = next.Name, next.Description, next.Scopes
		p.Projects, p.Addresses = next.Projects, next.Addresses
		return nil
	})
	var refused *Error
	switch {
	case errors.As(err, &refused):
		return nil, err
	case errors.Is(err, storage.ErrNotFound):
		return nil, Errorf(apierror.CodeNotFound, "token not found")
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store pat", Err: err}
	}
	s.tellWideToken(c, now, &next)
	s.tokenRevoked(req.TokenID) // what was cached of it, and what it has open
	c.setMeta("name", next.Name)
	c.setMeta("scopes", next.Scopes)
	c.setChange("", now.Scopes, next.Scopes)
	c.setMeta("projects", projectsMeta(next.Projects))
	if len(now.Addresses)+len(next.Addresses) > 0 {
		c.setMeta("addresses", next.Addresses)
	}
	return rows[1], nil
}

// widens reports whether next may do something that now may not: another
// permission, in another project or from another address. The lists are compared
// as they are written, so a network inside of another is one more.
func widens(now, next *storage.PAT) bool {
	more := func(now, next []string) bool {
		return slices.ContainsFunc(next, func(s string) bool { return !slices.Contains(now, s) })
	}
	return more(now.Scopes, next.Scopes) ||
		!now.Projects.All && (next.Projects.All || more(now.Projects.IDs, next.Projects.IDs)) ||
		len(now.Addresses) > 0 && (len(next.Addresses) == 0 || more(now.Addresses, next.Addresses))
}

func projectsMeta(p storage.TokenProjects) any {
	if p.All {
		return "all"
	}
	return p.IDs
}

// patUsable refuses to change a token that no longer works.
func patUsable(p *storage.PAT) error {
	if p == nil || p.Revoked || !p.ExpiresAt.After(time.Now()) {
		return Errorf(apierror.CodeConflict, "the token is revoked or expired")
	}
	return nil
}

// applyTokenDocument writes doc to pat, a new token or the one to change,
// or returns the problems of doc. A person may give a token what they hold
// themselves in one of its projects.
func (s *Service) applyTokenDocument(ctx context.Context, caller *Caller, pat *storage.PAT, doc *accessdoc.Parsed, isNew bool) error {
	if !isNew && doc.Document.ExpiresInDays != 0 {
		doc.Add("/expires_in_days", accessdoc.CodeOnlyNew, "expires_in_days")
	}
	// A longer one from before may stay.
	if name := doc.Document.Name; name != pat.Name {
		if err := tokenNameFits(name); err != nil {
			doc.Add("/name", accessdoc.CodeRefused, err.Error())
		}
	}
	projects, err := s.documentProjects(ctx, caller, pat, doc)
	if err != nil {
		return err
	}
	// Without its projects nobody can say what is held there.
	if projects.All || len(projects.IDs) == len(doc.Document.Projects) && len(projects.IDs) > 0 {
		if err := s.documentScopes(ctx, caller, doc, projects); err != nil {
			return err
		}
	}
	if err := documentError(doc); err != nil {
		return err
	}
	d := doc.Document
	pat.Name, pat.Description, pat.Scopes = d.Name, d.Description, d.Permissions
	pat.Projects, pat.Addresses = projects, d.Addresses
	return nil
}

func documentError(doc *accessdoc.Parsed) error {
	if err := doc.Err(); err != nil {
		return &Error{Kind: apierror.CodeInvalidArgument, Msg: err.Error(), Err: err}
	}
	return nil
}

// documentProjects finds the projects of doc: those the caller is in, and
// those pat has already.
func (s *Service) documentProjects(ctx context.Context, caller *Caller, pat *storage.PAT, doc *accessdoc.Parsed) (storage.TokenProjects, error) {
	if doc.Document.AllProjects {
		return storage.TokenProjects{All: true}, nil
	}
	mine, err := s.authz.Projects(ctx, &caller.Principal)
	if err != nil {
		return storage.TokenProjects{}, &Error{Kind: apierror.CodeInternal, Msg: "list projects", Err: err}
	}
	had, err := s.db.Projects().Slugs(ctx, pat.Projects.IDs)
	if err != nil {
		return storage.TokenProjects{}, &Error{Kind: apierror.CodeInternal, Msg: "look up projects", Err: err}
	}
	ids := map[string]string{}
	for id, slug := range had {
		ids[slug] = id
	}
	for _, p := range mine {
		ids[p.Slug] = p.ID
	}
	var out storage.TokenProjects
	for _, slug := range doc.Document.Projects {
		if ids[slug] == "" {
			doc.Add(doc.ProjectPath(slug), accessdoc.CodeUnknownProject, slug)
			continue
		}
		out.IDs = append(out.IDs, ids[slug])
	}
	slices.Sort(out.IDs)
	return out, nil
}

// documentScopes adds a problem for each permission of doc that the caller
// has in none of the projects.
func (s *Service) documentScopes(ctx context.Context, caller *Caller, doc *accessdoc.Parsed, projects storage.TokenProjects) error {
	held, err := s.heldInProjects(ctx, caller, projects)
	if err != nil {
		return err
	}
	for _, perm := range doc.Document.Permissions {
		switch {
		case !projects.All && slices.Contains(authz.ServerPermissions(), authz.Action(perm)):
			doc.Add(doc.PermissionPath(perm), accessdoc.CodeServerPermission, perm)
		case !slices.Contains(held, perm):
			doc.Add(doc.PermissionPath(perm), accessdoc.CodeNotHeld, perm)
		}
	}
	return nil
}

// heldInProjects are the permissions the caller has in at least one of
// projects, or anywhere at all.
func (s *Service) heldInProjects(ctx context.Context, caller *Caller, projects storage.TokenProjects) ([]string, error) {
	if projects.All {
		held, err := s.authz.HeldPermissions(ctx, &caller.Principal)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup role", Err: err}
		}
		return held, nil
	}
	var out []string
	missing := authz.Permissions()
	for _, id := range projects.IDs {
		held, err := s.authz.HeldIn(ctx, &caller.Principal, id, missing)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup role", Err: err}
		}
		out = append(out, held...)
		_, missing = listChanges(missing, held)
	}
	return out, nil
}
