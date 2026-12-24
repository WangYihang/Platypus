package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// lateChange is a service whose calls run between after they were authorized
// and before they write.
type lateChange struct {
	*fixture
	between func()
}

func (l *lateChange) signedIn(t *testing.T, id string, role, project user.Role) *Caller {
	t.Helper()
	ctx, now := t.Context(), time.Now().UTC()
	fine := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	fine(l.db.Users().Create(ctx, &user.User{ID: id, Username: id, PasswordHash: storagetest.PasswordHash(), Role: role, CreatedAt: now}))
	if project != "" {
		fine(l.db.Projects().AddMember(ctx, "A", id, project))
	}
	fine(l.db.AuthTokens().CreateSession(ctx, &storage.UserSession{
		TokenID: "ses_" + id, SecretHash: []byte("x"), UserID: id, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
	}))
	return &Caller{UserID: id, Username: id, Role: role, TokenID: "ses_" + id, Origin: OriginREST}
}

func onBothDatabases(t *testing.T, test func(*testing.T, *lateChange)) {
	t.Helper()
	for name, open := range map[string]func(*testing.T) (*storage.DB, error){
		"sqlite":   func(*testing.T) (*storage.DB, error) { return storage.Open(":memory:") },
		"postgres": func(t *testing.T) (*storage.DB, error) { return storage.OpenURL(pgtest.NewDatabase(t, "")) },
	} {
		t.Run(name, func(t *testing.T) {
			if name == "postgres" && pgtest.Skipped() {
				t.Skip("without PostgreSQL")
			}
			db, err := open(t)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			l := &lateChange{fixture: newFixtureOn(t, db)}
			l.svc.specs = nil
			l.svc.chain = append(l.svc.chain, Interceptor{Name: "between", Wrap: func(next Handler) Handler {
				return func(ctx context.Context, c *Call) (any, error) {
					if l.between != nil {
						l.between()
					}
					return next(ctx, c)
				}
			}})
			l.svc.registerProjectAdmin()
			l.svc.registerUsers()
			l.svc.registerRoles()
			l.svc.registerAccountLinks()
			test(t, l)
		})
	}
}

