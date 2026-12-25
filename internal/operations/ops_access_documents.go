package operations

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Checking the document of a role or a token before it is saved. The answer
// comes from the operation that would save it.

// ParseAccessDocument reads the document of kind, "" for both kinds.
func ParseAccessDocument(text []byte, kind string) *accessdoc.Parsed {
	return accessdoc.Parse(text, kind, authz.Permissions())
}

// RoleDocument describes a role.
func RoleDocument(r *storage.Role) accessdoc.Document {
	perms := slices.Clone(r.Permissions)
	slices.Sort(perms)
	return accessdoc.Document{
		Kind: accessdoc.KindRole, Slug: r.Slug, Name: r.Name, Description: r.Description,
		IsGlobal: r.IsGlobal, IsProject: r.IsProject, HostUser: r.HostUser, Permissions: perms,
	}
}

// NewRoleFromDocument asks for a role as doc describes it. A new role needs
// a proper slug; one that exists keeps what it has.
func NewRoleFromDocument(doc *accessdoc.Parsed) *CreateRoleRequest {
	d := doc.Document
	if d.Slug != "" && !newRoleSlug.MatchString(d.Slug) {
		doc.Add("/slug", accessdoc.CodeBadSlug, "")
	}
	return &CreateRoleRequest{
		Slug: d.Slug, Name: d.Name, Description: d.Description,
		IsGlobal: d.IsGlobal, IsProject: d.IsProject, HostUser: d.HostUser, Permissions: d.Permissions,
	}
}

// EditRoleFromDocument asks to make the role slug what doc describes. A
// document for another role is refused. Without a slug it is only read.
func EditRoleFromDocument(slug string, doc *accessdoc.Parsed) *UpdateRoleRequest {
	d := doc.Document
	if slug != "" && d.Slug != "" && d.Slug != slug {
		doc.Add("/slug", accessdoc.CodeOtherSlug, slug)
	}
	return &UpdateRoleRequest{
		Slug: slug, Name: &d.Name, Description: &d.Description,
		IsGlobal: &d.IsGlobal, IsProject: &d.IsProject, HostUser: &d.HostUser, Permissions: &d.Permissions,
	}
}

// CheckAccessRequest checks a document that would be a new role or token,
// or that would change Role or TokenID.
type CheckAccessRequest struct {
	Text    []byte
	Role    string
	TokenID string
	// Kind is what a new one must be, "" for either.
	Kind string
}

func (r *CheckAccessRequest) scope() Scope {
	if r.TokenID == "" {
		return Scope{}
	}
	return Scope{Personal: &ObjectRef{Kind: PersonalPAT, ID: r.TokenID}}
}

// AccessCheck says what saving a document would do.
type AccessCheck struct {
	// Document is the document as it would be saved, with the patterns
	// written out. It is there only without Problems.
	Document *accessdoc.Document
	Problems []accessdoc.DocProblem
	Warnings []accessdoc.DocProblem
	// What changes, or all of it for a new role or token. "all" stands for
	// every project, "anywhere" for every address.
	Added, Removed                   []string
	ProjectsAdded, ProjectsRemoved   []string
	AddressesAdded, AddressesRemoved []string
}

func (s *Service) registerAccessDocuments() {
	s.CheckAccess = define(s, Spec{Name: "check_access_document", Action: authz.Authenticated, Reach: ReachNoHosts}, s.checkAccess)
}

func (s *Service) checkAccess(ctx context.Context, c *Call, req *CheckAccessRequest) (*AccessCheck, error) {
	kind := req.Kind
	switch {
	case req.Role != "":
		kind = accessdoc.KindRole
	case req.TokenID != "":
		kind = accessdoc.KindToken
	}
	doc := ParseAccessDocument(req.Text, kind)
	out := &AccessCheck{}
	var err error
	switch doc.Document.Kind { // "" when it could not be read
	case accessdoc.KindRole:
		err = s.checkRole(ctx, c.Caller, req.Role, doc, out)
	case accessdoc.KindToken:
		err = s.checkToken(ctx, c, req.TokenID, doc, out)
	}
	if err != nil {
		return nil, err
	}
	if doc.Err() == nil {
		out.Document = &doc.Document
	}
	out.Problems = doc.Problems
	return out, nil
}

// checkToken asks what issue_pat and update_pat would say.
func (s *Service) checkToken(ctx context.Context, c *Call, tokenID string, doc *accessdoc.Parsed, out *AccessCheck) error {
	if err := s.IssuePAT.Check(ctx, c.Caller, nil); err != nil {
		return err
	}
	pat, before := &storage.PAT{}, accessdoc.Document{}
	if tokenID != "" {
		now, _ := c.Object.(*storage.PAT)
		if err := patUsable(now); err != nil {
			return err
		}
		rows, err := s.patRows(ctx, now)
		if err != nil {
			return err
		}
		if !now.ScopesEnforced {
			out.Warnings = append(out.Warnings, accessdoc.NewProblem("/permissions", accessdoc.CodeScopesBind, ""))
		}
		before = rows[0].Document()
		copied := *now
		pat = &copied
	}
	err := s.applyTokenDocument(ctx, c.Caller, pat, doc, tokenID == "")
	out.changes(before, doc.Document)
	if slices.ContainsFunc(doc.Problems, func(p accessdoc.DocProblem) bool { return strings.HasPrefix(p.Path, "/addresses") }) {
		// Without the wrong ones it would read as "anywhere".
		out.AddressesAdded, out.AddressesRemoved = nil, nil
	}
	if KindOf(err) == apierror.CodeInvalidArgument {
		return nil // doc has the problems
	}
	if err != nil {
		return err
	}
	return s.warnNotThere(ctx, c.Caller, pat.Projects, doc, out)
}

