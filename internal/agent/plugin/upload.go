package plugin

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// File uploads in parts (#565, docs/design/resumable-upload.md). Go code
// rather than a plugin: it keeps the owner of a replaced file, flushes to
// disk and hashes what is there. It writes only what sys-files-write
// may write, through the same path check, and not without that plugin.

const (
	uploadPluginID      = "com.platypus.sys-files-write"
	uploadMaxPartSize   = 1 << 30
	uploadCheckInterval = time.Second
)

var uploadIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// uploadError is a failure the server can act on; see FileUploadReply.
type uploadError struct {
	reply *v2pb.FileUploadReply
}

func (e *uploadError) Error() string { return e.reply.Error + ": " + e.reply.Message }

func uploadErr(code, format string, args ...any) *uploadError {
	return &uploadError{&v2pb.FileUploadReply{Error: code, Message: fmt.Sprintf(format, args...)}}
}

// serveFileUpload runs one step of an upload and answers it.
func (r *Registry) serveFileUpload(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) error {
	defer func() { _ = stream.Close() }()
	reply, err := r.uploadStep(ctx, stream, metadata)
	if err != nil {
		var ue *uploadError
		switch {
		case errors.As(err, &ue):
			reply = ue.reply
		case isDiskFull(err):
			reply = &v2pb.FileUploadReply{Error: "no_space", Message: err.Error()}
		default:
			reply = &v2pb.FileUploadReply{Error: "io", Message: err.Error()}
		}
	}
	// The answer first: a server that is gone does not hide why.
	return errors.Join(err, link.WriteFrame(stream, reply))
}

func (r *Registry) uploadStep(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) (*v2pb.FileUploadReply, error) {
	var req v2pb.FileUploadRequest
	if err := proto.Unmarshal(metadata, &req); err != nil {
		return nil, uploadErr("invalid", "parse request: %v", err)
	}
	id := req.GetUploadId()
	if !uploadIDPattern.MatchString(id) {
		return nil, uploadErr("invalid", "bad upload id")
	}
	ctx, release, err := r.writers.acquire(ctx, id)
	if err != nil {
		return nil, err
	}
	defer release()
	// A read that waits for bytes ends when a newer stream takes over.
	// By a deadline, which leaves the stream open for the answer; and a
	// yamux stream closed here would still wait for the other side.
	defer context.AfterFunc(ctx, func() {
		if d, ok := stream.(interface{ SetReadDeadline(time.Time) error }); ok && d.SetReadDeadline(time.Now()) == nil {
			return
		}
		_ = stream.Close()
	})()

	switch step := req.GetStep().(type) {
	case *v2pb.FileUploadRequest_Open:
		return r.openUpload(id, step.Open)
	case *v2pb.FileUploadRequest_Part:
		return r.writePart(ctx, id, step.Part, stream)
	case *v2pb.FileUploadRequest_Finish:
		return r.finishUpload(ctx, id, step.Finish, stream)
	case *v2pb.FileUploadRequest_Abort:
		return r.abortUpload(id)
	}
	return nil, uploadErr("invalid", "unknown step")
}

// uploadTarget resolves path as sys-files-write would for a write.
func (r *Registry) uploadTarget(path string) (string, error) {
	r.mu.RLock()
	l := r.plugins[uploadPluginID]
	r.mu.RUnlock()
	switch {
	case l == nil:
		return "", uploadErr("denied", "plugin %s is not installed", uploadPluginID)
	case !l.entry.Enabled:
		return "", uploadErr("denied", "plugin %s is disabled", uploadPluginID)
	case !l.pctx.granted[CapFSWrite]:
		return "", uploadErr("denied", "plugin %s may not write files", uploadPluginID)
	}
	target, err := l.pctx.checkFSWritePath(path)
	if err != nil {
		return "", uploadErr("denied", "%v", err)
	}
	return target, nil
}

