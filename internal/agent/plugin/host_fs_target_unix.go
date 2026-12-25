//go:build !windows

package plugin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// errOthersFile refuses what a link of one user leads to when it belongs to
// another and is not for everybody.
var errOthersFile = errors.New("capability_denied: link_to_file_of_another_user")

// nobody is a user that owns nothing.
const nobody = -1

// fsTarget is what a path leads to, ready to be opened. The agent often reads
// as root. A user who may put a link somewhere could so choose what it reads.
// So a link that is not of root or of the agent leads only to what its owner
// has too, or everybody may read. The same holds for a second name of a file in
// a directory where a user may give it one.
//
// What is in a user's directory can get any name there, also if it is of root.
// So a file below one is read only if it is of that user, or everybody may read it.
// A directory where several users may put or rename files is of nobody.
type fsTarget struct {
	path   string // without links
	name   string // in walk.dir
	walk   pathWalk
	owners []int64 // of such links on the way
	homes  []home  // directories of users on the way
	any    bool    // whoever has it
}

// home is a directory of an ordinary user, or one of nobody.
type home struct {
	uid int64
	// open: everybody who is in it, as its user can be, may go on to the file.
	open bool
	// sticky is where it is, if nobody renames there what is not theirs.
	sticky string
}

// targetOf follows path. The caller closes what it returns.
func targetOf(path string) (*fsTarget, error) {
	t := &fsTarget{}
	t.walk.visit = t.passes
	name, err := t.walk.to(path)
	if err != nil {
		t.close()
		return nil, err
	}
	t.name, t.path = name, "/"+strings.Join(t.walk.at, "/")
	if name != "." {
		t.path = filepath.Join(t.path, name)
	}
	return t, nil
}

func (t *fsTarget) close() { t.walk.close() }

func trustedUser(uid uint32) bool { return uid == 0 || int(uid) == os.Geteuid() }

// passes notes whose link st is.
func (t *fsTarget) passes(dir int, st *unix.Stat_t) error {
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFLNK { //nolint:unconvert // see lstatAt
		t.enters(st)
		return nil
	}
	if !trustedUser(st.Uid) {
		t.owners = append(t.owners, int64(st.Uid))
	}
	for i := range t.homes {
		t.homes[i].sticky = "" // the link may have been put there, so it counts on
	}
	return t.otherName(dir, st)
}

// enters notes whose directory st is.
func (t *fsTarget) enters(st *unix.Stat_t) {
	at := t.walk.at
	if len(at) > 0 && trustedUser(st.Uid) && !shared(st) {
		// A directory of root in /tmp: no user can have moved it there, or put
		// something into it.
		in := strings.Join(at[:len(at)-1], "/")
		t.homes = slices.DeleteFunc(t.homes, func(h home) bool { return h.open && h.sticky == in })
	}
	t.closes(st)
	// The kernel gives a process's directory to its user, who can put nothing there.
	if len(at) > 0 && (at[0] == "proc" || at[0] == "sys") {
		return
	}
	if !trustedUser(st.Uid) {
		t.below(home{uid: int64(st.Uid)})
	}
	if where := strings.Join(at, "/"); shared(st) && where != systemLogs {
		h := home{uid: nobody}
		if st.Mode&unix.S_ISVTX != 0 {
			h.sticky = where
		}
		t.below(h)
	}
}

// closes notes where the directory st ends the way of a user.
func (t *fsTarget) closes(st *unix.Stat_t) {
	for i := range t.homes {
		h := &t.homes[i]
		// A walk that begins again at / may have left it.
		if len(t.walk.at) == 0 || int64(st.Uid) != h.uid && st.Mode&unix.S_IXOTH == 0 {
			h.open = false
		}
	}
}

// systemLogs is of root and the group of the log service on Ubuntu, 0775. Who
// logged in is in files there that not everybody may read.
const systemLogs = "var/log"

