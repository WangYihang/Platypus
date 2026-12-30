package operations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func (f *fixture) hostUserRole(t *testing.T, slug, hostUser string, perms ...string) {
	t.Helper()
	now := time.Now().UTC()
	r := &storage.Role{Slug: slug, Name: slug, IsProject: true, HostUser: hostUser, CreatedAt: now, UpdatedAt: now}
	if err := f.db.Roles().Create(t.Context(), r, perms); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) member(t *testing.T, name, global, project string) *Caller {
	t.Helper()
	u := &user.User{ID: "u-" + name, Username: name, PasswordHash: "x", Role: user.Role(global), CreatedAt: time.Now().UTC()}
	if err := f.db.Users().Create(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(t.Context(), "A", u.ID, user.Role(project)); err != nil {
		t.Fatal(err)
	}
	return justConfirmed(t, f.db, &Caller{UserID: u.ID, Username: name, Role: u.Role, Origin: OriginREST})
}

// As whom somebody works on a host, by role and permission.
func TestAuthorizeSaysAsWhom(t *testing.T) {
	f := newFixture(t)
	f.hostUserRole(t, "deployer", "deploy", "hosts:exec", "hosts:read", "files:read", "plugins:manage")
	li := f.member(t, "li", "viewer", "deployer")
	az, inA := authz.New(f.db), authz.Resource{ProjectID: "A"}
	for _, c := range []struct {
		who    *Caller
		action authz.Action
		name   string
		no     bool
	}{
		{li, authz.HostsExec, "deploy", false},
		{li, authz.FilesRead, "deploy", false},
		{li, authz.HostsRead, "", false},
		{li, authz.PluginsManage, "", true},
		{li, authz.FilesWrite, "", true},
		{f.callers["admin"], authz.HostsExec, "", false},
		{f.callers["admin"], authz.PluginsManage, "", false},
		{f.callers["global-admin"], authz.HostsExec, "", false},
		{f.callers["viewer"], authz.HostsExec, "", true},
	} {
		as, err := az.Authorize(t.Context(), &c.who.Principal, c.action, inA)
		if (err != nil) != c.no || as.As.Name() != c.name || as.As.Decided() == c.no {
			t.Errorf("%s, %s: as %+v, %v", c.who.Username, c.action, as, err)
		}
	}
	// The global admin stays one, also as a member with such a role.
	root := f.callers["global-admin"]
	if err := f.db.Projects().AddMember(t.Context(), "A", root.UserID, "deployer"); err != nil {
		t.Fatal(err)
	}
	if as, err := az.Authorize(t.Context(), &root.Principal, authz.HostsExec, inA); err != nil || as.As != authz.AsAgent() {
		t.Errorf("global admin: %+v, %v", as, err)
	}
	// A token cannot be made for what does not count.
	held, err := az.HeldPermissions(t.Context(), &li.Principal)
	if err != nil || strings.Contains(strings.Join(held, " "), "plugins:manage") || !strings.Contains(strings.Join(held, " "), "hosts:exec") {
		t.Errorf("held: %v, %v", held, err)
	}
}

// Somebody with a user of the hosts cannot give anybody, themself included, a
// role with another one or with the user of the agent.
func TestOnlyTheSameHostUserIsGiven(t *testing.T) {
	f := newFixture(t)
	perms := []string{"hosts:exec", "hosts:read", "projects:read", "projects:settings"}
	f.hostUserRole(t, "deployer", "deploy", perms...)
	f.hostUserRole(t, "deployer-too", "deploy", "hosts:exec", "hosts:read")
	f.hostUserRole(t, "postgres", "postgres", "hosts:exec")
	f.hostUserRole(t, "as-agent", "", "hosts:exec")
	f.hostUserRole(t, "reader", "", "hosts:read")
	f.hostUserRole(t, "named-reader", "postgres", "hosts:read") // the name does nothing
	li, wang := f.member(t, "li", "viewer", "deployer"), f.member(t, "wang", "viewer", "reader")
	agent := f.member(t, "agent", "viewer", "as-agent")
	give := func(who *Caller, to *Caller, role string) error {
		_, err := f.svc.AddMember.Do(t.Context(), who, &AddMemberRequest{Project: "A", UserID: to.UserID, Role: role})
		return err
	}
	for role, ok := range map[string]bool{
		"deployer": true, "deployer-too": true, "reader": true, "named-reader": true, "postgres": false, "as-agent": false,
	} {
		if err := give(li, wang, role); (err == nil) != ok || (!ok && !authz.IsHostUser(err)) {
			t.Errorf("%s: %v", role, err)
		}
	}
	if err := give(li, li, "as-agent"); !authz.IsHostUser(err) {
		t.Errorf("themself: %v", err)
	}
	// Nor take it from somebody.
	if err := give(li, agent, "reader"); !authz.IsHostUser(err) {
		t.Errorf("demoted a member who works as the agent: %v", err)
	}
	if _, err := f.svc.RemoveMember.Do(t.Context(), li, &RemoveMemberRequest{Project: "A", UserID: agent.UserID}); !authz.IsHostUser(err) {
		t.Errorf("removed a member who works as the agent: %v", err)
	}
	admin := justConfirmed(t, f.db, f.callers["admin"])
	for _, role := range []string{"deployer", "postgres", "as-agent"} {
		if err := give(admin, wang, role); err != nil {
			t.Errorf("an admin gives %s: %v", role, err)
		}
	}
}

// The same for the role itself, for somebody who may edit roles on the server
// and has a user of the hosts in a project where the role is used.
func TestHostUserOfARoleInUse(t *testing.T) {
	f := newFixture(t)
	now := time.Now().UTC()
	if err := f.db.Roles().Create(t.Context(), &storage.Role{Slug: "editor", Name: "editor", IsGlobal: true, CreatedAt: now, UpdatedAt: now},
		[]string{"admin:roles", "hosts:exec", "hosts:read"}); err != nil {
		t.Fatal(err)
	}
	f.hostUserRole(t, "deployer", "deploy", "hosts:exec", "hosts:read")
	f.hostUserRole(t, "unused", "deploy", "hosts:exec")
	li := f.member(t, "li", "editor", "deployer")
	none, other, exec := "", "postgres", []string{"hosts:exec"}
	edit := func(who *Caller, req UpdateRoleRequest) error {
		_, err := f.svc.UpdateRole.Do(t.Context(), who, &req)
		return err
	}
	for name, req := range map[string]UpdateRoleRequest{
		"no user": {Slug: "deployer", HostUser: &none}, "another": {Slug: "deployer", HostUser: &other},
		"no user, with permissions": {Slug: "deployer", HostUser: &none, Permissions: &exec},
	} {
		if err := edit(li, req); !authz.IsHostUser(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := edit(li, UpdateRoleRequest{Slug: "deployer", Permissions: &exec}); err != nil {
		t.Errorf("fewer permissions: %v", err)
	}
	if err := edit(li, UpdateRoleRequest{Slug: "unused", HostUser: &other}); err != nil {
		t.Errorf("a role that nobody has: %v", err)
	}
	check, err := f.svc.CheckAccess.Do(t.Context(), li, &CheckAccessRequest{Role: "deployer", Text: []byte(
		`{"version":1,"kind":"role","slug":"deployer","name":"deployer","is_project":true,"permissions":["hosts:exec"]}`)})
	if err != nil || len(check.Problems) != 1 || check.Problems[0].Path != "/host_user" || check.Problems[0].Code != accessdoc.CodeRefused {
		t.Errorf("the check of the document: %+v, %v", check, err)
	}
	if err := edit(justConfirmed(t, f.db, f.callers["global-admin"]), UpdateRoleRequest{Slug: "deployer", HostUser: &none}); err != nil {
		t.Errorf("a global admin: %v", err)
	}
}

func TestWhichRolesTakeAHostUser(t *testing.T) {
	f := newFixture(t)
	root, yes := f.callers["global-admin"], true
	create := func(req CreateRoleRequest) (*RoleRow, error) {
		req.Name, req.Permissions = "D", []string{"hosts:exec"}
		return f.svc.CreateRole.Do(t.Context(), root, &req)
	}
	for name, req := range map[string]CreateRoleRequest{
		"a number": {Slug: "a", IsProject: true, HostUser: "0"}, "an option": {Slug: "b", IsProject: true, HostUser: "-u"},
		"on the server": {Slug: "c", IsGlobal: true, HostUser: "deploy"}, "both": {Slug: "d", IsGlobal: true, IsProject: true, HostUser: "deploy"},
	} {
		if _, err := create(req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := create(CreateRoleRequest{Slug: "deployer", IsProject: true, HostUser: "deploy"})
	if err != nil || got.Role.HostUser != "deploy" {
		t.Fatal(got, err)
	}
	deploy := "deploy"
	for name, req := range map[string]UpdateRoleRequest{
		"a builtin role": {Slug: "operator", HostUser: &deploy}, "made global": {Slug: "deployer", IsGlobal: &yes},
	} {
		if _, err := f.svc.UpdateRole.Do(t.Context(), root, &req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	kept, err := f.svc.UpdateRole.Do(t.Context(), root, &UpdateRoleRequest{Slug: "deployer", IsProject: &yes})
	if err != nil || kept.Role.HostUser != "deploy" {
		t.Errorf("another edit: %+v, %v", kept, err)
	}
}

// A call that was allowed as one user does not go on as another, and what is
// open ends.
func TestAChangedHostUserEndsTheAccess(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		ctx := t.Context()
		l.hostUserRole(t, "deployer", "", "hosts:exec", "hosts:read")
		li := l.signedIn(t, "li", "viewer", "deployer")
		rename := func(to string) {
			t.Helper()
			err := l.db.Roles().Edit(ctx, storage.RoleEdit{Slug: "deployer", AdminPerm: "projects:settings",
				Held: func(_, _ *storage.Role) error { return nil }, Change: func(r *storage.Role) error { r.HostUser = to; return nil }})
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, change := range [][2]string{{"", "deploy"}, {"deploy", ""}, {"deploy", "www"}} {
			rename(change[0])
			c := &Call{Spec: &Spec{Action: authz.HostsExec, HostUser: HostUserNoHost}, Caller: li, Request: &TerminalRequest{HostTarget: HostTarget{Project: "A", Host: l.hostA.ID}}}
			if err := l.svc.authorize(ctx, c); err != nil || c.As.Name() != change[0] {
				t.Fatalf("%v: as %+v, %v", change, c.As, err)
			}
			access, writes := l.svc.newHostAccess(c, ""), l.svc.checkWrites(ctx, c)
			if err := errors.Join(access.check(ctx), l.svc.mayAct(writes)); err != nil {
				t.Errorf("%v: before the change: %v", change, err)
			}
			rename(change[1])
			if err := access.check(ctx); !errors.Is(err, ErrAccessEnded) {
				t.Errorf("%v: an open terminal goes on: %v", change, err)
			}
			if err := l.svc.mayAct(writes); KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%v: the call goes on: %v", change, err)
			}
		}
	})
}

// An operation that says nothing about users of the hosts is refused.
func TestOperationsRefuseAHostUserByDefault(t *testing.T) {
	f := newFixture(t)
	f.hostUserRole(t, "deployer", "deploy", "hosts:exec", "hosts:read")
	li, ran := f.member(t, "li", "viewer", "deployer"), 0
	run := func(context.Context, *Call, *TerminalRequest) (*Done, error) { ran++; return &Done{}, nil }
	req := &TerminalRequest{HostTarget: HostTarget{Project: "A", Host: f.hostA.ID}}
	if _, err := define(f.svc, Spec{Name: "says_nothing", Action: authz.HostsExec, Reach: ReachHost}, run).Do(t.Context(), li, req); !authz.IsHostUser(err) || ran != 0 {
		t.Errorf("without a rule: %v, ran %d times", err, ran)
	}
	if _, err := define(f.svc, Spec{Name: "reads", Action: authz.HostsRead, Reach: ReachHost}, run).Do(t.Context(), li, req); err != nil || ran != 1 {
		t.Errorf("another permission: %v, ran %d times", err, ran)
	}
}