func (r *Registry) openUpload(id string, req *v2pb.FileUploadOpen) (*v2pb.FileUploadReply, error) {
	if req.GetSize() < 0 || req.GetPartSize() <= 0 || req.GetPartSize() > uploadMaxPartSize || req.GetKeepSeconds() < 0 {
		return nil, uploadErr("invalid", "bad size, part size or keep time")
	}
	target, err := r.uploadTarget(req.GetPath())
	if err != nil {
		return nil, err
	}
	if u, err := r.loadUpload(id); err == nil {
		return reopenUpload(u, req)
	}
	seen, old, err := replaceable(target, req.GetReplace())
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(target)
	if err := r.checkRoom(nearestDir(dir), req.GetSize()); err != nil {
		return nil, err
	}
	if req.GetMkdirs() {
		// 0750 as in hostFSWriteRange.
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}

	u := &upload{
		ID: id, Path: req.GetPath(), Target: target, Seen: seen,
		PartFile: filepath.Join(dir, ".platypus-upload-"+randomHex()+".part"),
		Size:     req.GetSize(), PartSize: req.GetPartSize(),
		Mode: req.GetMode() & uint32(fs.ModePerm), KeepSecs: keepSeconds(req.GetKeepSeconds()),
	}
	if u.Mode == 0 {
		u.Mode = 0o644
	}
	// The entry before the file, so that no crash leaves a file behind
	// that nobody knows of.
	if err := r.saveUpload(u); err != nil {
		return nil, err
	}
	if err := u.createPartFile(old); err != nil {
		return nil, errors.Join(err, r.dropUpload(u))
	}
	if err := r.saveUpload(u); err != nil {
		return nil, errors.Join(err, r.dropUpload(u))
	}
	return &v2pb.FileUploadReply{Target: seen.proto()}, nil
}

// replaceable is statTarget for the start of an upload: a file that is
// there needs the user's consent and must be one a rename can replace.
func replaceable(target string, consent bool) (targetInfo, fs.FileInfo, error) {
	seen, old, err := statTarget(target)
	if err != nil || !seen.Exists {
		return seen, old, err
	}
	if !consent {
		e := uploadErr("target_exists", "%s exists", target)
		e.reply.Target = seen.proto()
		return seen, old, e
	}
	if isMountPoint(target) {
		return seen, old, uploadErr("target_unsupported", "%s is mounted there and cannot be replaced", target)
	}
	return seen, old, nil
}

// reopenUpload answers an open whose first answer was lost.
func reopenUpload(u *upload, req *v2pb.FileUploadOpen) (*v2pb.FileUploadReply, error) {
	if u.Path != req.GetPath() || u.Size != req.GetSize() || u.PartSize != req.GetPartSize() {
		return nil, uploadErr("invalid", "this upload id is in use for another file")
	}
	if u.Done {
		return nil, uploadErr("finished", "%s is complete", u.Target)
	}
	f, info, err := u.openPart()
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	return &v2pb.FileUploadReply{ReceivedBytes: info.Size(), Target: u.Seen.proto()}, nil
}

