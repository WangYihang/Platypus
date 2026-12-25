//go:build !linux && !windows

package runas

import "runtime"

// Do runs f with the rights of u on files, which only Linux can do for one
// thread. If it cannot, it returns an *Error and f did not run.
func (u *User) Do(f func()) error {
	if u.self {
		f()
		return nil
	}
	return refuse(CodeCannotSwitch, "the agent cannot use files as %s on %s, only on Linux", u.name, runtime.GOOS)
}

// InDo says whether the caller runs inside Do with the rights of another user.
func InDo() bool { return false }

// AsAgent runs f with the rights of the agent, also inside Do.
func AsAgent(f func()) { f() }
