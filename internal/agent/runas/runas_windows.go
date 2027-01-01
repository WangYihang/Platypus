package runas

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"

	"golang.org/x/sys/windows"
)

// Supported says whether the agent can become a user on this system.
const Supported = false

// User is somebody who is signed in. Only SignedIn makes one.
type User struct {
	name    string
	session uint32
}

var errUnsupported = refuse(CodeCannotSwitch, "the agent cannot become another user on Windows")

// Lookup always fails on Windows.
func Lookup(context.Context, string) (*User, error) { return nil, errUnsupported }

// Prepare always fails on Windows.
func (*User) Prepare(*exec.Cmd, map[string]string) error { return errors.New(errUnsupported.Message) }

// PrepareToBecome always fails on Windows.
func (*User) PrepareToBecome(*exec.Cmd) ([]string, error) {
	return nil, errors.New(errUnsupported.Message)
}

// OwnTerminal has nothing to do: a terminal is no file on Windows.
func (*User) OwnTerminal(*os.File) error { return nil }

// SignedIn is somebody who is signed in at a desktop of the host, by the name
// that Sessions has. They can be used for files, with Do, as long as they are
// signed in.
func SignedIn(_ context.Context, name string) (*User, error) {
	list, err := Sessions()
	if err != nil {
		return nil, refuse(CodeLookupFailed, "look up who is signed in: %v", err)
	}
	for _, s := range list {
		if s.User == name {
			return &User{name: name, session: s.ID}, nil
		}
	}
	return nil, refuse(CodeNoSuchUser, "%.256s is not signed in on this host any more", name)
}

var impersonate = windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateLoggedOnUser")

// Do runs f with the rights of u, which the session where they are signed in
// gives. If it cannot, it returns an *Error and f did not run. A goroutine that
// f starts has the rights of the agent again.
func (u *User) Do(f func()) error {
	return elsewhere(func() error {
		// Never unlocked: the thread ends with the goroutine, and no other one
		// runs on it.
		runtime.LockOSThread()
		s := Session{ID: u.session}
		// Another person may have the session now.
		if s.User = s.userName(); s.User != u.name {
			return refuse(CodeCannotSwitch, "%s is not signed in on this host any more", u.name)
		}
		token, err := s.token()
		if err != nil {
			return refuse(CodeCannotSwitch, "the agent cannot use files as %s: %v", u.name, err)
		}
		ok, _, err := impersonate.Call(uintptr(token))
		_ = token.Close()
		if ok == 0 || !InDo() {
			return refuse(CodeCannotSwitch, "the agent cannot use files as %s: %v", u.name, err)
		}
		f()
		return nil
	})
}

// InDo says whether the caller runs inside Do with the rights of another user.
func InDo() bool {
	var t windows.Token
	err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &t)
	if err == nil {
		_ = t.Close()
	}
	return !errors.Is(err, windows.ERROR_NO_TOKEN)
}

// LoginShell is only for systems where the user of the host has one.
func LoginShell(context.Context) string { return "" }