// createPartFile makes the part file, new and under no link. It takes
// the access rights of the file it will replace now, so that an agent
// that may not do that says so before the upload and not after it.
func (u *upload) createPartFile(old fs.FileInfo) error {
	mode := fs.FileMode(0o600)
	if old == nil {
		mode = fs.FileMode(u.Mode)
	}
	f, err := os.OpenFile(u.PartFile, os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	u.PartID = fileID(u.PartFile, info)
	if old == nil {
		// What the umask or the folder's default ACL left of it.
		u.Mode = uint32(info.Mode().Perm())
	}
	if err := u.takeAccess(f, info, old); err != nil {
		return err
	}
	return f.Chmod(0o600) // until it is complete; closes an ACL too
}

// takeAccess gives f what decides who may use old, but for the mode.
func (u *upload) takeAccess(f *os.File, info, old fs.FileInfo) error {
	if old == nil {
		return nil
	}
	if err := takeOwner(f, info, old); err != nil {
		return uploadErr("target_unsupported", "cannot keep the owner of %s: %v", u.Target, err)
	}
	if err := takeAttrs(f, u.Target); err != nil {
		return uploadErr("target_unsupported", "cannot keep the access rights of %s: %v", u.Target, err)
	}
	return nil
}

// takeOwner gives f the owner and group of old, if they differ.
func takeOwner(f *os.File, info, old fs.FileInfo) error {
	uid, gid, ok := fileOwner(old)
	if haveUID, haveGID, _ := fileOwner(info); !ok || (uid == haveUID && gid == haveGID) {
		return nil
	}
	return f.Chown(int(uid), int(gid))
}

// openPart opens the part file, if it is still the one the agent made.
func (u *upload) openPart() (*os.File, fs.FileInfo, error) {
	seen, err := os.Lstat(u.PartFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, uploadErr("parts_lost", "the part file is gone")
	}
	if err != nil {
		return nil, nil, err
	}
	if !u.owns(u.PartFile, seen) {
		return nil, nil, uploadErr("parts_lost", "the part file was replaced")
	}
	f, err := os.OpenFile(u.PartFile, os.O_RDWR|openNoFollow, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !os.SameFile(seen, info) {
		err = uploadErr("parts_lost", "the part file was replaced")
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// openForStep loads an upload and opens its part file. The path is
// checked again: a folder may have become a link, or the plugin lost
// its permission.
func (r *Registry) openForStep(id string) (*upload, *os.File, fs.FileInfo, error) {
	u, err := r.loadUpload(id)
	if err != nil {
		return nil, nil, nil, err
	}
	if u.Done {
		return u, nil, nil, uploadErr("finished", "%s is complete", u.Target)
	}
	target, err := r.uploadTarget(u.Path)
	if err != nil {
		return nil, nil, nil, err
	}
	if target != u.Target {
		return nil, nil, nil, uploadErr("denied", "%s leads to another place now", u.Path)
	}
	f, info, err := u.openPart()
	return u, f, info, err
}

func (r *Registry) writePart(ctx context.Context, id string, req *v2pb.FileUploadPart, stream io.Reader) (*v2pb.FileUploadReply, error) {
	u, f, info, err := r.openForStep(id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	off := req.GetOffset()
	if off < 0 || off >= u.Size || off%u.PartSize != 0 {
		return nil, uploadErr("invalid", "no part starts at %d", off)
	}
	if info.Size() < off {
		return nil, uploadErr("parts_lost", "the part file has %d bytes, not %d", info.Size(), off)
	}
	end := min(off+u.PartSize, u.Size)
	if err := copyPart(ctx, f, off, end, stream); err != nil {
		return nil, err
	}
	if err := f.Sync(); err != nil {
		return nil, err
	}
	return &v2pb.FileUploadReply{ReceivedBytes: end}, nil
}

// copyPart writes the stream's chunks to f from off; they must end at end.
func copyPart(ctx context.Context, f *os.File, off, end int64, stream io.Reader) error {
	for {
		var ch v2pb.FileChunk
		if err := link.ReadFrame(stream, &ch); err != nil {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			return uploadErr("incomplete", "%d bytes missing: %v", end-off, err)
		}
		if ch.GetError() != "" {
			return uploadErr("incomplete", "%s", ch.GetError())
		}
		if int64(len(ch.GetData())) > end-off {
			return uploadErr("invalid", "the part is too long")
		}
		n, err := f.WriteAt(ch.GetData(), off)
		if err != nil {
			return err
		}
		off += int64(n)
		if ch.GetEof() {
			break
		}
	}
	if off != end {
		return uploadErr("incomplete", "%d bytes missing", end-off)
	}
	return nil
}

func (r *Registry) finishUpload(ctx context.Context, id string, req *v2pb.FileUploadFinish, stream io.Writer) (*v2pb.FileUploadReply, error) {
	u, f, info, err := r.openForStep(id)
	if u != nil && (u.Done || (f == nil && u.renamed())) {
		// The answer to an earlier finish was lost.
		return r.uploadDone(u)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if info.Size() != u.Size {
		return nil, uploadErr("parts_lost", "the part file has %d bytes, not %d", info.Size(), u.Size)
	}
	if err := r.checkUpload(ctx, u, f, info, req.GetChain(), stream); err != nil {
		return nil, err
	}

	now, old, err := statTarget(u.Target)
	if err != nil {
		return nil, err
	}
	if now != u.Seen && !req.GetReplace() {
		e := uploadErr("target_changed", "%s appeared or changed during the upload", u.Target)
		e.reply.Target = now.proto()
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if err := u.dress(f, info, old); err != nil {
		return nil, err
	}
	if err := r.renameUpload(u, f); err != nil {
		return nil, err
	}
	return r.uploadDone(u)
}

// renameUpload gives the part file, open as f, the target's name.
func (r *Registry) renameUpload(u *upload, f *os.File) error {
	u.Renaming = true
	if err := r.saveUpload(u); err != nil {
		return err
	}
	// Windows cannot rename an open file.
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(u.PartFile, u.Target); err != nil {
		return err
	}
	syncDir(filepath.Dir(u.Target))
	return nil
}

func (r *Registry) uploadDone(u *upload) (*v2pb.FileUploadReply, error) {
	if !u.Done {
		u.Done = true
		if err := r.saveUpload(u); err != nil {
			// The file has its name; a repeated finish finds that out.
			log.L.Warn("upload.journal", "upload_id", u.ID, "error", err.Error())
		}
		log.L.Info("upload.done", "upload_id", u.ID, "path", u.Target, "bytes", u.Size)
	}
	return &v2pb.FileUploadReply{Done: true, CheckedBytes: u.Size, ReceivedBytes: u.Size}, nil
}

// renamed reports whether the agent stopped between the rename and
// writing that down: the target is then the file it checked.
func (u *upload) renamed() bool {
	info, err := os.Lstat(u.Target)
	return err == nil && u.Renaming && u.Checked != nil && u.owns(u.Target, info) &&
		info.Size() == u.Size && info.ModTime().UnixNano() == u.Checked.MTime
}

// checkUpload reads the part file from disk and compares it with chain.
// A file that passed is not read again unless it changed.
func (r *Registry) checkUpload(ctx context.Context, u *upload, f *os.File, info fs.FileInfo, chain []byte, stream io.Writer) error {
	mtime := info.ModTime().UnixNano()
	if c := u.Checked; c != nil && c.MTime == mtime && bytes.Equal(c.Chain, chain) {
		return nil
	}
	got, err := chainOf(ctx, f, u.PartSize, stream)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, chain) {
		return errors.Join(uploadErr("checksum", "the file on the host is not what was sent"), r.dropUpload(u))
	}
	u.Checked = &checkedFile{Chain: chain, MTime: mtime}
	return r.saveUpload(u)
}

// chainOf computes the chain of FileUploadFinish over f, reporting to
// stream how far it is.
func chainOf(ctx context.Context, f io.Reader, partSize int64, stream io.Writer) ([]byte, error) {
	chain := make([]byte, sha256.Size)
	part := sha256.New()
	var checked int64
	for last := time.Now(); ; {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		part.Reset()
		n, err := io.CopyN(part, f, partSize)
		if err != nil && err != io.EOF {
			return nil, err
		}
		if n == 0 {
			return chain, nil
		}
		next := sha256.Sum256(part.Sum(chain))
		chain = next[:]
		checked += n
		if time.Since(last) >= uploadCheckInterval {
			last = time.Now()
			if err := link.WriteFrame(stream, &v2pb.FileUploadReply{CheckedBytes: checked}); err != nil {
				return nil, err
			}
		}
	}
}

// dress gives the finished file the access rights of the file it
// replaces. setuid and setgid are not carried over to content
// that somebody uploaded.
func (u *upload) dress(f *os.File, info, old fs.FileInfo) error {
	mode := fs.FileMode(u.Mode)
	if old != nil {
		mode = old.Mode().Perm()
	}
	if err := u.takeAccess(f, info, old); err != nil {
		return err
	}
	// Last: it also sets the mask of an ACL.
	if err := f.Chmod(mode); err != nil {
		return err
	}
	return f.Sync()
}

func (r *Registry) abortUpload(id string) (*v2pb.FileUploadReply, error) {
	u, err := r.loadUpload(id)
	if err != nil {
		return nil, err
	}
	if u.Done {
		return nil, uploadErr("finished", "%s is complete", u.Target)
	}
	return &v2pb.FileUploadReply{}, r.dropUpload(u)
}

// statTarget describes the file under the target's name; info is nil
// when there is none. Anything but a regular file is refused.
func statTarget(target string) (targetInfo, fs.FileInfo, error) {
	info, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return targetInfo{}, nil, nil
	}
	if err != nil {
		return targetInfo{}, nil, err
	}
	if !info.Mode().IsRegular() {
		return targetInfo{}, nil, uploadErr("target_unsupported", "%s is not a regular file", target)
	}
	return targetInfo{Exists: true, Size: info.Size(), MTime: info.ModTime().UnixNano(), ID: fileID(target, info)}, info, nil
}

// nearestDir is dir, or the first of its parents that exists.
func nearestDir(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			return dir
		}
		dir = filepath.Dir(dir)
	}
}

// checkRoom refuses an upload that cannot fit beside the others still
// under way on the same disk.
func (r *Registry) checkRoom(dir string, size int64) error {
	usage, err := disk.Usage(dir)
	if err != nil {
		return err
	}
	if usage.Total == 0 {
		return nil // this file system does not say
	}
	needed, on := size, diskOf(dir)
	for _, u := range r.uploads() {
		if u.Done || diskOf(filepath.Dir(u.PartFile)) != on {
			continue
		}
		if info, err := os.Lstat(u.PartFile); err == nil {
			needed += max(0, u.Size-info.Size())
		}
	}
	if usage.Free >= uint64(needed) {
		return nil
	}
	e := uploadErr("no_space", "%d bytes needed, %d free", needed, usage.Free)
	e.reply.NeededBytes, e.reply.FreeBytes = needed, int64(usage.Free)
	return e
}

// isMountPoint reports whether path itself is mounted, as single files
// are into containers. Such a file can be written but not renamed over.
func isMountPoint(path string) bool {
	mounts, err := disk.Partitions(true)
	if err != nil {
		return false // the rename will tell
	}
	return slices.ContainsFunc(mounts, func(m disk.PartitionStat) bool { return m.Mountpoint == path })
}

func keepSeconds(asked int64) int64 {
	if asked == 0 {
		return int64(uploadKeepDefault / time.Second)
	}
	return min(asked, int64(uploadKeepMax/time.Second))
}

func randomHex() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// uploadWriters lets one stream at a time work on an upload.
type uploadWriters struct {
	mu   sync.Mutex
	busy map[string]*uploadWriter
}

type uploadWriter struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

var errSuperseded = uploadErr("superseded", "a newer request took the upload over")

// acquire ends the stream that works on id, if any, waits for it, and
// gives id to the caller until release. The returned context ends when
// the next one comes.
func (w *uploadWriters) acquire(parent context.Context, id string) (context.Context, func(), error) {
	for {
		w.mu.Lock()
		cur := w.busy[id]
		if cur == nil {
			ctx, cancel := context.WithCancelCause(parent)
			release := w.takeLocked(id, cancel)
			w.mu.Unlock()
			return ctx, release, nil
		}
		w.mu.Unlock()
		cur.cancel(errSuperseded)
		select {
		case <-cur.done:
		case <-parent.Done():
			return nil, nil, context.Cause(parent)
		}
	}
}

// tryAcquire is acquire for the clean-up, which disturbs nobody.
func (w *uploadWriters) tryAcquire(id string) (release func(), free bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy[id] != nil {
		return nil, false
	}
	return w.takeLocked(id, func(error) {}), true
}

func (w *uploadWriters) takeLocked(id string, cancel context.CancelCauseFunc) (release func()) {
	if w.busy == nil {
		w.busy = map[string]*uploadWriter{}
	}
	me := &uploadWriter{cancel: cancel, done: make(chan struct{})}
	w.busy[id] = me
	return func() {
		w.mu.Lock()
		delete(w.busy, id)
		w.mu.Unlock()
		cancel(nil)
		close(me.done)
	}
}
