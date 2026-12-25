package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// safeCommand prepares c with the program it checked: the open file itself is
// started, not its name again. done closes it.
func safeCommand(ctx context.Context, c pluginbundle.FixedCommand) (cmd *exec.Cmd, done func(), err error) {
	attr := &syscall.SysProcAttr{Setsid: true}
	if attr.Credential, err = credentialOf(c.User); err != nil {
		return nil, nil, err
	}
	var program *os.File
	declared := ""
	for _, declared = range c.Program {
		if program, err = openRootOnly(declared); !errors.Is(err, unix.ENOENT) {
			break
		}
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", declared, err)
	}
	args := append([]string{declared}, c.Args...)
	interpreter, arg, err := interpreterOf(program)
	if interpreter != "" {
		// The interpreter opens the script by its name, which some need to know
		// what to do. Only root can change what that leads to.
		_ = program.Close()
		if program, err = openRootOnly(interpreter); err == nil {
			var nested string
			if nested, _, err = interpreterOf(program); nested != "" {
				err = fmt.Errorf("%w: %s is a script itself", errUnsafeProgram, interpreter)
			}
		}
		args = append(append([]string{interpreter}, arg...), args...)
	}
	if err != nil {
		if program != nil {
			_ = program.Close()
		}
		return nil, nil, fmt.Errorf("%s: %w", declared, err)
	}
	cmd = exec.CommandContext(ctx, procFD(program)) //nolint:gosec // G204: a command line of the signed manifest
	cmd.Args = args
	cmd.SysProcAttr = attr
	return cmd, func() { _ = program.Close() }, nil
}

func procFD(f *os.File) string { return fmt.Sprintf("/proc/self/fd/%d", f.Fd()) }

func interpreterOf(program *os.File) (string, []string, error) {
	// The handle only names the file; reading needs another one.
	f, err := os.Open(procFD(program))
	if err != nil {
		return "", nil, fmt.Errorf("%w: cannot be read: %w", errUnsafeProgram, err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 256) // the kernel reads no more
	n, err := f.ReadAt(head, 0)
	if n == 0 {
		return "", nil, fmt.Errorf("%w: cannot be read: %w", errUnsafeProgram, err)
	}
	return scriptInterpreter(head[:n])
}

// openRootOnly opens an absolute path, and checks each directory and link by the
// handle it goes on with. Only root may be able to change any of them, or the
// program at the end.
func openRootOnly(name string) (*os.File, error) {
	w := pathWalk{visit: func(_ int, st *unix.Stat_t) error { return onlyRootWrites(st) }}
	defer w.close()
	last, err := w.to(name)
	if errors.Is(err, unix.ENOTDIR) {
		err = fmt.Errorf("%w: %s is not a program", errUnsafeProgram, name)
	}
	if err != nil {
		return nil, err
	}
	fd, err := openatRetry(w.dir, last, unix.O_PATH|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err == nil {
		err = onlyRootWrites(&st)
	}
	if err == nil && st.Mode&unix.S_IFMT != unix.S_IFREG {
		err = fmt.Errorf("%w: %s is not a program", errUnsafeProgram, name)
	}
	if err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

// onlyRootWrites refuses what somebody else can change, and a program that
// takes the rights of its owner, whatever user it is started as.
func onlyRootWrites(st *unix.Stat_t) error {
	kind := st.Mode & unix.S_IFMT
	switch {
	case st.Uid != 0:
		return fmt.Errorf("%w: it belongs to user %d, not to root", errUnsafeProgram, st.Uid)
	case kind != unix.S_IFLNK && st.Mode&0o022 != 0: // a link has no mode of its own
		return fmt.Errorf("%w: others than root may write there", errUnsafeProgram)
	case kind == unix.S_IFREG && st.Mode&(unix.S_ISUID|unix.S_ISGID) != 0:
		return fmt.Errorf("%w: it is set-user-id or set-group-id", errUnsafeProgram)
	}
	return nil
}

// credentialOf is what it takes to become name, nil when the agent is already.
func credentialOf(name string) (*syscall.Credential, error) {
	if name == "" {
		return nil, nil
	}
	u, err := user.Lookup(name)
	if err != nil {
		return nil, fmt.Errorf("%w: there is no user %s", errCannotSwitchUser, name)
	}
	if u.Uid == strconv.Itoa(os.Geteuid()) {
		return nil, nil
	}
	if os.Geteuid() != 0 {
		return nil, fmt.Errorf("%w: the agent does not run as root", errCannotSwitchUser)
	}
	groups, err := u.GroupIds()
	if err != nil {
		return nil, fmt.Errorf("%w: groups of %s: %w", errCannotSwitchUser, name, err)
	}
	ids := make([]uint32, 0, len(groups)+2)
	for _, s := range append([]string{u.Uid, u.Gid}, groups...) {
		id, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("%w: %s has the id %q", errCannotSwitchUser, name, s)
		}
		ids = append(ids, uint32(id))
	}
	return &syscall.Credential{Uid: ids[0], Gid: ids[1], Groups: ids[2:]}, nil
}
