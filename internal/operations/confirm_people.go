package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Who can sign in, and with which rights, outlives a session as a token does. So
// a session that gives somebody access asks who is there: a new account, an
// invitation, a new password, more rights, and the end of a second factor. The
// receipt of confirm counts for these, so that several people in a row take one
// answer. An administrator is asked for each time, see withConfirmation. A
// program with a token is not asked. See docs/design/confirm-identity.md.

// ReceiptWanted is the cause of a refusal that a receipt of confirm_identity
// ends. Without it, a confirmation_required takes the proof in the request.
type ReceiptWanted struct{}

func (*ReceiptWanted) Error() string { return "no receipt" }

func errReceiptWanted() error {
	return &Error{Kind: apierror.CodeConfirmationRequired, Err: &ReceiptWanted{},
		Msg: "this takes your password or passkey again: send it to /api/v1/account/confirm, and the answer along in " + confirmation.Header}
}

// mayChange is whom a caller may change after what they have answered.
type mayChange int

const (
	mayNobody mayChange = iota
	mayOthers           // everybody but administrators
	mayAll
)

var errUnasked = errors.New("operations: this gives somebody access")

// asks reports whether err wants an answer of the caller.
func asks(err error) bool { return errors.Is(err, errUnasked) || errors.Is(err, errUnconfirmed) }

// roleCheck is what the storage asks about the role of the one who is changed.
func roleCheck(may mayChange) storage.RoleCheck {
	if may == mayAll {
		return nil
	}
	return func(role *storage.Role) error {
		if err := noAdministrator(role); err != nil {
			return err
		}
		if may == mayNobody {
			return errUnasked
		}
		return nil
	}
}

// newRoleCheck is roleCheck for another role, which sees the old one first:
// fewer rights are not asked for.
func newRoleCheck(may mayChange) storage.RoleCheck {
	if may != mayNobody {
		return roleCheck(may)
	}
	var before *storage.Role
	return func(role *storage.Role) error {
		if err := noAdministrator(role); err != nil {
			return err
		}
		if before == nil {
			before = role
			return nil
		}
		return unaskedIf(widerRole(before, role))
	}
}

func unaskedIf(wider bool) error {
	if wider {
		return errUnasked
	}
	return nil
}

// widerRole reports whether after allows something that before does not. Another
// user on the hosts can be a more powerful one.
func widerRole(before, after *storage.Role) bool {
	more, _ := listChanges(before.Permissions, after.Permissions)
	return len(more) > 0 || before.HostUser != "" && before.HostUser != after.HostUser
}

func widerMember(before, after *storage.MemberRights) error {
	return unaskedIf(before == nil || widerRole(before.Role, after.Role) ||
		!before.EndsAt.IsZero() && (after.EndsAt.IsZero() || after.EndsAt.After(before.EndsAt)) ||
		!after.Hosts.Within(before.Hosts))
}

// answers is what the caller of one call has answered. Its parts, such as a role
// and a password, share it: a code works once.
type answers struct {
	may  mayChange
	with string // of the receipt
}

// receipts is what the caller may do by the receipt that came along. A program
// has no session, so nothing is asked of it.
func (s *Service) receipts(ctx context.Context, c *Call) (*answers, error) {
	if c.program() {
		return &answers{may: mayOthers}, nil
	}
	with, err := s.checkReceipt(ctx, c)
	if errors.Is(err, confirmation.ErrNotValid) {
		return &answers{}, nil
	}
	if err != nil {
		return nil, err
	}
	return &answers{may: mayOthers, with: with}, nil
}

func (c *Call) program() bool { return c.Caller.Token || c.Caller.Grant != nil }

// confirming runs change with whom the caller may change, and once more after a
// proof if that is not enough. The storage decides it in the transaction of the
// change, so that a change of the role in between cannot slip through.
func (s *Service) confirming(ctx context.Context, c *Call, a *answers, p Proof, instead string, change func(mayChange) error) error {
	err := change(a.may)
	if errors.Is(err, errUnasked) {
		if p.empty() {
			c.skipAudit() // a client asks its user now
			return errReceiptWanted()
		}
		// A page from before the receipts sends the answer along.
		if err := s.confirmIdentity(ctx, c, p); err != nil {
			return err
		}
		a.may, a.with = mayOthers, ""
		if err = change(a.may); !errors.Is(err, errUnconfirmed) {
			return err
		}
		a.may = mayAll // the proof is as good for an administrator
		return change(a.may)
	}
	if !errors.Is(err, errUnconfirmed) {
		if err == nil && a.with != "" {
			c.confirmed(a.with)
		}
		return err
	}
	if err := s.confirmAdministrator(ctx, c, p, instead); err != nil {
		return err
	}
	a.may, a.with = mayAll, ""
	return change(a.may)
}

// withAnswer is confirming for a change that gives access.
func (s *Service) withAnswer(ctx context.Context, c *Call, p Proof, instead string, change func(mayChange) error) error {
	a, err := s.receipts(ctx, c)
	if err != nil {
		return err
	}
	return s.confirming(ctx, c, a, p, instead, change)
}

// withConfirmation is confirming for a change that only asks about an
// administrator.
func (s *Service) withConfirmation(ctx context.Context, c *Call, p Proof, instead string, change func(mayChange) error) error {
	return s.confirming(ctx, c, &answers{may: mayOthers}, p, instead, change)
}
