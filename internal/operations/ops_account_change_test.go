package operations

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/signin"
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
	for _, id := range []string{"s1", "s2"} {
		if err := tokens.CreateSession(ctx, &storage.UserSession{TokenID: id, SecretHash: []byte("x"), UserID: root.UserID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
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
		"new_pat_secret": func(c *Caller) error {
			_, err := s.NewPATSecret.Do(ctx, c, &NewPATSecretRequest{TokenID: "p1"})
			return err
		},
		"end_old_pat_secret": func(c *Caller) error { _, err := s.EndOldPATSecret.Do(ctx, c, &PATRequest{TokenID: "p1"}); return err },
		"issue_pat":          func(c *Caller) error { _, err := s.IssuePAT.Do(ctx, c, &IssuePATRequest{Name: "n"}); return err },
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
		"over REST": patCaller(root, OriginREST, "admin:users"),
		"over MCP":  patCaller(root, OriginMCP, "admin:users"),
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
	// The same calls work in a session, of somebody who has just said who they are.
	root.TokenID = "s2"
	state, err := f.db.Users().ProofState(ctx, root.UserID)
	if err != nil {
		t.Fatal(err)
	}
	root.Confirmation, _, _ = confirmation.New(confirmation.Of{Session: root.TokenID, State: state}, "password", time.Now())
	for _, name := range []string{"revoke_auth_session", "new_pat_secret", "end_old_pat_secret", "revoke_pat", "issue_pat"} {
		if err := changes[name](root); err != nil {
			t.Errorf("%s in a session: %v", name, err)
		}
	}
}

// Work that somebody left behind asks for their access as well.
func TestStoredCallerWithoutAccess(t *testing.T) {
	f := newAdminFixture(t)
	t.Cleanup(func() { signin.Use(signin.Hooks{}) })
	down := errors.New("a table is gone")
	for _, answer := range []error{nil, &signin.Refused{Msg: "said no"}, down} {
		signin.Use(signin.Hooks{Access: func(context.Context, *storage.DB, string) error { return answer }})
		c, err := storedCaller(t.Context(), f.db, f.callers["global-admin"].UserID, "", OriginMCP)
		_, denied := errors.AsType[*authz.Denied](err)
		if (c != nil) != (answer == nil) || (err != nil) != (answer != nil) || denied != (answer != nil && !errors.Is(answer, down)) {
			t.Errorf("%v: %+v, %v", answer, c, err)
		}
	}
}
