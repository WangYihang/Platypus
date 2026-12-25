package runas

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// Files of the host as a user, inside the agent's process.
//
// Linux keeps the ids of a process per thread. Do gives a thread of its own
// the ids that decide about files (fsuid, fsgid, groups), takes its
// capabilities away and throws it away afterwards. The other ids stay the
// agent's, so the user cannot send the thread a signal or look into it.
//
// The kernel lets a thread look at the /proc entries of its own process
// whatever its rights. Whoever opens a path for a user has to refuse those.

// Do runs f with the rights of u on files. If it cannot, it returns an *Error
// and f did not run. A goroutine that f starts has the rights of the agent
// again.
func (u *User) Do(f func()) error {
	if u.self {
		f()
		return nil
	}
	return elsewhere(func() error {
		// Never unlocked: the thread ends with the goroutine, and no other one
		// runs on it.
		runtime.LockOSThread()
		if err := u.takeThread(); err != nil {
			return refuse(CodeCannotSwitch, "the agent cannot use files as %s: %v", u.name, err)
		}
		f()
		return nil
	})
}

// takeThread makes the current thread use files as u. The calls of package unix
// are for one thread, those of package syscall for all.
func (u *User) takeThread() error {
	groups := make([]int, len(u.groups))
	for i, g := range u.groups {
		groups[i] = int(g)
	}
	if err := unix.Setgroups(groups); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	// These two return the id before, and no error.
	_, _ = unix.SetfsgidRetGid(int(u.gid))
	_, _ = unix.SetfsuidRetUid(int(u.uid))
	if gid, err := unix.SetfsgidRetGid(-1); err != nil || uint32(gid) != u.gid { //nolint:gosec // G115: an id
		return fmt.Errorf("setfsgid: it is still %d", gid)
	}
	if uid := threadUser(); uid != u.uid {
		return fmt.Errorf("setfsuid: it is still %d", uid)
	}
	none := [2]unix.CapUserData{}
	if err := unix.Capset(&unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}, &none[0]); err != nil {
		return fmt.Errorf("capset: %w", err)
	}
	return nil
}

// threadUser is as whom the current thread uses files.
func threadUser() uint32 {
	uid, _ := unix.SetfsuidRetUid(-1) // no id, so it changes nothing
	return uint32(uid)                //nolint:gosec // G115: an id
}

// InDo says whether the caller runs inside Do with the rights of another user.
func InDo() bool { return int(threadUser()) != os.Geteuid() }

// AsAgent runs f with the rights of the agent, also inside Do.
func AsAgent(f func()) {
	if !InDo() {
		f()
		return
	}
	_ = elsewhere(func() error { f(); return nil })
}

// elsewhere runs f in a goroutine of its own and waits for it. A panic goes to
// the caller.
func elsewhere(f func() error) error {
	var (
		err    error
		caught any
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { caught = recover() }()
		err = f()
	}()
	<-done
	if caught != nil {
		panic(caught)
	}
	return err
}
