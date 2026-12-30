package operations

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Roles and permissions, managed with admin:roles. A caller may only give
// permissions it holds, and only edit or delete a role whose permissions it
// holds, also in each project where a member has the role. Hooks.RoleChanged
// runs before the operation returns, so that cached tokens have the new
// permissions.

// Permissions is the permission catalogue, by (resource, slug).
type Permissions struct {
	Permissions []*storage.Permission
}

// ListPermissionsRequest lists the permission catalogue.
type ListPermissionsRequest struct{}

func (*ListPermissionsRequest) scope() Scope { return Scope{Server: true} }

// ListRolesRequest lists roles, optionally by slot affinity.
type ListRolesRequest struct {
	Filter storage.RoleFilter `json:"-"`
}

func (*ListRolesRequest) scope() Scope { return Scope{Server: true} }

// Roles are role rows (without their permissions).
type Roles struct {
	Roles []*storage.Role
}

// RoleRequest names a role.
type RoleRequest struct {
	Slug string `json:"slug"`
}

func (*RoleRequest) scope() Scope { return Scope{Server: true} }

// RoleRow is one role with its permissions.
type RoleRow struct {
	Role *storage.Role
}

// CreateRoleRequest creates a custom role.
type CreateRoleRequest struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	IsGlobal    bool     `json:"is_global"`
	IsProject   bool     `json:"is_project"`
	Permissions []string `json:"permissions"`
	// HostUser is storage.Role.HostUser.
	HostUser string `json:"host_user,omitempty"`
}

func (r *CreateRoleRequest) scope() Scope {
	return Scope{Server: true, Grants: &GrantRef{Permissions: r.Permissions, HostUser: &r.HostUser}}
}

// UpdateRoleRequest edits a role. Nil fields stay unchanged; a
// builtin role's name and slot affinity cannot change.
type UpdateRoleRequest struct {
	Slug        string    `json:"slug"`
	Name        *string   `json:"name,omitempty"`
	Description *string   `json:"description,omitempty"`
	IsGlobal    *bool     `json:"is_global,omitempty"`
	IsProject   *bool     `json:"is_project,omitempty"`
	Permissions *[]string `json:"permissions,omitempty"`
	HostUser    *string   `json:"host_user,omitempty"`
	// IfMatch, when set, is the ETag of the document the change was made
	// from.
	IfMatch string `json:"-"`
	Proof
}

func (r *UpdateRoleRequest) scope() Scope {
	g := &GrantRef{EditedRole: r.Slug, HostUser: r.HostUser}
	if r.Permissions != nil {
		g.Permissions = append([]string{}, *r.Permissions...) // not nil: none is a change too
	}
	return Scope{Server: true, Grants: g}
}

// DeleteRoleRequest deletes a custom role no one holds.
type DeleteRoleRequest struct {
	Slug string `json:"slug"`
}

func (r *DeleteRoleRequest) scope() Scope {
	return Scope{Server: true, Grants: &GrantRef{EditedRole: r.Slug}}
}

func roleAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAdmin, Action: action}
}

func (s *Service) registerRoles() {
	s.ListPermissions = define(s, Spec{Name: "list_permissions", Action: authz.AdminRoles, Reach: ReachNoHosts}, s.listPermissions)
	s.ListRoles = define(s, Spec{Name: "list_roles", Action: authz.AdminRoles, Reach: ReachNoHosts}, s.listRoles)
	s.GetRole = define(s, Spec{Name: "get_role", Action: authz.AdminRoles, Reach: ReachNoHosts}, s.getRole)
	s.CreateRole = define(s, Spec{
		Name: "create_role", Action: authz.AdminRoles, Reach: ReachNoHosts, SideEffect: Additive, Audit: roleAudit("role.create"),
	}, s.createRole)
	s.UpdateRole = define(s, Spec{
		Name: "update_role", Action: authz.AdminRoles, Reach: ReachNoHosts, SideEffect: Destructive, Audit: roleAudit("role.update"),
	}, s.updateRole)
	s.DeleteRole = define(s, Spec{
		Name: "delete_role", Action: authz.AdminRoles, Reach: ReachNoHosts, SideEffect: Destructive, Audit: roleAudit("role.delete"),
	}, s.deleteRole)
}

func (s *Service) listPermissions(ctx context.Context, _ *Call, _ *ListPermissionsRequest) (*Permissions, error) {
	perms, err := s.db.Permissions().List(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list permissions", Err: err}
	}
	return &Permissions{Permissions: perms}, nil
}

func (s *Service) listRoles(ctx context.Context, _ *Call, req *ListRolesRequest) (*Roles, error) {
	roles, err := s.db.Roles().List(ctx, req.Filter)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list roles", Err: err}
	}
	return &Roles{Roles: roles}, nil
}

func (s *Service) loadRole(ctx context.Context, slug string) (*storage.Role, error) {
	role, err := s.db.Roles().Get(ctx, slug)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "role not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "get role", Err: err}
	}
	return role, nil
}

