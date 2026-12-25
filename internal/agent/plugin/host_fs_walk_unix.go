//go:build !windows

package plugin

import (
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	maxLinks = 40 // as the kernel
	// maxSteps is how many directories a walk opens. Each ".." begins again at /,
	// so links with many of them could keep the agent busy.
	maxSteps = 16 << 10
)

// pathWalk follows an absolute path from / one component at a time, links too.
// It goes on with what it holds open, so nobody can change what it has passed.
type pathWalk struct {
	dir int      // the directory it is in, or -1
	at  []string // the way there, without links
	// public: everybody may go there.
	public bool
	rest   []string
	links  int
	steps  int
	// visit, if set, sees each directory on the way, and each link before it is
	// followed, with the directory that it is in.
	visit func(dir int, st *unix.Stat_t) error
}

func pathParts(p string) []string {
	return slices.DeleteFunc(strings.Split(p, "/"), func(s string) bool { return s == "" || s == "." })
}

func (w *pathWalk) close() {
	if w.dir >= 0 {
		_ = unix.Close(w.dir)
	}
	w.dir = -1
}

// to walks to the directory with the last component of path, and returns that
// component ("." for /). It is no link when the walk looks. What opens it must
// not follow one either. The caller closes the walk, after an error too.
func (w *pathWalk) to(path string) (string, error) {
	w.dir, w.rest = -1, pathParts(path)
	if err := w.root(); err != nil {
		return "", err
	}
	for len(w.rest) > 0 {
		part := w.rest[0]
		w.rest = w.rest[1:]
		if part == ".." {
			w.rest = append(slices.Clone(w.at[:max(0, len(w.at)-1)]), w.rest...)
			if err := w.root(); err != nil {
				return "", err
			}
			continue
		}
		i, err := lstatAt(w.dir, part)
		switch {
		case err != nil:
			return "", err
		case uint32(i.st.Mode)&unix.S_IFMT == unix.S_IFLNK: //nolint:unconvert // see lstatAt
			err = w.follow(part)
		case len(w.rest) == 0:
			return part, nil
		default:
			err = w.enter(w.dir, part)
			w.at = append(w.at, part)
		}
		if err != nil {
			return "", err
		}
	}
	return ".", nil
}

func (w *pathWalk) root() error {
	w.at, w.public = nil, true
	return w.enter(unix.AT_FDCWD, "/")
}

func (w *pathWalk) enter(at int, name string) error {
	if w.steps++; w.steps > maxSteps {
		return unix.ELOOP
	}
	fd, err := openatRetry(at, name, dirSearchFlag|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	w.close()
	w.dir = fd
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	w.public = w.public && st.Mode&unix.S_IXOTH != 0
	return w.see(&st)
}

func (w *pathWalk) see(st *unix.Stat_t) error {
	if w.visit == nil {
		return nil
	}
	return w.visit(w.dir, st)
}

func (w *pathWalk) follow(name string) error {
	st, target, err := linkAt(w.dir, name)
	if err != nil {
		return err
	}
	if w.links++; w.links > maxLinks {
		return unix.ELOOP
	}
	if err := w.see(&st); err != nil {
		return err
	}
	w.rest = append(pathParts(target), w.rest...)
	if strings.HasPrefix(target, "/") {
		return w.root()
	}
	return nil
}
