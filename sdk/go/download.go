package platypus

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

const newFileMode fs.FileMode = 0o666 // less the umask

// Download copies the file remote on the host to local. It goes on after a
// broken connection, unless the file changed meanwhile. local appears once all
// of it is there. If there is one already, the error is fs.ErrExist, unless
// Replace is given; then it keeps its permissions.
func (h *Host) Download(ctx context.Context, remote, local string, opts ...CopyOption) error {
	o := newCopyOptions(opts)
	local, mode, err := downloadTarget(local, o.replace)
	if err != nil {
		return err
	}
	part := local + ".part-" + rand.Text()[:8]
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // G304, G302: the file that the caller asks for
	if err != nil {
		return err
	}
	err = errors.Join(h.download(ctx, remote, f, o.progress), f.Close())
	if err == nil && mode != newFileMode {
		err = os.Chmod(part, mode) // without the umask
	}
	if err == nil {
		_, _, err = downloadTarget(local, o.replace) // it may have appeared meanwhile
	}
	if err == nil {
		err = os.Rename(part, local)
	}
	if err != nil {
		return errors.Join(err, os.Remove(part))
	}
	return nil
}

// downloadTarget is the file to write, behind a link, and its permissions.
func downloadTarget(local string, replace bool) (string, fs.FileMode, error) {
	old, err := os.Lstat(local)
	if errors.Is(err, fs.ErrNotExist) {
		return local, newFileMode, nil
	}
	if err != nil {
		return "", 0, err
	}
	if !replace {
		return "", 0, &fs.PathError{Op: "download", Path: local, Err: fs.ErrExist}
	}
	if old.Mode()&fs.ModeSymlink != 0 {
		if local, err = filepath.EvalSymlinks(local); err != nil {
			return "", 0, err
		}
		if old, err = os.Stat(local); err != nil {
			return "", 0, err
		}
	}
	if !old.Mode().IsRegular() {
		return "", 0, fmt.Errorf("%s is not a file", local)
	}
	return local, old.Mode().Perm(), nil
}

// download writes the file remote to to. After a broken connection it goes on
// where it was; that the file is still the same is for the server to check.
func (h *Host) download(ctx context.Context, remote string, to io.Writer, progress func(done, total int64)) error {
	project, err := h.client.ProjectID(ctx)
	if err != nil {
		return err
	}
	d := &download{api: h.client.api, project: project, agent: h.AgentID, remote: remote, to: to, progress: progress}
	for try := 0; ; try++ {
		before := d.at
		again, err := d.next(ctx, try+1)
		if !again {
			return err
		}
		if d.at > before {
			try = 0
		}
		if try >= copyTries {
			return err
		}
		if err := pause(ctx, min(time.Second<<try, copyMaxPause)); err != nil {
			return err
		}
	}
}

// download is one download, over one connection after the other.
type download struct {
	api                    *api.Client
	project, agent, remote string
	to                     io.Writer
	id                     string // of the transfer
	at, size               int64  // what is written, and will be
	progress               func(done, total int64)
}

// next asks for the rest and writes it. again: a later try may work, if this is
// not the last of so many failures in a row.
func (d *download) next(ctx context.Context, failures int) (again bool, err error) {
	var q *api.FSDownloadQuery
	if d.id != "" {
		q = &api.FSDownloadQuery{XTransferID: d.id, Range: fmt.Sprintf("bytes=%d-", d.at)}
	}
	res, err := d.api.FSDownload(ctx, d.project, d.agent, d.remote, q)
	if err != nil {
		return d.id != "" && passes(ctx, err, failures), err
	}
	defer func() { _ = res.Body.Close() }()
	id := res.Header.Get("X-Transfer-Id")
	if d.id != "" && (id != d.id || res.StatusCode != http.StatusPartialContent) {
		return false, fmt.Errorf("%s: the connection broke, and this server is too old to go on", d.remote)
	}
	if d.id = id; d.at == 0 {
		d.size = res.ContentLength
		d.progress(0, d.size)
	}
	body := &source{Reader: res.Body}
	_, err = io.Copy(d, body)
	if err != nil {
		err = fmt.Errorf("%s: %w", d.remote, err)
	}
	return body.err != nil && d.id != "" && ctx.Err() == nil, err
}

func (d *download) Write(p []byte) (int, error) {
	n, err := d.to.Write(p)
	d.at += int64(n)
	d.progress(d.at, d.size)
	return n, err
}

// source keeps the error of reading, to tell it from one of writing.
type source struct {
	io.Reader
	err error
}

func (s *source) Read(p []byte) (int, error) {
	n, err := s.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}
	return n, err
}
