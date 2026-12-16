package api

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/user"
)

func TestRBAC_CanReadProject(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	vera := seedUserForAPITest(t, db, "vera", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "a", admin)
	other := seedProjectForAPITest(t, db, "b", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, vera.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	rbac := NewRBAC(db, nil)
	for _, tc := range []struct {
		name string
		p    *Principal
		pid  string
		want bool
	}{
		{"nil principal", nil, proj.ID, false},
		{"member", &Principal{UserID: vera.ID, Role: user.RoleViewer}, proj.ID, true},
		{"non-member", &Principal{UserID: vera.ID, Role: user.RoleViewer}, other.ID, false},
		{"global admin", &Principal{UserID: admin.ID, Role: user.RoleAdmin}, other.ID, true},
		{"token bound elsewhere", &Principal{UserID: admin.ID, Role: user.RoleAdmin, ProjectID: proj.ID}, other.ID, false},
	} {
		if got := rbac.CanReadProject(ctx, tc.p, tc.pid); got != tc.want {
			t.Errorf("%s: CanReadProject = %v; want %v", tc.name, got, tc.want)
		}
	}
}
