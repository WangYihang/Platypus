// Package runas makes the agent do a call of the server as a user of the host
// (docs/design/run-as-user.md). The user belongs to the call: it is in the
// context, and what starts a program reads it there. A call whose user cannot
// be found, or not be switched to, fails. Nothing goes on as the agent.
package runas

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// Codes of an Error. The server reads them from a StreamReject.
const (
	CodeNoSuchUser   = "no_such_user"
	CodeUserIsRoot   = "user_is_root"
	CodeCannotSwitch = "cannot_switch_user"
	CodeBadName      = "bad_user_name"
	CodeLookupFailed = "user_lookup_failed"
)

// Error is why a call cannot be done as a user.
type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Message }

func refuse(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// User is a user of the host. Only Lookup makes one.
type User struct {
	name     string
	uid, gid uint32
	groups   []uint32 // the primary one first
	home     string
	shell    string
	// self: the agent runs as this user already.
	self bool
}

// Name is the name that the server asked for.
func (u *User) Name() string { return u.name }

const maxNameBytes = 256

// checkName refuses what is no name: a number, which getent would take for a
// uid, an option of a program, and what separates the fields of passwd. Names
// of a directory service may have @, a backslash and other letters.
func checkName(name string) *Error {
	bad := func(r rune) bool {
		return r == ':' || r == '/' || r == ',' || r == unicode.ReplacementChar || unicode.IsSpace(r) || !unicode.IsPrint(r)
	}
	if name == "" || len(name) > maxNameBytes || strings.ContainsAny(name[:1], "+-") ||
		strings.ContainsFunc(name, bad) || strings.Trim(name, "0123456789") == "" {
		return refuse(CodeBadName, "%.64q is not the name of a user", name)
	}
	return nil
}

type userKey struct{}

// With returns ctx for a call that is done as u.
func With(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, userKey{}, u)
}

// From returns the user of the call, or nil if the agent does it as itself.
func From(ctx context.Context) *User {
	u, _ := ctx.Value(userKey{}).(*User)
	return u
}
