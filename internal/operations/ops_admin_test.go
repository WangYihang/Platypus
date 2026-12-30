package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

var adminOps = []string{
	"create_project", "get_project", "delete_project", "set_project_ai_summaries",
	"set_project_log_forward_level", "list_project_members", "add_project_member", "remove_project_member",
	"list_project_secrets", "create_project_secret", "revoke_project_secret",
	"list_users", "get_user", "create_user", "update_user", "delete_user",
	"list_permissions", "list_roles", "get_role", "create_role", "update_role", "delete_role",
}

// adminFixture adds to the operations fixture a secret in project A,
// a role "empty" with no permissions (global and project) and a user
// "target" holding it, so the grant checks of the matrix below pass
// for any caller.
type adminFixture struct {
	*fixture
	secretID string
}

func newAdminFixture(t *testing.T) *adminFixture {
	t.Helper()
	t.Setenv(cryptobox.EnvVar, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	f := &adminFixture{fixture: newFixture(t)}
	ctx := context.Background()
	now := time.Now().UTC()
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: "empty", Name: "empty", IsGlobal: true, IsProject: true, CreatedAt: now, UpdatedAt: now}, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Users().Create(ctx, &user.User{ID: "u-target", Username: "target", PasswordHash: "x", Role: "empty", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	sec, err := f.db.ProjectSecrets().Create(ctx, "A", "s", "", "u-global-admin", []byte("v"))
	if err != nil {
		t.Fatal(err)
	}
	f.secretID = sec.SecretID
	return f
}

// check runs the authorization of one operation for c.
func (f *adminFixture) check(name string, c *Caller) error {
	ctx, s := context.Background(), f.svc
	empty, pw := "empty", "correct-horse-battery"
	none := []string{}
	switch name {
	case "create_project":
		return s.CreateProject.Check(ctx, c, &CreateProjectRequest{Name: "n", Slug: "n"})
	case "get_project":
		return s.GetProject.Check(ctx, c, &ProjectRequest{Project: "A"})
	case "delete_project":
		return s.DeleteProject.Check(ctx, c, &DeleteProjectRequest{Project: "A"})
	case "set_project_ai_summaries":
		return s.SetAISummaries.Check(ctx, c, &SetAISummariesRequest{Project: "A", Enabled: true})
	case "set_project_log_forward_level":
		return s.SetLogForwardLevel.Check(ctx, c, &SetLogForwardLevelRequest{Project: "A", Level: "info"})
	case "list_project_members":
		return s.ListMembers.Check(ctx, c, &ProjectRequest{Project: "A"})
	case "add_project_member":
		return s.AddMember.Check(ctx, c, &AddMemberRequest{Project: "A", UserID: "u-target", Role: empty})
	case "remove_project_member":
		return s.RemoveMember.Check(ctx, c, &RemoveMemberRequest{Project: "A", UserID: "u-target"})
	case "list_project_secrets":
		return s.ListSecrets.Check(ctx, c, &ProjectRequest{Project: "A"})
	case "create_project_secret":
		return s.CreateSecret.Check(ctx, c, &CreateSecretRequest{Project: "A", Name: "n", Value: "v"})
	case "revoke_project_secret":
		return s.RevokeSecret.Check(ctx, c, &RevokeSecretRequest{Project: "A", SecretID: f.secretID})
	case "list_users":
		return s.ListUsers.Check(ctx, c, &ListUsersRequest{})
	case "get_user":
		return s.GetUser.Check(ctx, c, &UserRequest{UserID: "u-target"})
	case "create_user":
		return s.CreateUser.Check(ctx, c, &CreateUserRequest{Username: "n", Password: pw, Role: empty})
	case "update_user":
		return s.UpdateUser.Check(ctx, c, &UpdateUserRequest{UserID: "u-target", Password: &pw})
	case "delete_user":
		return s.DeleteUser.Check(ctx, c, &DeleteUserRequest{UserID: "u-target"})
	case "list_permissions":
		return s.ListPermissions.Check(ctx, c, &ListPermissionsRequest{})
	case "list_roles":
		return s.ListRoles.Check(ctx, c, &ListRolesRequest{})
	case "get_role":
		return s.GetRole.Check(ctx, c, &RoleRequest{Slug: empty})
	case "create_role":
		return s.CreateRole.Check(ctx, c, &CreateRoleRequest{Slug: "n", Name: "n", IsGlobal: true, Permissions: none})
	case "update_role":
		return s.UpdateRole.Check(ctx, c, &UpdateRoleRequest{Slug: empty, Permissions: &none})
	case "delete_role":
		return s.DeleteRole.Check(ctx, c, &DeleteRoleRequest{Slug: empty})
	}
	panic(name)
}

// Builtin roles keep the access the removed middleware gave: project
// members read the project and its members, project admins change
// settings, members and secrets, and only the global admin creates or
// deletes projects and manages users and roles.
func TestAdminOperationsAuthorizationMatrix(t *testing.T) {
	f := newAdminFixture(t)
	reads := []string{"get_project", "list_project_members"}
	projectAdmin := append(slices.Clone(reads), "set_project_ai_summaries", "set_project_log_forward_level",
		"add_project_member", "remove_project_member", "list_project_secrets", "create_project_secret", "revoke_project_secret")
	want := map[string][]string{
		"viewer":       reads,
		"operator":     reads,
		"admin":        projectAdmin,
		"global-admin": adminOps,
		"non-member":   nil,
	}
	for role, ok := range want {
		for _, op := range adminOps {
			err := f.check(op, f.callers[role])
			if got, exp := err == nil, slices.Contains(ok, op); got != exp {
				t.Errorf("%s %s: authorized=%v want %v (err %v)", role, op, got, exp, err)
			}
			if err != nil && KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s %s: refusal kind %s (%v)", role, op, KindOf(err), err)
			}
		}
	}
}

// customCaller is a user whose global role and project-A role are
// custom roles holding only perm.
func (f *adminFixture) customCaller(t *testing.T, perm authz.Action) *Caller {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	slug := "only-" + strings.ReplaceAll(string(perm), ":", "-")
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsGlobal: true, IsProject: true, CreatedAt: now, UpdatedAt: now},
		[]string{string(perm)}); err != nil {
		t.Fatal(err)
	}
	u := &user.User{ID: "u-" + slug, Username: slug, PasswordHash: "x", Role: user.Role(slug), CreatedAt: now}
	if err := f.db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(slug)); err != nil {
		t.Fatal(err)
	}
	return &Caller{UserID: u.ID, Username: slug, Role: user.Role(slug), Origin: OriginREST}
}

