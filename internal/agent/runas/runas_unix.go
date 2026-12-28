//go:build !windows

package runas

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/WangYihang/Platypus/internal/hostuser"
)

// Supported says whether the agent can become a user on this system.
const Supported = true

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

// Home is the home of the user as the host has it.
func (u *User) Home() string { return u.home }

// checkName refuses what is no name.
func checkName(name string) *Error {
	if !hostuser.ValidName(name) {
		return refuse(CodeBadName, "%.64q is not the name of a user", name)
	}
	return nil
}

const (
	lookupTimeout = 10 * time.Second
	// notFound is how getent says that there is no such entry.
	notFound = 2
	userPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
)

// maxGroups is how many groups a process may have where that is few. The
// kernel refuses more, so the last ones are left out, as login does there.
var maxGroups = map[string]int{"darwin": 16, "openbsd": 16}

// Lookup finds the user of the host with this name, with its groups.
//
// The agent is built without cgo, so os/user reads only /etc/passwd and
// /etc/group on Linux and BSD. Users and groups of LDAP and the like come
// from getent and id, which ask as the system does.
func Lookup(ctx context.Context, name string) (*User, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	u, err := account(ctx, name)
	if err != nil {
		return nil, err
	}
	// Another name for root would get past "never root".
	if u.uid == 0 && name != "root" {
		return nil, refuse(CodeUserIsRoot, "the user %s of this host has uid 0, so it is root", name)
	}
	u.self = int(u.uid) == os.Geteuid()
	if u.self {
		return u, nil
	}
	if os.Geteuid() != 0 {
		return nil, refuse(CodeCannotSwitch, "the agent does not run as root, so it cannot become %s", name)
	}
	if u.groups, err = groups(ctx, name, u.gid); err != nil {
		return nil, err
	}
	return u, nil
}

func account(ctx context.Context, name string) (*User, error) {
	line, known, err := getent(ctx, name)
	if err != nil {
		return nil, err
	}
	if known {
		return parsePasswd(name, line)
	}
	// No getent: macOS, where os/user asks the system, and small images.
	found, err := user.Lookup(name)
	if _, ok := errors.AsType[user.UnknownUserError](err); ok {
		return nil, noSuchUser(name)
	}
	if err != nil {
		return nil, refuse(CodeLookupFailed, "look up the user %s: %v", name, err)
	}
	return newUser(name, found.Uid, found.Gid, found.HomeDir, "")
}

// NameOf is the name of the user with this uid.
func NameOf(ctx context.Context, uid uint32) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	id := strconv.FormatUint(uint64(uid), 10)
	line, known, err := getent(ctx, id)
	if err != nil {
		return "", err
	}
	if known {
		name, _, _ := strings.Cut(line, ":")
		return name, nil
	}
	found, err := user.LookupId(id)
	if err != nil {
		return "", noSuchUser(id)
	}
	return found.Username, nil
}

// LoginShell is the shell that the host has for the user of this process, ""
// when the host does not say.
func LoginShell(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	id := strconv.Itoa(os.Geteuid())
	line, known, err := getent(ctx, id)
	if err != nil || !known {
		return ""
	}
	u, err := parsePasswd(id, line)
	if err != nil {
		return ""
	}
	return u.shell
}

// SignedIn is only for Windows: elsewhere the agent becomes any user.
func SignedIn(context.Context, string) (*User, error) {
	return nil, refuse(CodeCannotSwitch, "only on Windows does the agent work as who is signed in")
}

func noSuchUser(name string) *Error {
	return refuse(CodeNoSuchUser, "the user %s was not found on this host, or its directory service did not answer", name)
}

// getent returns the line of passwd for name. known is false when the host
// has no getent.
func getent(ctx context.Context, name string) (line string, known bool, err error) {
	program := systemProgram("getent")
	if program == "" {
		return "", false, nil
	}
	out, err := run(ctx, program, "passwd", name)
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == notFound:
		return "", true, noSuchUser(name)
	case err != nil:
		return "", true, refuse(CodeLookupFailed, "look up the user %s: getent: %v", name, err)
	}
	line, _, _ = strings.Cut(out, "\n")
	return line, true, nil
}

func parsePasswd(name, line string) (*User, error) {
	f := strings.Split(line, ":")
	if len(f) != 7 {
		return nil, refuse(CodeLookupFailed, "look up the user %s: getent gave no entry of passwd", name)
	}
	return newUser(name, f[2], f[3], f[5], f[6])
}

func newUser(name, uid, gid, home, shell string) (*User, error) {
	id, err := parseID(uid)
	group, gerr := parseID(gid)
	if err = errors.Join(err, gerr); err != nil {
		return nil, refuse(CodeLookupFailed, "look up the user %s: %v", name, err)
	}
	return &User{name: name, uid: id, gid: group, home: cmp.Or(home, "/"), shell: cmp.Or(shell, "/bin/sh")}, nil
}

