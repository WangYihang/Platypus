package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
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

const maxLinks = 40 // as the kernel

// openRootOnly opens an absolute path one component at a time, and checks each
// directory and link by the handle it goes on with. Only root may be able to
// change any of them, or the program at the end.
func openRootOnly(name string) (*os.File, error) {
	root, _, err := openChecked(unix.AT_FDCWD, "/")
	if err != nil {
		return nil, err
	}
	w := rootWalk{dirs: []*os.File{root}, rest: strings.Split(name, "/")}
	defer func() { w.leave(0) }()
	for len(w.rest) > 0 && w.links <= maxLinks {
		program, err := w.step()
		if program != nil || err != nil {
			return program, err
		}
	}
	return nil, fmt.Errorf("%w: %s is not a program", errUnsafeProgram, name)
}

type rootWalk struct {
	dirs  []*os.File // from / to the current one, for ".." in a link
	rest  []string
	links int
}

// leave closes all directories after the first n.
func (w *rootWalk) leave(n int) {
	for _, d := range w.dirs[n:] {
		_ = d.Close()
	}
	w.dirs = w.dirs[:n]
}

// step goes one component on. It returns the program when it is there.
func (w *rootWalk) step() (*os.File, error) {
	part := w.rest[0]
	w.rest = w.rest[1:]
	switch part {
	case "", ".":
		return nil, nil
	case "..":
		w.leave(max(1, len(w.dirs)-1))
		return nil, nil
	}
	f, kind, err := openChecked(int(w.dirs[len(w.dirs)-1].Fd()), part)
	if err != nil {
		return nil, err
	}
	switch {
	case kind == unix.S_IFDIR:
		w.dirs = append(w.dirs, f)
		return nil, nil
	case kind == unix.S_IFREG && len(w.rest) == 0:
		return f, nil
	}
	defer func() { _ = f.Close() }()
	if kind != unix.S_IFLNK {
		return nil, fmt.Errorf("%w: %s is not a program", errUnsafeProgram, part)
	}
	return nil, w.follow(f)
}

func (w *rootWalk) follow(link *os.File) error {
	target := make([]byte, unix.PathMax)
	n, err := unix.Readlinkat(int(link.Fd()), "", target)
	if err != nil {
		return fmt.Errorf("%w: link %s: %w", errUnsafeProgram, link.Name(), err)
	}
	if n > 0 && target[0] == '/' {
		w.leave(1)
	}
	w.links++
	w.rest = append(strings.Split(string(target[:n]), "/"), w.rest...)
	return nil
}

// openChecked opens name in the directory at, without following it, and says
// what it is.
func openChecked(at int, name string) (f *os.File, kind uint32, err error) {
	fd, err := unix.Openat(at, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, 0, &os.PathError{Op: "open", Path: name, Err: err}
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err == nil {
		err = onlyRootWrites(&st)
	}
	if err != nil {
		_ = unix.Close(fd)
		return nil, 0, fmt.Errorf("%s: %w", name, err)
	}
	return os.NewFile(uintptr(fd), name), st.Mode & unix.S_IFMT, nil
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
