package platypus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

const uploadCleanup = 10 * time.Second

// Upload copies the file local to remote, an absolute path on the host. It is
// sent in parts and goes on after a broken connection. remote appears once all
// of it is there. If there is one already, the error has the code
// already_exists, unless Replace is given.
func (h *Host) Upload(ctx context.Context, local, remote string, opts ...CopyOption) error {
	o := newCopyOptions(opts)
	f, err := os.Open(local) //nolint:gosec // G304: the file that the caller asks for
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	before, err := f.Stat()
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", local)
	}
	project, err := h.client.ProjectID(ctx)
	if err != nil {
		return err
	}
	u := &upload{api: h.client.api, project: project, agent: h.AgentID, replace: o.replace, progress: o.progress, chain: make([]byte, sha256.Size)}
	if err := u.start(ctx, filepath.Base(local), remote, before.Size()); err != nil {
		return err
	}
	if err = u.send(ctx, f); err == nil {
		err = unchanged(f, before)
	}
	if err == nil {
		err = u.finish(ctx)
	}
	if err != nil {
		u.cancel(ctx)
		return fmt.Errorf("%s: %w", local, err)
	}
	return nil
}

// unchanged refuses a mix of two versions of the file.
func unchanged(f *os.File, before os.FileInfo) error {
	now, err := f.Stat()
	if err == nil && (now.Size() != before.Size() || !now.ModTime().Equal(before.ModTime())) {
		err = errors.New("the file changed while it was copied")
	}
	return err
}

// upload is one upload in parts.
type upload struct {
	api                *api.Client
	project, agent, id string
	replace            bool
	progress           func(done, total int64)
	partSize, size     int64
	at                 int64  // what the host has
	chain              []byte // the checksum of that (api.UploadStatus)
}

func (u *upload) start(ctx context.Context, name, remote string, size int64) error {
	st, err := u.api.FSUploadStart(ctx, u.project, u.agent, &api.UploadStartBody{FileName: &name, Path: remote, Size: size, Replace: &u.replace})
	if err != nil {
		return err
	}
	if st.PartSize <= 0 {
		return fmt.Errorf("%w: no part size", api.ErrNotPlatypus)
	}
	u.id, u.partSize, u.size = st.TransferID, st.PartSize, size
	return nil
}

func (u *upload) send(ctx context.Context, f io.ReaderAt) error {
	buf := make([]byte, min(u.partSize, u.size))
	u.progress(0, u.size)
	for u.at < u.size {
		part := buf[:min(u.partSize, u.size-u.at)]
		if n, err := f.ReadAt(part, u.at); n < len(part) {
			return err
		}
		if err := u.sendPart(ctx, part); err != nil {
			return err
		}
		u.progress(u.at, u.size)
	}
	return nil
}

// sendPart sends the next part until the host has it.
func (u *upload) sendPart(ctx context.Context, part []byte) error {
	sum := sha256.Sum256(part)
	next := sha256.Sum256(append(bytes.Clone(u.chain), sum[:]...))
	digest := "sha-256=:" + base64.StdEncoding.EncodeToString(sum[:]) + ":"
	st, err := u.persist(ctx, func() (*api.UploadStatus, error) {
		return u.api.FSUploadPart(ctx, u.project, u.agent, u.id, u.at, hex.EncodeToString(u.chain), &api.FSUploadPartQuery{ContentDigest: digest}, bytes.NewReader(part))
	}, func(st *api.UploadStatus) bool { return st.Received != u.at })
	if err != nil {
		return err
	}
	if st.Received != u.at+int64(len(part)) || !strings.EqualFold(st.Chain, hex.EncodeToString(next[:])) {
		return errors.New("the host has other bytes than were sent")
	}
	u.at, u.chain = st.Received, next[:]
	return nil
}

// finish has the host check the file and give it its name, and waits for that.
func (u *upload) finish(ctx context.Context) error {
	st, err := u.persist(ctx, func() (*api.UploadStatus, error) {
		return u.api.FSUploadFinish(ctx, u.project, u.agent, u.id, &api.UploadFinishBody{Replace: &u.replace})
	}, func(st *api.UploadStatus) bool { return st.Status != "running" || st.State != "open" })
	for wait := 100 * time.Millisecond; err == nil; wait = min(2*wait, 2*time.Second) {
		switch {
		case st.Status == "done":
			return nil
		case st.Status != "running", st.State == "open":
			return fmt.Errorf("the host did not take it: %s", st.Error)
		case st.State == "target_changed":
			return errors.New("the file on the host changed meanwhile")
		}
		if err = pause(ctx, wait); err == nil {
			st, err = u.persist(ctx, u.status(ctx), func(*api.UploadStatus) bool { return true })
		}
	}
	return err
}

func (u *upload) status(ctx context.Context) func() (*api.UploadStatus, error) {
	return func() (*api.UploadStatus, error) { return u.api.FSUploadStatus(ctx, u.project, u.agent, u.id) }
}

// persist does a step of the upload. After a failure that passes it asks where
// the upload is, and does the step again unless that says that it is done.
func (u *upload) persist(ctx context.Context, step func() (*api.UploadStatus, error), done func(*api.UploadStatus) bool) (*api.UploadStatus, error) {
	st, err := step()
	for try := 0; err != nil && passes(ctx, err, try+1) && try < copyTries; try++ {
		if pauseErr := pause(ctx, min(time.Second<<try, copyMaxPause)); pauseErr != nil {
			return nil, pauseErr
		}
		now, statusErr := u.status(ctx)()
		switch {
		case statusErr != nil:
			err = statusErr
		case done(now):
			return now, nil
		default:
			st, err = step()
		}
	}
	return st, err
}

// passes: a later try may work, after so many failures in a row. The position is
// at another place if an answer was lost.
func passes(ctx context.Context, err error, failures int) bool {
	e, answered := errors.AsType[*Error](err)
	if !answered {
		return ctx.Err() == nil && !errors.Is(err, api.ErrNotPlatypus)
	}
	switch e.Code {
	case api.CodeOffline, api.CodeUnavailable, api.CodeTimeout, api.CodeRequestTimeout, api.CodeRateLimited, api.CodeUploadPosition:
		return true
	case api.CodeUpstream:
		return failures < upstreamTries
	case "": // a proxy, while the server restarts
		return e.Status >= 500
	}
	return false
}

// cancel has the host delete what it has. If that fails too, the host does it
// by itself later.
func (u *upload) cancel(ctx context.Context) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), uploadCleanup)
	defer stop()
	_ = u.api.CancelTransfer(ctx, u.project, u.id)
}
