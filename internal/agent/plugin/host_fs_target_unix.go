//go:build !windows

package plugin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
type fsTarget struct {
	path   string // without links
	name   string // in walk.dir
	walk   pathWalk
	owners []int64 // of such links on the way
	any    bool    // whoever has it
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
		return nil
	}
	if !trustedUser(st.Uid) {
		t.owners = append(t.owners, int64(st.Uid))
	}
	return t.otherName(dir, st)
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
	if errors.Is(err, errOthersFile) {
		return err
	}
	return &fs.PathError{Op: op, Path: t.path, Err: err}
}

func (t *fsTarget) check(f *os.File, need uint32) error {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	return t.allows(&st, need)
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