func (s *Service) getRole(ctx context.Context, _ *Call, req *RoleRequest) (*RoleRow, error) {
	role, err := s.loadRole(ctx, req.Slug)
	if err != nil {
		return nil, err
	}
	return &RoleRow{Role: role}, nil
}

// validatePermissions checks every permission is in the catalogue, so
// a typo gets a precise message rather than a constraint error.
func (s *Service) validatePermissions(ctx context.Context, perms []string) error {
	if len(perms) == 0 {
		return nil
	}
	all, err := s.db.Permissions().List(ctx)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "permission catalogue lookup", Err: err}
	}
	known := map[string]bool{}
	for _, p := range all {
		known[p.Slug] = true
	}
	for _, p := range perms {
		if !known[p] {
			return Errorf(apierror.CodeInvalidArgument, "unknown permission: %s", p)
		}
	}
	return nil
}

// newRoleSlug is what the slug of a new role can be: a letter of another
// alphabet would look like that of a built-in role.
var newRoleSlug = regexp.MustCompile(`^[a-z0-9-]+$`)

func validateNewRole(req *CreateRoleRequest) error {
	req.Slug = strings.TrimSpace(req.Slug)
	req.Name = strings.TrimSpace(req.Name)
	switch {
	case req.Slug == "":
		return Errorf(apierror.CodeInvalidArgument, "slug required")
	case !newRoleSlug.MatchString(req.Slug):
		return Errorf(apierror.CodeInvalidArgument, "a slug has lowercase letters, digits and hyphens only")
	case req.Name == "":
		return Errorf(apierror.CodeInvalidArgument, "name required")
	case !req.IsGlobal && !req.IsProject:
		return Errorf(apierror.CodeInvalidArgument, "role must be global or project (or both)")
	}
	if err := nameFits("slug", req.Slug); err != nil {
		return err
	}
	if err := hostUserFits(&storage.Role{IsGlobal: req.IsGlobal, IsProject: req.IsProject, HostUser: req.HostUser}); err != nil {
		return err
	}
	return nameFits("name", req.Name)
}

