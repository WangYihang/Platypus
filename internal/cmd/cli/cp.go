package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type cpCmd struct {
	Recursive bool     `short:"r" help:"Copy directories, with all that is in them."`
	Force     bool     `short:"f" help:"Replace files that are there already."`
	NoDirect  bool     `help:"Copy through the server only. Without this, a large file goes directly between this computer and the host if the server allows it and it is faster."`
	Paths     []string `arg:"" name:"path" help:"What to copy, one or more, and at the end where to. HOST:/path is on a host, everything else on this computer."`
	connection
}

func (*cpCmd) Help() string {
	return `Copy to a host, or from hosts to this computer:

  platypus-cli cp nginx.conf web-1:/etc/nginx/nginx.conf
  platypus-cli cp -r ./site web-1:/var/www/site
  platypus-cli cp web-1:/var/log/syslog web-2:/var/log/dmesg ./logs

If the target is a directory, the copy goes into it. A file goes on after a broken connection, a directory from a host does not. Links to files are copied as files; links to directories are left out on the way to a host.`
}

// place is one end of a copy.
type place struct{ host, path string } // host is "" for this computer

var driveLetter = regexp.MustCompile(`^[A-Za-z]:($|[\\/])`)

// parsePlace: the host is what is before the first colon, unless there is a
// slash before that, or it is the letter of a drive.
func parsePlace(s string, windows bool) (place, error) {
	if dir, ok := strings.CutSuffix(s, `"`); ok && windows {
		s = dir + `\` // "C:\my files\" arrives so: the last \ made the quote a part of the name
	}
	host, path, hasHost := strings.Cut(s, ":")
	if s == "" || hasHost && host == "" {
		return place{}, usagef("%q is no file", s)
	}
	drive := driveLetter.MatchString(s) && (windows || strings.HasPrefix(path, `\`))
	if !hasHost || drive || strings.ContainsAny(host, `/`) || windows && strings.Contains(host, `\`) {
		return place{path: s}, nil
	}
	if !strings.HasPrefix(path, "/") && !driveLetter.MatchString(path) {
		return place{}, usagef("%s: the path on a host has to be a whole one, such as %s:/tmp/file", s, host)
	}
	return place{host, path}, nil
}

// places are the ends of the copy: all sources on hosts, or the target.
func (c *cpCmd) places(windows bool) (sources []place, target place, err error) {
	if len(c.Paths) < 2 {
		return nil, target, usagef("name what to copy, and then where to")
	}
	all := make([]place, len(c.Paths))
	for i, p := range c.Paths {
		if all[i], err = parsePlace(p, windows); err != nil {
			return nil, target, err
		}
	}
	sources, target = all[:len(all)-1], all[len(all)-1]
	fromHosts := 0
	for _, s := range sources {
		if s.host != "" {
			fromHosts++
		}
	}
	switch {
	case target.host == "" && fromHosts == 0:
		err = usagef("one side has to be on a host, such as web-1:/tmp/file")
	case target.host != "" && fromHosts > 0:
		err = usagef("cp does not copy from host to host")
	case target.host == "" && fromHosts < len(sources):
		err = usagef("either all sources are on hosts, or none")
	}
	return sources, target, err
}

func (c *cpCmd) Run(rc *runContext) error {
	sources, target, err := c.places(runtime.GOOS == "windows")
	if err != nil {
		return err
	}
	way := &directWay{} // of nothing, with --no-direct
	client, project, err := c.inProject(rc, func(a *account) api.Option {
		if c.NoDirect {
			return api.WithTransport(a.transport)
		}
		way = newDirectWay(a.transport)
		return way.option()
	})
	if err != nil {
		return err
	}
	cp := &copying{runContext: rc, way: way, client: client, project: project, recursive: c.Recursive, force: c.Force}
	if target.host != "" {
		err = cp.upload(sources, target)
	} else {
		err = cp.download(sources, target.path)
	}
	if err == nil && cp.left > 0 {
		err = &exitError{exitFailed, fmt.Errorf("%s not copied", count(cp.left, "file"))}
	}
	return err
}

// copying is one call of cp.
type copying struct {
	*runContext
	client           *platypus.Client
	way              *directWay
	project          string
	recursive, force bool
	left             int // files that were left out; each was said
}

// leave says why something is not copied. The rest is.
func (cp *copying) leave(name, why string) {
	cp.left++
	cp.say("%s: %s", name, why)
}

const existsAlready = "it is there already; --force replaces it"

// place is where a source goes. dir says that the target is a directory.
func (cp *copying) place(target string, dir, several bool, base string, join func(dir, base string) string) (string, error) {
	switch {
	case dir:
		return join(target, base), nil
	case several:
		return "", usagef("%s has to be a directory for several files", target)
	}
	return target, nil
}

// options are those of a copy of one file, with its progress for a user who
// waits.
func (cp *copying) options(name string) (opts []platypus.CopyOption, done func()) {
	if cp.force {
		opts = append(opts, platypus.Replace())
	}
	if !cp.terminal {
		return opts, func() {}
	}
	p := &progress{out: cp.errOut, name: name}
	var size int64
	before := cp.way.bytes.Load()
	show := func(done, total int64) {
		size = total
		p.show(done, total)
	}
	return append(opts, platypus.OnProgress(show)), func() {
		p.end()
		if n := cp.way.bytes.Load() - before; n > 0 && size > 0 {
			cp.say("%s: %d%% went directly between this computer and the host", name, min(n*100/size, 100))
		}
	}
}

// fileError is err for a file that could not be copied. left: it is there
// already, which does not stop the others.
func (cp *copying) fileError(name string, err error, alone bool) error {
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	if alone {
		return &explained{name + ": " + existsAlready, err}
	}
	cp.leave(name, existsAlready)
	return nil
}

// runnable adds to permissions that whoever may read the file may run it.
func runnable(mode fs.FileMode) fs.FileMode { return mode | mode&0o444>>2 }

// localDir reports whether path is a directory of this computer. One that ends
// in a slash has to be.
func localDir(path string) (bool, error) {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return true, nil
	}
	if strings.HasSuffix(path, "/") || strings.HasSuffix(path, string(filepath.Separator)) {
		return false, usagef("%s is not a directory", path)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return false, nil
}

// slashed is path with / between its parts, which a Windows host takes too.
func slashed(h *platypus.Host, path string) string {
	if h.OS != "windows" {
		return path // a \ is a part of a name
	}
	return strings.ReplaceAll(path, `\`, "/")
}

// remoteEntry is what is at path on a host, or nil.
func (cp *copying) remoteEntry(ctx context.Context, h *platypus.Host, path string) (*api.RestFileEntry, error) {
	st, err := cp.client.API().FSStat(ctx, cp.project, h.AgentID, path)
	if api.IsCode(err, api.CodeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if st.Entry == nil {
		return nil, fmt.Errorf("%w: no file entry", api.ErrNotPlatypus)
	}
	return st.Entry, nil
}

func isDir(e *api.RestFileEntry) bool { return e != nil && e.Mode&0o170000 == 0o040000 }
