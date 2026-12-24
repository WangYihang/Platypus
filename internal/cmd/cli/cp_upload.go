package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

func (cp *copying) upload(sources []place, target place) error {
	host, err := cp.client.Host(cp, target.host)
	if err != nil {
		return err
	}
	target.path = slashed(host, target.path)
	entry, err := cp.remoteEntry(cp, host, target.path)
	if err != nil {
		return err
	}
	if strings.HasSuffix(target.path, "/") && !isDir(entry) {
		return usagef("%s:%s is not a directory", target.host, target.path)
	}
	for _, s := range sources {
		if err := cp.uploadOne(host, s.path, target.path, isDir(entry), len(sources) == 1); err != nil {
			return err
		}
	}
	return nil
}

// uploadOne copies local. dir says that target is a directory, alone that local
// is the only source.
func (cp *copying) uploadOne(host *platypus.Host, local, target string, dir, alone bool) error {
	info, err := os.Stat(local)
	if err != nil {
		return err
	}
	if info.IsDir() && !cp.recursive {
		return usagef("%s is a directory: add -r", local)
	}
	base, err := localBase(local)
	if err != nil {
		return err
	}
	to, err := cp.place(target, dir, !alone, base, remoteJoin)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return cp.uploadDir(host, local, to)
	}
	return cp.uploadFile(host, local, to, info, alone)
}

// localBase is the name of the copy. A path that ends in a dot means what is
// in the directory.
func localBase(path string) (string, error) {
	if path == "." || strings.HasSuffix(filepath.ToSlash(path), "/.") {
		return ".", nil
	}
	whole, err := filepath.Abs(path)
	return filepath.Base(whole), err
}

func remoteJoin(dir, name string) string {
	if name == "." {
		return dir
	}
	return strings.TrimRight(dir, "/") + "/" + name
}

func (cp *copying) uploadFile(host *platypus.Host, local, remote string, info fs.FileInfo, alone bool) error {
	opts, done := cp.options(local)
	runs := info.Mode()&0o111 != 0 && host.OS != "windows"
	if runs && cp.force { // one that is replaced keeps its permissions
		old, err := cp.remoteEntry(cp, host, remote)
		if err != nil {
			return err
		}
		runs = old == nil
	}
	err := host.Upload(cp, local, remote, opts...)
	done()
	if err != nil {
		return cp.fileError(host.Name+":"+remote, err, alone)
	}
	if !runs {
		return nil
	}
	now, err := cp.remoteEntry(cp, host, remote)
	if err != nil || now == nil || !now.ModeKnown {
		return err
	}
	mode := fs.FileMode(now.Mode & 0o777) //nolint:gosec // G115: nine bits
	return cp.client.API().FSChmod(cp, cp.project, host.AgentID, remote, int64(runnable(mode)))
}

// uploadDir copies what is in the directory local. Directories that are there
// already are fine.
func (cp *copying) uploadDir(host *platypus.Host, local, remote string) error {
	return filepath.WalkDir(local, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		inside, err := filepath.Rel(local, path)
		if err != nil {
			return err
		}
		to := remoteJoin(remote, filepath.ToSlash(inside))
		if path == local || d.IsDir() {
			return cp.client.API().FSMkdir(cp, cp.project, host.AgentID, to, &api.FSMkdirQuery{Mkdirs: new(true)})
		}
		info, err := os.Stat(path) // of what a link leads to
		switch {
		case err != nil && d.Type()&fs.ModeSymlink != 0:
			cp.leave(path, "the link leads nowhere")
		case err != nil:
			return err
		case !info.Mode().IsRegular():
			cp.leave(path, "it is not a file")
		default:
			return cp.uploadFile(host, path, to, info, false)
		}
		return nil
	})
}