func (s *Service) createRole(ctx context.Context, c *Call, req *CreateRoleRequest) (*RoleRow, error) {
	if err := validateNewRole(req); err != nil {
		return nil, err
	}
	if err := s.validatePermissions(ctx, req.Permissions); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	role := &storage.Role{
		Slug: req.Slug, Name: req.Name, Description: req.Description,
		IsGlobal: req.IsGlobal, IsProject: req.IsProject, CreatedAt: now, UpdatedAt: now, HostUser: req.HostUser,
	}
	c.setTarget("role", role.Slug, role.Slug)
	if err := s.db.Roles().Create(ctx, role, req.Permissions); err != nil {
		if storage.IsUniqueViolation(err) {
			return nil, Errorf(apierror.CodeAlreadyExists, "role with this slug already exists")
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create role", Err: err}
	}
	c.setMeta("name", role.Name)
	c.setMeta("is_global", role.IsGlobal)
	c.setMeta("is_project", role.IsProject)
	if role.HostUser != "" {
		c.setMeta("host_user", role.HostUser)
	}
	c.setMeta("permissions", req.Permissions)
	role.Permissions = req.Permissions
	return &RoleRow{Role: role}, nil
}

// applyRoleEdits applies the non-permission edits of req to role. A
// builtin role keeps its name and slot affinity.
func applyRoleEdits(role *storage.Role, req *UpdateRoleRequest) error {
	if err := renameRole(role, req.Name); err != nil {
		return err
	}
	if req.Description != nil {
		role.Description = *req.Description
	}
	moved := req.IsGlobal != nil && *req.IsGlobal != role.IsGlobal || req.IsProject != nil && *req.IsProject != role.IsProject
	if moved && role.IsBuiltin {
		return Errorf(apierror.CodeInvalidArgument, "builtin role slot affinity cannot be changed")
	}
	if req.IsGlobal != nil {
		role.IsGlobal = *req.IsGlobal
	}
	if req.IsProject != nil {
		role.IsProject = *req.IsProject
	}
	if !role.IsGlobal && !role.IsProject {
		return Errorf(apierror.CodeInvalidArgument, "role must remain global or project")
	}
	if req.HostUser != nil {
		role.HostUser = *req.HostUser
	}
	return hostUserFits(role)
}

// hostUserFits checks the user of the hosts that role names. Only a role in a
// project can have one: it counts for the hosts of that project.
func hostUserFits(role *storage.Role) error {
	switch {
	case role.HostUser == "":
		return nil
	case role.IsBuiltin:
		return Errorf(apierror.CodeInvalidArgument, "a builtin role cannot have a user of the hosts: make a role of your own")
	case !hostuser.ValidName(role.HostUser):
		return Errorf(apierror.CodeInvalidArgument, "%.64q is not the name of a user of a host", role.HostUser)
	case role.IsGlobal || !role.IsProject:
		return Errorf(apierror.CodeInvalidArgument, "a role with a user of the hosts can be given in projects only")
	}
	return nil
}

// renameRole checks a name that changes; a longer one from before may stay.
func renameRole(role *storage.Role, to *string) error {
	if to == nil || strings.TrimSpace(*to) == role.Name {
		return nil
	}
	if role.IsBuiltin {
		return Errorf(apierror.CodeInvalidArgument, "builtin role name cannot be changed")
	}
	role.Name = strings.TrimSpace(*to)
	return nameFits("name", role.Name)
}

func (s *Service) updateRole(ctx context.Context, c *Call, req *UpdateRoleRequest) (*RoleRow, error) {
	c.setTarget("role", req.Slug, req.Slug)
	var before, role *storage.Role
	err := s.withAnswer(ctx, c, req.Proof, insteadOfEdit, func(may mayChange) (err error) {
		before, role, err = s.editRole(ctx, req, roleEdit{may: may})
		return err
	})
	if err != nil {
		return nil, err
	}
	if s.hooks.RoleChanged != nil {
		s.hooks.RoleChanged(req.Slug)
	}
	s.tellAdminRole(ctx, c, before, role)
	c.setMeta("permissions", role.Permissions)
	c.setChange("", before.Permissions, role.Permissions)
	if role.HostUser != "" || before.HostUser != "" {
		c.setMeta("host_user", role.HostUser)
	}
	if role.HostUser != before.HostUser {
		c.setMeta("host_user_before", before.HostUser)
	}
	return &RoleRow{Role: role}, nil
}

// roleEdit is how editRole works. A dry run finds every refusal and keeps
// nothing.
type roleEdit struct {
	dryRun bool
	may    mayChange
}

// editRole changes a role and returns it as it was and as it is. Before the
// caller may change all, it is errUnconfirmed to add an admin permission to one
// in use, or to take one out, and errUnasked to make a role wider before they may
// change others.
func (s *Service) editRole(ctx context.Context, req *UpdateRoleRequest, how roleEdit) (before, after *storage.Role, err error) {
	if req.Permissions != nil {
		if err := s.validatePermissions(ctx, *req.Permissions); err != nil {
			return nil, nil, err
		}
	}
	err = s.db.Roles().Edit(ctx, storage.RoleEdit{
		Slug: req.Slug, AdminPerm: string(authz.ProjectsSettings), DryRun: how.dryRun,
		Held: func(before, after *storage.Role) error {
			differs := slices.ContainsFunc(after.Permissions, adminPermissionNotIn(before)) || slices.ContainsFunc(before.Permissions, adminPermissionNotIn(after))
			if how.may != mayAll && differs {
				return errUnconfirmed
			}
			return nil
		},
		Allow: func(before, after *storage.Role) error {
			return unaskedIf(how.may == mayNobody && widerRole(before, after))
		},
		Change: func(role *storage.Role) error {
			was := *role
			before, after = &was, role
			if req.IfMatch != "" && req.IfMatch != RoleDocument(role).ETag() {
				return errChangedMeanwhile()
			}
			if err := applyRoleEdits(role, req); err != nil {
				return err
			}
			if req.Permissions != nil {
				role.Permissions = *req.Permissions
			}
			return nil
		},
	})
	return before, after, roleEditError(err)
}

func adminPermissionNotIn(role *storage.Role) func(string) bool {
	return func(p string) bool { return secondfactor.AdminPermission(p) && !slices.Contains(role.Permissions, p) }
}

func errChangedMeanwhile() *Error {
	return Errorf(apierror.CodeChangedMeanwhile, "somebody saved a change in between: read it again")
}

// roleEditError is the refusal of a role's change.
func roleEditError(err error) error {
	var refused *Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refused), asks(err):
		return err
	case errors.Is(err, storage.ErrNotFound):
		return Errorf(apierror.CodeNotFound, "role not found")
	case errors.Is(err, storage.ErrLastProjectAdmin):
		return Errorf(apierror.CodeConflict, "without %s in this role a project would have no admin: give one of its members another role that has it first", authz.ProjectsSettings)
	case strings.Contains(err.Error(), "admin role cannot lose admin:*"): // a trigger of the database
		return Errorf(apierror.CodeInvalidArgument, "admin role cannot have its admin:* permissions removed")
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "update role", Err: err}
}

func (s *Service) deleteRole(ctx context.Context, c *Call, req *DeleteRoleRequest) (*Done, error) {
	c.setTarget("role", req.Slug, req.Slug)
	err := s.db.Roles().Delete(ctx, req.Slug)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return nil, Errorf(apierror.CodeNotFound, "role not found")
	case errors.Is(err, storage.ErrRoleBuiltin):
		return nil, Errorf(apierror.CodeConflict, "builtin role cannot be deleted")
	case errors.Is(err, storage.ErrRoleInUse):
		return nil, Errorf(apierror.CodeConflict, "role still assigned to users or project members")
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete role", Err: err}
	}
	return &Done{}, nil
}
