package operations

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Using a link. The secret is the only credential, and it gives no session:
// signing in afterwards asks for the second factor as ever.

// LookAtLinkRequest asks what a link is for. That does not use it up.
type LookAtLinkRequest struct{ Secret string }

func (*LookAtLinkRequest) scope() Scope { return Scope{} }

// UseInvitationRequest creates the account of an invitation.
type UseInvitationRequest struct {
	Secret   string
	Username string
	Password string
}

func (*UseInvitationRequest) scope() Scope { return Scope{} }

// UsePasswordLinkRequest sets the password that a link is for.
type UsePasswordLinkRequest struct {
	Secret   string
	Password string
}

func (*UsePasswordLinkRequest) scope() Scope { return Scope{} }

// errDeadLink is the same whatever is wrong, so it tells nothing.
func errDeadLink() error {
	return Errorf(apierror.CodeNotFound, "this link does not work: it was used, taken back or is too old. Ask for a new one")
}

// openLink is the link of secret if it would still work, with what an
// invitation gives. A wrong one counts against the address. The caller calls
// end when the request is done.
func (s *Service) openLink(ctx context.Context, c *Call, secret string, invitation, asking bool) (l *storage.AccountLink, gives []storage.Membership, end func(LoginOutcome), err error) {
	finish, retryAfter := beginAttempt(ctx, s.passwordThrottle, c.Caller.IP, "link from "+c.Caller.IP)
	if finish == nil {
		s.refusedByAddress(c, "rate limit exceeded")
		return nil, nil, nil, &Error{Kind: apierror.CodeRateLimited, Msg: "too many wrong links or names — wait a moment and try again", RetryAfter: retryAfter}
	}
	defer func() {
		if err != nil {
			finish(LoginUnchecked)
		}
	}()
	dead := func(why string) error {
		finish(LoginFailed)
		s.refusedByAddress(c, why)
		return errDeadLink()
	}
	id, raw, err := optoken.Parse(secret, optoken.AccountLinkPrefix)
	if err != nil {
		return nil, nil, nil, dead("wrong link")
	}
	l, err = s.db.AccountLinks().Get(ctx, id, s.now())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil, nil, dead("wrong link")
	}
	if err != nil {
		return nil, nil, nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup link", Err: err}
	}
	if !optoken.Equal(optoken.Hash(raw), l.SecretHash) || (!asking && invitation != (l.UserID == "")) {
		return nil, nil, nil, dead("wrong link")
	}
	c.setMeta("link", l.ID)
	c.setMeta("link_by", l.MadeBy)
	gives, err = s.mayStillGive(ctx, l, asking)
	var no *brokenLink
	if errors.As(err, &no) {
		return nil, nil, nil, dead(no.Error())
	}
	return l, gives, finish, err
}

func (s *Service) lookAtLink(ctx context.Context, c *Call, req *LookAtLinkRequest) (*AccountLinkView, error) {
	l, _, end, err := s.openLink(ctx, c, req.Secret, false, true)
	if err != nil {
		return nil, err
	}
	defer end(LoginUnchecked)
	return s.viewLink(ctx, l)
}

func (s *Service) useInvitation(ctx context.Context, c *Call, req *UseInvitationRequest) (*UserRow, error) {
	l, gives, end, err := s.openLink(ctx, c, req.Secret, true, false)
	if err != nil {
		return nil, err
	}
	defer end(LoginUnchecked)
	name, err := NewUserName(req.Username)
	if err != nil {
		return nil, err
	}
	hashed, err := user.HashPassword(req.Password)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	u := &user.User{ID: uuid.NewString(), Username: name, PasswordHash: hashed, Role: user.Role(l.Role), CreatedAt: time.Now().UTC()}
	err = s.db.AccountLinks().UseInvitation(ctx, l, s.now(), u, noAdministrator, gives...)
	if storage.IsUniqueViolation(err) {
		end(LoginFailed) // or it would be a way to try names
		return nil, Errorf(apierror.CodeAlreadyExists, "username already exists")
	}
	if err := linkUsed(err, "create user"); err != nil {
		return nil, err
	}
	c.setActorUser(u.ID)
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	c.setMeta("role", string(u.Role))
	if len(gives) > 0 {
		c.setMeta("projects", projectRoles(gives))
	}
	for _, m := range gives {
		s.recordNewMember(c, u, m)
	}
	return &UserRow{User: u}, nil
}

func (s *Service) usePasswordLink(ctx context.Context, c *Call, req *UsePasswordLinkRequest) (*UserRow, error) {
	l, _, end, err := s.openLink(ctx, c, req.Secret, false, false)
	if err != nil {
		return nil, err
	}
	defer end(LoginUnchecked)
	u, err := s.db.Users().GetByID(ctx, l.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	hashed, err := user.HashPassword(req.Password)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	if err := linkUsed(s.db.AccountLinks().UseForPassword(ctx, l, s.now(), hashed, roleCheck(l.Confirmed)), "update password"); err != nil {
		return nil, err
	}
	c.setActorUser(u.ID)
	c.setMeta("password_changed", true)
	return &UserRow{User: u}, s.endAccess(ctx, c, u.ID, u.ID, "new password by a link")
}

// linkUsed is the answer to err of the transaction that uses a link: another
// request was faster, or a role changed in between.
func linkUsed(err error, msg string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, storage.ErrNotFound), errors.Is(err, errUnconfirmed):
		return errDeadLink()
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}