// A custom role holding one permission may run exactly the operations
// that declare it.
func TestAdminOperationsCustomRolePerPermission(t *testing.T) {
	f := newAdminFixture(t)
	for _, perm := range []authz.Action{authz.ProjectsRead, authz.ProjectsCreate, authz.ProjectsDelete,
		authz.ProjectsSettings, authz.ProjectsSecrets, authz.AdminUsers, authz.AdminRoles} {
		c := f.customCaller(t, perm)
		for _, op := range adminOps {
			exp := specAction(f.svc, op) == perm
			err := f.check(op, c)
			if got := err == nil; got != exp {
				t.Errorf("role with %s, %s: authorized=%v want %v (err %v)", perm, op, got, exp, err)
			}
		}
	}
}

// A caller cannot hand out, edit or act over permissions it does not
// hold: a user manager cannot make or demote admins, a role manager
// cannot write permissions it lacks, a project settings manager
// cannot add a member with a stronger role.
func TestAdminOperationsGrantOnlyHeldPermissions(t *testing.T) {
	f := newAdminFixture(t)
	ctx := context.Background()
	users, roles := f.customCaller(t, authz.AdminUsers), f.customCaller(t, authz.AdminRoles)
	settings := f.customCaller(t, authz.ProjectsSettings)
	admin, viewer := string(user.RoleAdmin), string(user.RoleViewer)
	hosts := []string{string(authz.HostsRead)}
	pw := "correct-horse-battery"
	for name, err := range map[string]error{
		"create admin user":  f.svc.CreateUser.Check(ctx, users, &CreateUserRequest{Username: "x", Password: pw, Role: admin}),
		"promote to admin":   f.svc.UpdateUser.Check(ctx, users, &UpdateUserRequest{UserID: "u-target", Role: &admin}),
		"reset admin's pw":   f.svc.UpdateUser.Check(ctx, users, &UpdateUserRequest{UserID: "u-global-admin", Password: &pw}),
		"delete admin":       f.svc.DeleteUser.Check(ctx, users, &DeleteUserRequest{UserID: "u-global-admin"}),
		"role with hosts":    f.svc.CreateRole.Check(ctx, roles, &CreateRoleRequest{Slug: "x", Name: "x", IsGlobal: true, Permissions: hosts}),
		"edit viewer role":   f.svc.UpdateRole.Check(ctx, roles, &UpdateRoleRequest{Slug: viewer, Permissions: &[]string{}}),
		"add perms to empty": f.svc.UpdateRole.Check(ctx, roles, &UpdateRoleRequest{Slug: "empty", Permissions: &hosts}),
		"delete viewer role": f.svc.DeleteRole.Check(ctx, roles, &DeleteRoleRequest{Slug: viewer}),
		"add project admin":  f.svc.AddMember.Check(ctx, settings, &AddMemberRequest{Project: "A", UserID: "u-target", Role: admin}),
		"add project viewer": f.svc.AddMember.Check(ctx, settings, &AddMemberRequest{Project: "A", UserID: "u-target", Role: viewer}),
	} {
		if KindOf(err) != apierror.CodeForbidden || !strings.Contains(err.Error(), "you do not hold") {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
	// The global admin holds every permission.
	if err := f.svc.UpdateUser.Check(ctx, f.callers["global-admin"], &UpdateUserRequest{UserID: "u-target", Role: &admin}); err != nil {
		t.Fatal(err)
	}
}

// Every change that other parts of the server must follow at once
// calls its hook: user changes invalidate the user's tokens, role
// edits the role's, and the log level reaches the agents.
func TestAdminOperationsCallHooks(t *testing.T) {
	f := newAdminFixture(t)
	var users, roles []string
	var level logfwd.Level
	f.svc = New(Deps{DB: f.db, Hooks: Hooks{
		UserChanged:     func(id string) { users = append(users, id) },
		RoleChanged:     func(slug string) { roles = append(roles, slug) },
		LogForwardLevel: func(_ string, l logfwd.Level) { level = l },
	}})
	ctx, ga := context.Background(), justConfirmed(t, f.db, f.callers["global-admin"])
	viewer, pw := string(user.RoleViewer), "correct-horse-battery"
	if _, err := f.svc.UpdateUser.Do(ctx, ga, &UpdateUserRequest{UserID: "u-target", Role: &viewer}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateUser.Do(ctx, ga, &UpdateUserRequest{UserID: "u-target", Password: &pw}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.DeleteUser.Do(ctx, ga, &DeleteUserRequest{UserID: "u-target"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateRole.Do(ctx, ga, &UpdateRoleRequest{Slug: "empty", Permissions: &[]string{string(authz.HostsRead)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetLogForwardLevel.Do(ctx, ga, &SetLogForwardLevelRequest{Project: "A", Level: "warn"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(users, []string{"u-target", "u-target", "u-target"}) || !slices.Equal(roles, []string{"empty"}) || level != logfwd.LevelWarn {
		t.Fatalf("hooks: users %v, roles %v, level %v", users, roles, level)
	}
	// A refused or invalid change calls nothing.
	users = nil
	bad := "nope"
	if _, err := f.svc.UpdateUser.Do(ctx, f.callers["admin"], &UpdateUserRequest{UserID: "u-global-admin", Password: &pw}); !Refused(err) {
		t.Fatalf("project admin reset a password: %v", err)
	}
	if _, err := f.svc.SetLogForwardLevel.Do(ctx, ga, &SetLogForwardLevelRequest{Project: "A", Level: bad}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("bad level: %v", err)
	}
	if users != nil || level != logfwd.LevelWarn {
		t.Fatalf("hooks ran on refusal: %v %v", users, level)
	}
}

// Who deletes a project may leave: it is deleted all the same.
func TestDeleteProject_GoesOn(t *testing.T) {
	f := newAdminFixture(t)
	gone, leave := context.WithCancel(t.Context())
	leave()
	// Past the authorization, as nobody leaves before it.
	c := &Call{Caller: f.callers["global-admin"], Resource: authz.Resource{ProjectID: "A"}}
	if _, err := f.svc.deleteProject(gone, c, &DeleteProjectRequest{Project: "A"}); err != nil {
		t.Error(err)
	}
	if _, err := f.db.Projects().GetByID(t.Context(), "A"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("the project: %v", err)
	}
}
