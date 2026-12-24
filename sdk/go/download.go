package platypus

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const newFileMode fs.FileMode = 0o666 // less the umask

// Download copies the file remote on the host to local. local appears once all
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
	err = errors.Join(h.download(ctx, remote, f), f.Close())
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

func (h *Host) download(ctx context.Context, remote string, to io.Writer) error {
	project, err := h.client.ProjectID(ctx)
	if err != nil {
		return err
	}
	res, err := h.client.api.FSDownload(ctx, project, h.AgentID, remote, nil)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if _, err := io.Copy(to, res.Body); err != nil {
		return fmt.Errorf("%s: %w", remote, err)
	}
	return nil
}
