package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// No access token of any kind changes its owner's account, not even with
// admin:users. It may still look, manage other users, and end itself.
func TestTokensDoNotChangeTheirOwnersAccount(t *testing.T) {
	f := newAdminFixture(t)
	ctx, s := context.Background(), f.svc
	now := time.Now().UTC()
	root := f.callers["global-admin"]
	tokens := f.db.AuthTokens()
	err := tokens.CreateSession(ctx, &storage.UserSession{TokenID: "s1", SecretHash: []byte("x"), UserID: root.UserID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	// tok-1 is the token that calls.
	for _, id := range []string{"p1", "tok-1"} {
		if err := tokens.CreatePAT(ctx, &storage.PAT{TokenID: id, SecretHash: []byte("x"), UserID: root.UserID, Name: id, Scopes: []string{"admin:users"}, Projects: storage.TokenProjects{All: true}, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	pw, admin := "correct-horse-battery", string(user.RoleAdmin)
	changes := map[string]func(c *Caller) error{
		"revoke_auth_session": func(c *Caller) error {
			_, err := s.RevokeAuthSession.Do(ctx, c, &AuthSessionRequest{SessionID: "s1"})
			return err
		},
		"revoke_pat":     func(c *Caller) error { _, err := s.RevokePAT.Do(ctx, c, &PATRequest{TokenID: "p1"}); return err },
		"revoke nothing": func(c *Caller) error { _, err := s.RevokePAT.Do(ctx, c, &PATRequest{TokenID: "nope"}); return err },
		"issue_pat":      func(c *Caller) error { _, err := s.IssuePAT.Do(ctx, c, &IssuePATRequest{Name: "n"}); return err },
		"change_password": func(c *Caller) error {
			_, err := s.ChangePassword.Do(ctx, c, &ChangePasswordRequest{OldPassword: "x", NewPassword: pw})
			return err
		},
		"update_user, password": func(c *Caller) error {
			_, err := s.UpdateUser.Do(ctx, c, &UpdateUserRequest{UserID: root.UserID, Password: &pw})
			return err
		},
		"update_user, role": func(c *Caller) error {
			_, err := s.UpdateUser.Do(ctx, c, &UpdateUserRequest{UserID: root.UserID, Role: &admin})
			return err
		},
		"delete_user": func(c *Caller) error {
			_, err := s.DeleteUser.Do(ctx, c, &DeleteUserRequest{UserID: root.UserID})
			return err
		},
	}
	kinds := map[string]*Caller{
		"scopes everywhere":    patCaller(root, authz.ScopesEverywhere, OriginREST, "admin:users"),
		"scopes over MCP only": patCaller(root, authz.ScopesMCPOnly, OriginREST, "admin:users"),
		"no scopes":            patCaller(root, authz.ScopesNone, OriginREST),
	}
	for kind, c := range kinds {
		for name, change := range changes {
			if err := change(c); KindOf(err) != apierror.CodeSessionRequired {
				t.Errorf("%s with a token, %s: %v", name, kind, err)
			}
		}
		if _, err := s.ListAuthSessions.Do(ctx, c, nil); err != nil {
			t.Errorf("list sessions, %s: %v", kind, err)
		}
		if _, err := s.ListPATs.Do(ctx, c, &ListPATsRequest{}); err != nil {
			t.Errorf("list tokens, %s: %v", kind, err)
		}
		if _, err := s.UpdateUser.Do(ctx, c, &UpdateUserRequest{UserID: "u-target", Password: &pw}); err != nil {
			t.Errorf("another user's password, %s: %v", kind, err)
		}
	}
	if sess, err := tokens.GetSession(ctx, "s1"); err != nil || sess.Revoked {
		t.Errorf("the session after refused calls: %+v, %v", sess, err)
	}
	for _, id := range []string{"p1", "tok-1"} {
		if p, err := tokens.GetPAT(ctx, id); err != nil || p.Revoked {
			t.Errorf("%s after refused calls: %+v, %v", id, p, err)
		}
	}
	// The same calls work in a session.
	for _, name := range []string{"revoke_auth_session", "revoke_pat", "issue_pat"} {
		if err := changes[name](root); err != nil {
			t.Errorf("%s in a session: %v", name, err)
		}
	}
}

// Logout with an access token ends that token and nothing else.
func TestATokenEndsItself(t *testing.T) {
	for _, mode := range []authz.ScopeMode{authz.ScopesEverywhere, authz.ScopesMCPOnly, authz.ScopesNone} {
		f := newAdminFixture(t)
		ctx, now := context.Background(), time.Now().UTC()
		root, tokens := f.callers["global-admin"], f.db.AuthTokens()
		if err := tokens.CreateSession(ctx, &storage.UserSession{TokenID: "s1", SecretHash: []byte("x"), UserID: root.UserID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"p1", "tok-1"} {
			if err := tokens.CreatePAT(ctx, &storage.PAT{TokenID: id, SecretHash: []byte("x"), UserID: root.UserID, Name: id, Scopes: []string{"hosts:read"}, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := f.svc.Logout.Do(ctx, patCaller(root, mode, OriginREST), nil); err != nil {
			t.Fatalf("mode %v: %v", mode, err)
		}
		for id, ended := range map[string]bool{"p1": false, "tok-1": true} {
			if p, err := tokens.GetPAT(ctx, id); err != nil || p.Revoked != ended {
				t.Errorf("mode %v: %s: %+v, %v", mode, id, p, err)
			}
		}
		if sess, err := tokens.GetSession(ctx, "s1"); err != nil || sess.Revoked {
			t.Errorf("mode %v: the session: %+v, %v", mode, sess, err)
		}
	}
}
