package api

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// /notify delivers a project's events to whoever authz says may see
// them there: the event's permission in that project, a token held to
// its scopes.
func TestNotifyVisibility(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	vera := seedUserForAPITest(t, db, "vera", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "a", admin)
	other := seedProjectForAPITest(t, db, "b", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, vera.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	oscar := seedUserForAPITest(t, db, "oscar", user.RoleViewer)
	if err := db.Projects().AddMember(ctx, proj.ID, oscar.ID, user.RoleOperator); err != nil {
		t.Fatal(err)
	}
	visible := NotifyVisibility(db)
	member := &Principal{UserID: vera.ID, Role: user.RoleViewer}
	hostsOnlyToken := &Principal{UserID: vera.ID, Role: user.RoleViewer, Kind: PrincipalPATKind, Projects: storage.TokenProjects{All: true},
		Scopes: []string{string(authz.HostsRead)}, ScopesEnforced: true}
	for _, tc := range []struct {
		name   string
		p      *Principal
		pid    string
		action authz.Action
		want   bool
	}{
		{"nil principal", nil, proj.ID, authz.HostsRead, false},
		{"member, host events", member, proj.ID, authz.HostsRead, true},
		{"viewer, transfer events", member, proj.ID, authz.FilesRead, false},
		{"operator, transfer events", &Principal{UserID: oscar.ID, Role: user.RoleViewer}, proj.ID, authz.FilesRead, true},
		{"non-member", member, other.ID, authz.HostsRead, false},
		{"global admin", &Principal{UserID: admin.ID, Role: user.RoleAdmin}, other.ID, authz.HostsRead, true},
		{"token for another project", &Principal{UserID: admin.ID, Role: user.RoleAdmin, Kind: PrincipalPATKind,
			Scopes: []string{string(authz.HostsRead)}, ScopesEnforced: true, Projects: storage.TokenProjects{IDs: []string{proj.ID}}}, other.ID, authz.HostsRead, false},
		{"token for this project", &Principal{UserID: admin.ID, Role: user.RoleAdmin, Kind: PrincipalPATKind,
			Scopes: []string{string(authz.HostsRead)}, ScopesEnforced: true, Projects: storage.TokenProjects{IDs: []string{proj.ID}}}, proj.ID, authz.HostsRead, true},
		{"bound to another project", &Principal{UserID: admin.ID, Role: user.RoleAdmin, ProjectID: proj.ID}, other.ID, authz.HostsRead, false},
		{"token with the scope", hostsOnlyToken, proj.ID, authz.HostsRead, true},
		{"token without the scope", hostsOnlyToken, proj.ID, authz.FilesRead, false},
	} {
		if got := visible(ctx, tc.p, tc.pid, tc.action); got != tc.want {
			t.Errorf("%s: visible = %v; want %v", tc.name, got, tc.want)
		}
	}
}
