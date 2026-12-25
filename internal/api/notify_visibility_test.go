package api

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/operations"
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
		if got := visible(ctx, tc.p, ProjectScope(tc.pid), tc.action); got != tc.want {
			t.Errorf("%s: visible = %v; want %v", tc.name, got, tc.want)
		}
	}
}

// A member who sees some of the hosts gets an event about one of them, and one
// that says only that something changed.
func TestNotifyVisibilityByHost(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := t.Context()
	admin, li := seedUserForAPITest(t, db, "admin", user.RoleAdmin), seedUserForAPITest(t, db, "li", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "a", admin)
	hosts := map[string]string{}
	for _, name := range []string{"web", "db"} {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID, MachineID: name, Hostname: name, AgentID: name, SeenAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.HostAnnotations().SetTag(ctx, h.ID, proj.ID, "role", name, "admin", 1); err != nil {
			t.Fatal(err)
		}
		hosts[name] = h.ID
	}
	if err := db.Projects().InsertMember(ctx, li.ID, storage.Membership{ProjectID: proj.ID, Role: "admin", Hosts: storage.HostLimit{"role=web"}}); err != nil {
		t.Fatal(err)
	}
	for id, on := range map[string][]string{"both": {"web", "db"}, "db": {"db"}} {
		task := &storage.BulkTask{ID: id, ProjectID: proj.ID, Kind: "exec", MaxConcurrency: 1, CreatedBy: admin.ID, CreatedAt: 1}
		var rows []*storage.BulkTaskHost
		for _, name := range on {
			rows = append(rows, &storage.BulkTaskHost{HostID: hosts[name], AgentID: name, Hostname: name})
		}
		if err := db.BulkTasks().Create(ctx, task, "", rows); err != nil {
			t.Fatal(err)
		}
	}
	visible := NotifyVisibility(db)
	for name, tc := range map[string]struct {
		scope NotifyScope
		want  bool
	}{
		"the project":     {ProjectScope(proj.ID), true},
		"their host":      {HostScope(proj.ID, hosts["web"]), true},
		"another host":    {HostScope(proj.ID, hosts["db"]), false},
		"an unknown host": {HostScope(proj.ID, "ghost"), false},
		"no host":         {HostScope(proj.ID, ""), false},
		"their task":      {BulkTaskScope(proj.ID, "both"), true},
		"another task":    {BulkTaskScope(proj.ID, "db"), false},
		"an unknown task": {BulkTaskScope(proj.ID, "ghost"), false},
		"no task":         {BulkTaskScope(proj.ID, ""), false},
	} {
		if got := visible(ctx, &Principal{UserID: li.ID, Role: user.RoleViewer}, tc.scope, authz.HostsRead); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
		if !visible(ctx, &Principal{UserID: admin.ID, Role: user.RoleAdmin}, tc.scope, authz.HostsRead) {
			t.Errorf("%s: not for the admin", name)
		}
	}
}

type scopesOf []NotifyScope

func (s *scopesOf) Publish(scope NotifyScope, _ string, _ any) { *s = append(*s, scope) }

// What somebody does to a host is told to those who may see it.
func TestHostActNotifier_IsAboutItsHost(t *testing.T) {
	var got scopesOf
	HostActNotifier(&got)(operations.HostAct{ProjectID: "p", HostID: "h"})
	if len(got) != 1 || got[0] != HostScope("p", "h") {
		t.Fatalf("%+v", got)
	}
}