// shared says whether several users may put files into the directory st, or
// rename the files of others there: everybody, or with a directory of root a
// group. In a sticky one nobody renames what is not theirs.
func shared(st *unix.Stat_t) bool {
	return st.Mode&unix.S_IWOTH != 0 ||
		trustedUser(st.Uid) && st.Gid != 0 && st.Mode&unix.S_IWGRP != 0 && st.Mode&unix.S_ISVTX == 0
}

func (t *fsTarget) below(h home) {
	h.open = true
	if !slices.Contains(t.homes, h) {
		t.homes = append(t.homes, h)
	}
}

// placed says whether st, a file to read, may be where it is.
func (t *fsTarget) placed(st *unix.Stat_t) error {
	if t.any {
		return nil
	}
	forAll := st.Mode&unix.S_IROTH != 0
	for _, h := range t.homes {
		if h.uid != int64(st.Uid) && (!forAll || !h.open && !t.walk.public) {
			return errNotTheirFile
		}
	}
	return nil
}

// otherName notes who may have given st, which is in dir, another name.
func (t *fsTarget) otherName(dir int, st *unix.Stat_t) error {
	if st.Nlink < 2 || uint32(st.Mode)&unix.S_IFMT == unix.S_IFDIR { //nolint:unconvert // see lstatAt
		return nil
	}
	var in unix.Stat_t
	if err := unix.Fstat(dir, &in); err != nil {
		return err
	}
	trusted := trustedUser(in.Uid)
	switch {
	case in.Mode&unix.S_IWOTH != 0, trusted && in.Mode&unix.S_IWGRP != 0:
		t.owners = append(t.owners, nobody)
	case !trusted:
		t.owners = append(t.owners, int64(in.Uid))
	}
	return nil
}

// allows says whether st, which is what was opened, may be read. need are the
// permissions that everybody has on it otherwise.
func (t *fsTarget) allows(st *unix.Stat_t, need uint32) error {
	if t.any {
		return nil
	}
	if err := t.otherName(t.walk.dir, st); err != nil {
		return err
	}
	if t.walk.public && uint32(st.Mode)&need == need { //nolint:unconvert // see lstatAt
		return nil
	}
	for _, uid := range t.owners {
		if uid != int64(st.Uid) {
			return errOthersFile
		}
	}
	return nil
}

// anyOwner turns the rule about links off.
func (t *fsTarget) anyOwner() { t.any = true }

// failed does not say where a refused link leads.
func (t *fsTarget) failed(op string, err error) error {
	if errors.Is(err, errOthersFile) || errors.Is(err, errNotTheirFile) {
		return err
	}
	return &fs.PathError{Op: op, Path: t.path, Err: err}
}

func (t *fsTarget) check(f *os.File, need uint32) error {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	if err := t.allows(&st, need); err != nil || uint32(st.Mode)&unix.S_IFMT == unix.S_IFDIR { //nolint:unconvert // see lstatAt
		return err
	}
	return t.placed(&st)
}

// open opens it for reading. A directory opens too; the caller tells it apart
// by its Stat.
func (t *fsTarget) open(allowFunc) (*os.File, error) {
	f, err := openPlainAt(t.walk.dir, t.name, t.path, unix.O_RDONLY, 0)
	if err != nil {
		return nil, t.failed("open", err)
	}
	if err := t.check(f, unix.S_IROTH); err != nil {
		_ = f.Close()
		return nil, t.failed("open", err)
	}
	return f, nil
}

func (t *fsTarget) openDir(allowFunc) (*fsDir, error) {
	fd, err := openatRetry(t.walk.dir, t.name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, t.failed("open", err)
	}
	d := &fsDir{f: os.NewFile(uintptr(fd), t.path)}
	if err := t.check(d.f, unix.S_IROTH|unix.S_IXOTH); err != nil {
		_ = d.Close()
		return nil, t.failed("open", err)
	}
	return d, nil
}

func (t *fsTarget) lstat(allowFunc) (fs.FileInfo, error) {
	i, err := lstatAt(t.walk.dir, t.name)
	if err == nil {
		err = t.allows(&i.st, 0)
	}
	if err != nil {
		return nil, t.failed("lstat", err)
	}
	i.name = filepath.Base(t.path)
	return i, nil
}