// warnNotThere warns of each project where the caller lacks a permission of
// the token that they have in another.
func (s *Service) warnNotThere(ctx context.Context, caller *Caller, projects storage.TokenProjects, doc *accessdoc.Parsed, out *AccessCheck) error {
	slugs, err := s.db.Projects().Slugs(ctx, projects.IDs)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "look up projects", Err: err}
	}
	for _, id := range projects.IDs {
		held, err := s.heldInProjects(ctx, caller, storage.TokenProjects{IDs: []string{id}})
		if err != nil {
			return err
		}
		if _, missing := listChanges(doc.Document.Permissions, held); len(missing) > 0 {
			out.Warnings = append(out.Warnings, accessdoc.NewProblem(doc.ProjectPath(slugs[id]), accessdoc.CodeNotThere, strings.Join(missing, ", ")))
		}
	}
	return nil
}

// changes compares two documents.
func (a *AccessCheck) changes(before, after accessdoc.Document) {
	a.Added, a.Removed = listChanges(before.Permissions, after.Permissions)
	a.ProjectsAdded, a.ProjectsRemoved = listChanges(documentWhere(before), documentWhere(after))
	a.AddressesAdded, a.AddressesRemoved = listChanges(documentFrom(before), documentFrom(after))
}

// documentFrom is where a token may be used from; nothing for a role, or
// before there was a token.
func documentFrom(d accessdoc.Document) []string {
	if d.Kind == accessdoc.KindToken && len(d.Addresses) == 0 {
		return []string{"anywhere"}
	}
	return d.Addresses
}

func documentWhere(d accessdoc.Document) []string {
	if d.AllProjects {
		return []string{"all"}
	}
	return d.Projects
}

// checkRole asks what create_role and update_role would say.
func (s *Service) checkRole(ctx context.Context, caller *Caller, slug string, doc *accessdoc.Parsed, out *AccessCheck) error {
	edit := EditRoleFromDocument(slug, doc)
	var created *CreateRoleRequest
	if slug == "" {
		created = NewRoleFromDocument(doc)
	}
	check := func(caller *Caller, perms []string) error {
		if created != nil {
			req := *created
			req.Permissions = perms
			return s.CreateRole.Check(ctx, caller, &req)
		}
		req := *edit
		req.Permissions = &perms
		return s.UpdateRole.Check(ctx, caller, &req)
	}
	// Without permissions it is not about what the document says.
	if err := check(caller, nil); err != nil {
		return err
	}
	if err := s.checkGrants(doc, func(perms []string) error { return check(caller.asking(), perms) }); err != nil {
		return err
	}
	before := &storage.Role{}
	if slug != "" {
		var err error
		if before, err = s.loadRole(ctx, slug); err != nil {
			return err
		}
	}
	out.changes(RoleDocument(before), doc.Document)
	if slug != "" && slug == string(caller.Role) && slices.Contains(out.Removed, string(authz.AdminRoles)) {
		out.Warnings = append(out.Warnings, accessdoc.NewProblem("/permissions", accessdoc.CodeOwnAdminRoles, ""))
	}
	if doc.Err() != nil {
		return nil
	}
	return s.tryRole(ctx, caller, slug, edit, doc)
}

// checkGrants adds a problem for each permission of doc that check, the
// authorization of the operation, does not let the caller give.
func (s *Service) checkGrants(doc *accessdoc.Parsed, check func(perms []string) error) error {
	perms := slices.Clone(doc.Document.Permissions)
	for {
		err := check(perms)
		if err == nil {
			return nil
		}
		if authz.IsHostUser(err) {
			doc.Add("/host_user", accessdoc.CodeRefused, err.Error())
			return nil
		}
		perm := string(authz.PermissionOf(err))
		if !slices.Contains(perms, perm) {
			return err
		}
		doc.Add(doc.PermissionPath(perm), accessdoc.CodeNotHeld, perm)
		perms = slices.DeleteFunc(perms, func(p string) bool { return p == perm })
	}
}

// tryRole saves the role without keeping it, and adds the refusal to doc.
func (s *Service) tryRole(ctx context.Context, caller *Caller, slug string, edit *UpdateRoleRequest, doc *accessdoc.Parsed) error {
	if slug == "" {
		if err := validateNewRole(NewRoleFromDocument(doc)); err != nil {
			doc.Add("", accessdoc.CodeRefused, err.Error())
			return nil
		}
		_, err := s.db.Roles().Get(ctx, doc.Document.Slug)
		switch {
		case err == nil:
			doc.Add("/slug", accessdoc.CodeRefused, "role with this slug already exists")
		case !errors.Is(err, storage.ErrNotFound):
			return &Error{Kind: apierror.CodeInternal, Msg: "get role", Err: err}
		}
		return nil
	}
	_, _, err := s.editRole(ctx, edit, roleEdit{dryRun: true, confirmed: !caller.Token})
	if errors.Is(err, errUnconfirmed) {
		doc.Add("/permissions", accessdoc.CodeRefused, "an access token cannot do this: "+insteadOfEdit)
		return nil
	}
	switch KindOf(err) {
	case apierror.CodeConflict, apierror.CodeInvalidArgument:
		doc.Add("", accessdoc.CodeRefused, err.Error())
		return nil
	}
	return err
}
