package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

func (cp *copying) download(sources []place, target string) error {
	dir, err := localDir(target)
	if err != nil {
		return err
	}
	for _, s := range sources {
		if err := cp.downloadOne(s, target, dir, len(sources) == 1); err != nil {
			return err
		}
	}
	return nil
}

// downloadOne copies s. dir says that target is a directory, alone that s is
// the only source.
func (cp *copying) downloadOne(s place, target string, dir, alone bool) error {
	host, err := cp.client.Host(cp, s.host)
	if err != nil {
		return err
	}
	s.path = slashed(host, s.path)
	entry, err := cp.remoteEntry(cp, host, s.path)
	if err != nil {
		return err
	}
	if entry == nil {
		return fmt.Errorf("%s:%s: %w", s.host, s.path, platypus.ErrNotFound)
	}
	if isDir(entry) && !cp.recursive {
		return usagef("%s:%s is a directory: add -r", s.host, s.path)
	}
	base := ""
	if dir {
		if base, err = remoteBase(s.path, runtime.GOOS == "windows"); err != nil {
			return err
		}
	}
	to, err := cp.place(target, dir, !alone, base, func(dir, name string) string { return filepath.Join(dir, name) })
	if err != nil {
		return err
	}
	if isDir(entry) {
		return cp.downloadDir(host, s.path, to)
	}
	return cp.downloadFile(host, s.path, to, entry, alone)
}

// remoteBase is the name of the copy. It is part of a path here, so it has to
// be a plain name, on Windows one that it takes.
func remoteBase(path string, windows bool) (string, error) {
	if strings.HasSuffix(path, "/.") {
		return ".", nil
	}
	path = strings.TrimRight(path, "/")
	base := path[strings.LastIndex(path, "/")+1:]
	if windows && base != "" && base != ".." && !windowsName(base) {
		return "", usagef("%s: %s. Name the target file too", path, notOnWindows)
	}
	if base == "" || base == ".." || !filepath.IsLocal(base) || filepath.Base(base) != base {
		return "", usagef("%q has no name for a copy", path)
	}
	return base, nil
}

func (cp *copying) downloadFile(host *platypus.Host, remote, local string, entry *api.RestFileEntry, alone bool) error {
	_, err := os.Lstat(local)
	isNew := errors.Is(err, fs.ErrNotExist)
	opts, done := cp.options(remote)
	err = host.Download(cp, remote, local, opts...)
	done()
	if err != nil {
		return cp.fileError(local, err, alone)
	}
	if !isNew || entry.Mode&0o111 == 0 || runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Stat(local)
	if err != nil {
		return err
	}
	return os.Chmod(local, runnable(info.Mode().Perm()))
}

// downloadDir gets what is in the directory remote as an archive.
func (cp *copying) downloadDir(host *platypus.Host, remote, local string) error {
	remote = strings.TrimSuffix(strings.TrimRight(remote, "/"), "/.")
	res, err := cp.client.API().FSArchive(cp, cp.project, host.AgentID, &api.ArchiveRequestBody{Paths: []string{remote}, Format: new("tar")})
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if err := os.MkdirAll(local, 0o777); err != nil { //nolint:gosec // G301: less the umask, as mkdir does
		return err
	}
	root, err := os.OpenRoot(local)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	p := &progress{out: cp.errOut, name: remote, off: !cp.terminal}
	defer p.end()
	leave := func(name, why string) {
		p.end() // on a line of its own
		cp.leave(name, why)
	}
	if err := (&unpacking{root: root, force: cp.force, windows: runtime.GOOS == "windows", leave: leave}).run(p.reader(res.Body)); err != nil {
		return fmt.Errorf("%s:%s: %w", host.Name, remote, err)
	}
	return nil
}
