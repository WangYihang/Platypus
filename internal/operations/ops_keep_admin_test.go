package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// Nobody locks everybody out: the server keeps a global admin, and a
// project somebody with projects:settings. A refused call
// changes nothing.
func TestLastAdminsStay(t *testing.T) {
	f := newAdminFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	root := f.callers["global-admin"]
	viewer, pw := "viewer", "correct-horse-battery"

	_, err := f.svc.UpdateUser.Do(ctx, root, &UpdateUserRequest{UserID: root.UserID, Role: &viewer, Password: &pw, Proof: Proof{AccountPassword: storagetest.Password}})
	if KindOf(err) != apierror.CodeConflict {
		t.Errorf("demote the last global admin: %v", err)
	}
	if _, err := f.svc.DeleteUser.Do(ctx, root, &DeleteUserRequest{UserID: root.UserID}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("delete the last global admin: %v", err)
	}
	u, err := f.db.Users().GetByID(ctx, root.UserID)
	if err != nil || u.Role != user.RoleAdmin || user.VerifyPassword(u.PasswordHash, pw) {
		t.Errorf("after the refusals: %+v, %v", u, err)
	}

	if err := f.db.Projects().Create(ctx, &storage.Project{ID: "Z", Name: "Z", Slug: "z", CreatedAt: now, CreatedBy: root.UserID}); err != nil {
		t.Fatal(err)
	}
	boss := &storage.Role{Slug: "boss", Name: "boss", IsProject: true, CreatedAt: now, UpdatedAt: now}
	if err := f.db.Roles().Create(ctx, boss, []string{"projects:settings"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "Z", "u-target", "boss"); err != nil {
		t.Fatal(err)
	}
	perms := []string{"projects:read"}
	if _, err := f.svc.UpdateRole.Do(ctx, root, &UpdateRoleRequest{Slug: "boss", Permissions: &perms}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("take projects:settings from the only admin's role: %v", err)
	}
}
