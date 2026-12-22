package operations

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// managerCaller is a project-A member whose custom role holds the
// viewer's permissions plus projects:settings: enough to manage
// members, less than an admin.
func managerCaller(t *testing.T, f *fixture) *Caller {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	viewer, err := f.db.Roles().Get(ctx, string(user.RoleViewer))
	if err != nil {
		t.Fatal(err)
	}
	perms := append(slices.Clone(viewer.Permissions), string(authz.ProjectsSettings))
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: "manager", Name: "manager", IsProject: true, CreatedAt: now, UpdatedAt: now}, perms); err != nil {
		t.Fatal(err)
	}
	u := &user.User{ID: "u-manager", Username: "manager", PasswordHash: "x", Role: user.RoleViewer, CreatedAt: now}
	if err := f.db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "A", u.ID, "manager"); err != nil {
		t.Fatal(err)
	}
	return &Caller{Principal: authz.Principal{UserID: u.ID, Username: "manager", Role: user.RoleViewer}, Origin: OriginREST}
}

func memberRole(t *testing.T, f *fixture, uid string) user.Role {
	t.Helper()
	r, err := f.db.Projects().MemberRole(context.Background(), "A", uid)
	if err != nil {
		t.Fatalf("member %s: %v", uid, err)
	}
	return r
}

// TestMemberChangeNeedsTargetsPermissions: a member manager cannot
// demote or remove a member whose role holds permissions it lacks,
// but still manages members it outranks.
func TestMemberChangeNeedsTargetsPermissions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	mgr := managerCaller(t, f)
	admin := f.callers[string(user.RoleAdmin)]
	viewerMember := f.callers[string(user.RoleViewer)]

	for name, err := range map[string]error{
		"demote admin": func() error {
			_, err := f.svc.AddMember.Do(ctx, mgr, &AddMemberRequest{Project: "A", UserID: admin.UserID, Role: "viewer"})
			return err
		}(),
		"remove admin": func() error {
			_, err := f.svc.RemoveMember.Do(ctx, mgr, &RemoveMemberRequest{Project: "A", UserID: admin.UserID})
			return err
		}(),
	} {
		if KindOf(err) != apierror.CodeForbidden || !strings.Contains(err.Error(), "you do not hold") {
			t.Errorf("%s: %v, want forbidden", name, err)
		}
	}
	if r := memberRole(t, f, admin.UserID); r != user.RoleAdmin {
		t.Fatalf("admin's role = %s after refused changes", r)
	}

	// The viewer's permissions are all the manager's: allowed.
	if _, err := f.svc.RemoveMember.Do(ctx, mgr, &RemoveMemberRequest{Project: "A", UserID: viewerMember.UserID}); err != nil {
		t.Fatalf("manager removing a viewer: %v", err)
	}
}

// TestBuiltinProjectAdminManagesMembers: builtin roles behave as
// before: a project admin holds every permission, so it changes and
// removes any member, a peer admin included, while another admin
// remains.
func TestBuiltinProjectAdminManagesMembers(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers[string(user.RoleAdmin)]
	op := f.callers[string(user.RoleOperator)]
	if _, err := f.svc.AddMember.Do(ctx, admin, &AddMemberRequest{Project: "A", UserID: op.UserID, Role: "admin"}); err != nil {
		t.Fatalf("promote operator: %v", err)
	}
	if _, err := f.svc.AddMember.Do(ctx, admin, &AddMemberRequest{Project: "A", UserID: op.UserID, Role: "viewer"}); err != nil {
		t.Fatalf("demote peer admin while another admin remains: %v", err)
	}
	if _, err := f.svc.RemoveMember.Do(ctx, admin, &RemoveMemberRequest{Project: "A", UserID: op.UserID}); err != nil {
		t.Fatalf("remove member: %v", err)
	}
}

// TestLastProjectAdminKept: nobody, not even a global admin, removes
// or demotes a project's last admin.
func TestLastProjectAdminKept(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	global := f.callers["global-admin"]
	admin := f.callers[string(user.RoleAdmin)]
	for name, call := range map[string]func() error{
		"remove": func() error {
			_, err := f.svc.RemoveMember.Do(ctx, global, &RemoveMemberRequest{Project: "A", UserID: admin.UserID})
			return err
		},
		"demote": func() error {
			_, err := f.svc.AddMember.Do(ctx, global, &AddMemberRequest{Project: "A", UserID: admin.UserID, Role: "operator"})
			return err
		},
		"self-demote": func() error {
			_, err := f.svc.AddMember.Do(ctx, admin, &AddMemberRequest{Project: "A", UserID: admin.UserID, Role: "viewer"})
			return err
		},
	} {
		if err := call(); KindOf(err) != apierror.CodeConflict {
			t.Errorf("%s last admin: %v, want conflict", name, err)
		}
	}
	if r := memberRole(t, f, admin.UserID); r != user.RoleAdmin {
		t.Fatalf("last admin's role = %s", r)
	}
	// Re-saving the last admin as admin is not a demotion.
	if _, err := f.svc.AddMember.Do(ctx, global, &AddMemberRequest{Project: "A", UserID: admin.UserID, Role: "admin"}); err != nil {
		t.Fatalf("re-save last admin: %v", err)
	}
}