// parseID refuses the highest number: for the kernel it means "leave the id as
// it is", which would be root's.
func parseID(s string) (uint32, error) {
	n, err := strconv.ParseUint(s, 10, 32)
	if err == nil && uint32(n) == ^uint32(0) {
		err = errors.New(s + " is no id")
	}
	return uint32(n), err
}

// groups returns the groups of name with the primary one first: on BSD and
// macOS the first of the list is the group of the process.
func groups(ctx context.Context, name string, primary uint32) ([]uint32, error) {
	program := systemProgram("id")
	if program == "" {
		return nil, refuse(CodeLookupFailed, "the host has no program id to look up the groups of %s", name)
	}
	out, err := run(ctx, program, "-G", name)
	if err != nil {
		return nil, refuse(CodeLookupFailed, "look up the groups of %s: id: %v", name, err)
	}
	ids := []uint32{primary}
	for s := range strings.FieldsSeq(out) {
		id, err := parseID(s)
		if err != nil {
			return nil, refuse(CodeLookupFailed, "look up the groups of %s: %v", name, err)
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if most, few := maxGroups[runtime.GOOS]; few && len(ids) > most {
		ids = ids[:most]
	}
	return ids, nil
}

// systemProgram finds a program where only root installs, whatever the PATH
// of the agent says.
func systemProgram(name string) string {
	for _, dir := range []string{"/usr/bin/", "/bin/", "/usr/sbin/"} {
		if st, err := os.Stat(dir + name); err == nil && st.Mode().IsRegular() {
			return dir + name
		}
	}
	return ""
}

func run(ctx context.Context, program string, args ...string) (string, error) {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, program, args...) //nolint:gosec // G204: getent or id of the system, with a checked name
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.WaitDelay = []string{"PATH=" + userPath, "LC_ALL=C"}, "/", &out, time.Second
	err := cmd.Run()
	return out.String(), cmp.Or(ctx.Err(), err)
}

// Prepare makes cmd run as u: with its ids and groups, in its home unless cmd
// has a directory, and with an environment of its own. What the agent has in
// its environment may be secret, so only its language goes over. env is what
// the call adds.
func (u *User) Prepare(cmd *exec.Cmd, env map[string]string) error {
	if !u.self {
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Credential: &syscall.Credential{Uid: u.uid, Gid: u.gid, Groups: u.groups},
			// Without the terminal that an agent started by hand has.
			Setsid: true,
		}
	}
	cmd.Env = []string{"HOME=" + u.home, "USER=" + u.name, "LOGNAME=" + u.name, "SHELL=" + u.shell, "PATH=" + userPath}
	if lang := os.Getenv("LANG"); lang != "" {
		cmd.Env = append(cmd.Env, "LANG="+lang)
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if cmd.Dir == "" {
		cmd.Dir = u.startDir()
	}
	return nil
}

// PrepareToBecome is Prepare for a program that becomes u by itself, as the user
// may not be allowed to start it: it starts as the agent. ids are the uid, the
// gid and the groups, or nothing if the agent is u already.
func (u *User) PrepareToBecome(cmd *exec.Cmd) (ids []string, err error) {
	if err := u.Prepare(cmd, nil); err != nil || u.self {
		return nil, err
	}
	cmd.SysProcAttr.Credential = nil
	for _, id := range append([]uint32{u.uid, u.gid}, u.groups...) {
		ids = append(ids, strconv.FormatUint(uint64(id), 10))
	}
	return ids, nil
}

// startDir is the home, or / when the user cannot enter it: some accounts
// have none, and then the start of the program would fail.
func (u *User) startDir() string {
	st, err := os.Stat(u.home)
	if err != nil || !st.IsDir() || !strings.HasPrefix(u.home, "/") {
		return "/"
	}
	enter := st.Mode()&0o001 != 0 || u.uid == 0
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		switch {
		case sys.Uid == u.uid:
			enter = st.Mode()&0o100 != 0
		case slices.Contains(u.groups, sys.Gid):
			enter = st.Mode()&0o010 != 0
		}
	}
	if !enter {
		return "/"
	}
	return u.home
}

// OwnTerminal gives a new terminal to u, as login does. Otherwise it stays the
// agent's, and programs of u cannot open it again by its name.
func (u *User) OwnTerminal(tty *os.File) error {
	if u.self {
		return nil
	}
	gid, mode := u.gid, os.FileMode(0o600)
	if g, err := user.LookupGroup("tty"); err == nil {
		if id, err := parseID(g.Gid); err == nil {
			gid, mode = id, 0o620
		}
	}
	if err := tty.Chown(int(u.uid), int(gid)); err != nil {
		return err
	}
	return tty.Chmod(mode)
}
