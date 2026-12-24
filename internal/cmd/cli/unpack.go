package cli

import (
	"archive/tar"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// incompleteFile is in an archive that lacks something, and says what.
const incompleteFile = "PLATYPUS-INCOMPLETE.txt"

// unpacking puts an archive of a host into a directory. The host may lie about
// every name in it: nothing is written outside of root.
type unpacking struct {
	root  *os.Root
	force bool
	// windows: the names have to be some that Windows takes.
	windows bool
	leave   func(name, why string)
}

func (u *unpacking) run(r io.Reader) error {
	archive := tar.NewReader(r)
	for {
		h, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Name == incompleteFile {
			why, err := io.ReadAll(io.LimitReader(archive, 64<<10))
			if err != nil {
				return err
			}
			u.leave("The host left something out", string(why))
			continue
		}
		// The first part is the directory itself.
		if _, name, ok := strings.Cut(strings.TrimSuffix(h.Name, "/"), "/"); ok {
			if err := u.entry(h, name, archive); err != nil {
				return err
			}
		}
	}
}

func (u *unpacking) entry(h *tar.Header, name string, content io.Reader) error {
	if u.windows && !windowsName(name) {
		u.leave(name, notOnWindows)
		return nil
	}
	name = filepath.FromSlash(name)
	if h.Typeflag == tar.TypeDir {
		return u.root.MkdirAll(name, 0o777)
	}
	if err := u.root.MkdirAll(filepath.Dir(name), 0o777); err != nil {
		return err
	}
	if _, err := u.root.Lstat(name); err == nil && !u.force {
		u.leave(name, existsAlready)
		return nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	switch h.Typeflag {
	case tar.TypeReg:
		return u.file(name, h.FileInfo().Mode().Perm(), content)
	case tar.TypeSymlink:
		return u.link(name, h.Linkname)
	}
	u.leave(name, "it is not a file")
	return nil
}

// file writes a file under another name first, so that none is there by half.
func (u *unpacking) file(name string, mode fs.FileMode, content io.Reader) error {
	part := name + ".part-" + rand.Text()[:8]
	f, err := u.root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, content)
	if err = errors.Join(err, f.Close()); err == nil {
		err = u.root.Rename(part, name)
	}
	if err != nil {
		return errors.Join(err, u.root.Remove(part))
	}
	return nil
}

// link makes a link, unless it leads out of the directory: something could
// later be written through it.
func (u *unpacking) link(name, to string) error {
	if u.throughLink(filepath.Dir(name)) || climbsBack(to) || path.IsAbs(to) || !filepath.IsLocal(filepath.Join(filepath.Dir(name), filepath.FromSlash(to))) {
		u.leave(name, "the link leads out of the directory, to "+to)
		return nil
	}
	if u.force {
		if err := u.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := u.root.Symlink(filepath.FromSlash(to), name); err != nil {
		u.leave(name, err.Error()) // such as on Windows, where it takes a right
	}
	return nil
}

// climbsBack reports whether a ".." comes after a name. If that name is a link,
// the way back starts in another place than the text says.
func climbsBack(to string) bool {
	named := false
	for part := range strings.SplitSeq(filepath.ToSlash(to), "/") {
		if part == ".." && named {
			return true
		}
		named = named || part != ".." && part != "." && part != ""
	}
	return false
}

// throughLink reports whether a part of dir is a link: what is in it is then
// in another place than its name says.
func (u *unpacking) throughLink(dir string) bool {
	for ; dir != "."; dir = filepath.Dir(dir) {
		if info, err := u.root.Lstat(dir); err != nil || info.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

const notOnWindows = "Windows has no such file names"

// device names mean a device on Windows, in every directory and with any
// extension.
var device = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|(com|lpt)[0-9¹²³])[ ]*([.:]|$)`)

// windowsName reports whether Windows has files with the name path, a relative
// one with slashes. It would refuse some others, drop a dot at the end, and
// take what is after a colon for a stream of the file.
func windowsName(path string) bool {
	for name := range strings.SplitSeq(path, "/") {
		if strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || strings.ContainsRune(`<>:"|?*\`, r) }) ||
			strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || device.MatchString(name) {
			return false
		}
	}
	return true
}