// A caller who loses the right between the authorization and the write does
// not write.
func TestTheRightIsReadAgainWithTheWrite(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		s, ctx, db := l.svc, t.Context(), l.db
		now := time.Now().UTC()
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(db.Roles().Create(ctx, &storage.Role{Slug: "keeper", Name: "keeper", IsGlobal: true, CreatedAt: now, UpdatedAt: now},
			[]string{string(authz.AdminUsers), string(authz.AdminRoles), "hosts:read"}))
		check(db.Roles().Create(ctx, &storage.Role{Slug: "spare", Name: "spare", IsProject: true, CreatedAt: now, UpdatedAt: now}, nil))
		for _, bare := range []string{"bare", "other"} {
			check(db.Roles().Create(ctx, &storage.Role{Slug: bare, Name: bare, IsGlobal: true, CreatedAt: now, UpdatedAt: now}, nil))
		}
		l.signedIn(t, "plain", "other", "")
		l.signedIn(t, "target", "other", "")

		lead := l.signedIn(t, "lead", user.RoleViewer, user.RoleAdmin)
		outOfProject := func() { check(db.Projects().RemoveMember(ctx, "A", "lead")) }
		viewerThere := func() { check(db.Projects().AddMember(ctx, "A", "lead", user.RoleViewer)) }
		again := func() { check(db.Projects().AddMember(ctx, "A", "lead", user.RoleAdmin)) }

		keeper := l.signedIn(t, "keeper", "keeper", "")
		demoted := func() { check(db.Users().UpdateRole(ctx, "keeper", "bare", nil)) }
		keeps := func() { check(db.Users().UpdateRole(ctx, "keeper", "keeper", nil)) }

		role, password, perms := "bare", "long enough", []string{"hosts:read"}
		add := func(user, name string) func(*Caller) error {
			return func(c *Caller) error {
				_, err := s.AddMember.Do(ctx, c, &AddMemberRequest{Project: "A", UserID: user, Username: name, Role: "viewer"})
				return err
			}
		}
		for _, tc := range []struct {
			name       string
			caller     *Caller
			lose, back func()
			write      func(*Caller) error
		}{
			{"put themself back", lead, outOfProject, again, add("lead", "")},
			{"add", lead, outOfProject, again, add("u-outsider", "")},
			{"add by name", lead, viewerThere, again, add("", "plain")},
			{"change", lead, viewerThere, again, add("u-a-operator", "")},
			{"remove", lead, viewerThere, again, func(c *Caller) error {
				_, err := s.RemoveMember.Do(ctx, c, &RemoveMemberRequest{Project: "A", UserID: "u-a-viewer"})
				return err
			}},
			{"new user", keeper, demoted, keeps, func(c *Caller) error {
				_, err := s.CreateUser.Do(ctx, c, &CreateUserRequest{Username: "new", Password: password, Role: role})
				return err
			}},
			{"role of a user", keeper, demoted, keeps, func(c *Caller) error {
				_, err := s.UpdateUser.Do(ctx, c, &UpdateUserRequest{UserID: "target", Role: &role})
				return err
			}},
			{"password of a user", keeper, demoted, keeps, func(c *Caller) error {
				_, err := s.UpdateUser.Do(ctx, c, &UpdateUserRequest{UserID: "target", Password: &password})
				return err
			}},
			{"new role", keeper, demoted, keeps, func(c *Caller) error {
				_, err := s.CreateRole.Do(ctx, c, &CreateRoleRequest{Slug: "new", Name: "new", IsProject: true, Permissions: perms})
				return err
			}},
			{"edit a role", keeper, demoted, keeps, func(c *Caller) error {
				_, err := s.UpdateRole.Do(ctx, c, &UpdateRoleRequest{Slug: "spare", Permissions: &perms})
				return err
			}},
		} {
			tc.back()
			l.between = tc.lose
			if err := tc.write(tc.caller); KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s without the right: %v", tc.name, err)
			}
			l.between = nil
			tc.back()
			if err := tc.write(tc.caller); err != nil {
				t.Errorf("%s with the right: %v", tc.name, err)
			}
		}
	})
}

// A new user's memberships need the right in each project, at the write too.
func TestMembershipsOfANewUserAreReadAgain(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		ctx := t.Context()
		caller := l.signedIn(t, "lead", user.RoleViewer, user.RoleAdmin)
		c := &Call{Spec: &Spec{Action: authz.Authenticated}, Caller: caller}
		members, err := l.svc.newMemberships(ctx, c, []ProjectRole{{Project: "A", Role: "operator"}})
		if err != nil {
			t.Fatal(err)
		}
		write := func(name string) error {
			u := &user.User{ID: name, Username: name, PasswordHash: "x", Role: user.RoleViewer, CreatedAt: time.Now()}
			return l.db.Users().CreateIf(l.svc.checkWrites(ctx, c), u, nil, members...)
		}
		if err := write("first"); err != nil {
			t.Error(err)
		}
		if err := l.db.Projects().AddMember(ctx, "A", "lead", user.RoleViewer); err != nil {
			t.Fatal(err)
		}
		if err := write("second"); KindOf(err) != apierror.CodeForbidden {
			t.Errorf("without the right: %v", err)
		}
	})
}

// endsIn gives lead's access to project A an end, from now.
func (l *lateChange) endsIn(t *testing.T, d time.Duration) {
	t.Helper()
	if _, err := l.db.ExecContext(t.Context(), `UPDATE project_members SET ends_at = ? WHERE user_id = 'lead'`, time.Now().Add(d).UnixMilli()); err != nil {
		t.Fatal(err)
	}
}

// Access that ends between the authorization and the write gives nothing any
// more, nor what lasts longer than an end that it got meanwhile.
func TestTheEndOfAccessIsReadAgainWithTheWrite(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		s, ctx := l.svc, t.Context()
		now := time.Now().UTC()
		viewer, err := l.db.Roles().Get(ctx, "viewer")
		if err != nil {
			t.Fatal(err)
		}
		if err := l.db.Roles().Create(ctx, &storage.Role{Slug: "keeper", Name: "keeper", IsGlobal: true, CreatedAt: now, UpdatedAt: now},
			append(viewer.Permissions, string(authz.AdminUsers))); err != nil {
			t.Fatal(err)
		}
		lead := l.signedIn(t, "lead", "keeper", user.RoleAdmin)
		projects := []ProjectRole{{Project: "A", Role: "viewer"}}
		for _, tc := range []struct {
			name  string
			write func() error
		}{
			{"add", func() error {
				_, err := s.AddMember.Do(ctx, lead, &AddMemberRequest{Project: "A", UserID: "u-outsider", Role: "viewer"})
				return err
			}},
			{"new user", func() error {
				_, err := s.CreateUser.Do(ctx, lead, &CreateUserRequest{Username: "new", Password: "long enough", Role: "viewer", Projects: projects})
				return err
			}},
			{"invite", func() error {
				_, err := s.CreateInvitation.Do(ctx, lead, &CreateInvitationRequest{Recipient: "Ann", Role: "viewer", Projects: projects})
				return err
			}},
		} {
			for _, end := range []time.Duration{-time.Second, time.Hour} {
				l.between = func() { l.endsIn(t, end) }
				if err := tc.write(); KindOf(err) != apierror.CodeForbidden {
					t.Errorf("%s, access ends in %s: %v", tc.name, end, err)
				}
				if _, err := l.db.ExecContext(ctx, `UPDATE project_members SET ends_at = 0`); err != nil {
					t.Fatal(err)
				}
			}
			l.between = nil
			if err := tc.write(); err != nil {
				t.Errorf("%s with access: %v", tc.name, err)
			}
		}
	})
}

// A link that passed its check gives nothing when the access of its maker ends
// before the write, and stays unused.
func TestTheRightOfTheMakerIsReadAgainWithTheUse(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		s, ctx := l.svc, t.Context()
		maker := l.signedIn(t, "boss", user.RoleAdmin, "")
		made, err := s.CreateInvitation.Do(ctx, maker, &CreateInvitationRequest{Recipient: "Ann", Role: "viewer", Projects: []ProjectRole{{Project: "A", Role: "viewer"}}})
		if err != nil {
			t.Fatal(err)
		}
		gives, c, err := s.mayStillGive(ctx, made.Link, false)
		if err != nil {
			t.Fatal(err)
		}
		use := func() error {
			u := &user.User{ID: "ann", Username: "ann", PasswordHash: "x", Role: user.RoleViewer, CreatedAt: time.Now()}
			return linkUsed(l.db.AccountLinks().UseInvitation(s.checkRights(ctx, c), made.Link, time.Now(), u, noAdministrator, gives...), "use")
		}
		for _, role := range []string{"viewer", "admin"} {
			if _, err := l.db.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = 'boss'`, role); err != nil {
				t.Fatal(err)
			}
			if err := use(); (err == nil) != (role == "admin") || (err != nil && KindOf(err) != apierror.CodeNotFound) {
				t.Errorf("the maker is %s: %v", role, err)
			}
		}
	})
}

// Whoever gives up their own role may set their password in the same call.
func TestOwnRoleAndPasswordInOneCall(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		caller := l.signedIn(t, "boss", user.RoleAdmin, "")
		role, password := "viewer", "long enough"
		_, err := l.svc.UpdateUser.Do(t.Context(), caller, &UpdateUserRequest{UserID: "boss", Role: &role, Password: &password, Proof: Proof{AccountPassword: storagetest.Password}})
		if err != nil {
			t.Fatal(err)
		}
	})
}
