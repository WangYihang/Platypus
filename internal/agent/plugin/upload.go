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

	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// File uploads in parts, see docs/design/resumable-upload.md. Go code and not
// a plugin: it keeps the owner of a replaced file, flushes to disk and hashes
// what is there. It writes only where sys-files-write may, and not without
// that plugin. Each step opens the checked folder once (uploadDir) and reaches
// the files through it, not by path.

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
	reply, err := r.uploadStepAsUser(ctx, stream, metadata)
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

// uploadStepAsUser runs the step as the user of the host that the call names,
// if any. Only the journal, which is the agent's, is used as the agent then:
// see loadUpload, saveUpload and dropUpload.
func (r *Registry) uploadStepAsUser(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) (reply *v2pb.FileUploadReply, err error) {
	u := runas.From(ctx)
	if u == nil {
		return r.uploadStep(ctx, stream, metadata)
	}
	if notRun := u.Do(func() { reply, err = r.uploadStep(ctx, stream, metadata) }); notRun != nil {
		return nil, uploadErr(runas.CodeCannotSwitch, "%v", notRun)
	}
	return reply, err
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
	defer context.AfterFunc(ctx, func() { endStreamRead(stream) })()

	switch step := req.GetStep().(type) {
	case *v2pb.FileUploadRequest_Open:
		return r.openUpload(ctx, id, step.Open)
	case *v2pb.FileUploadRequest_Part:
		return r.writePart(ctx, id, step.Part, stream)
	case *v2pb.FileUploadRequest_Finish:
		// The server sends nothing more: when it closes its side, nobody
		// wants the file under its name any longer.
		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		defer endStreamRead(stream)
		go func() {
			_, _ = io.Copy(io.Discard, stream)
			cancel(errServerGone)
		}()
		return r.finishUpload(ctx, id, step.Finish, stream)
	case *v2pb.FileUploadRequest_Abort:
		return r.abortUpload(ctx, id)
	}
	return nil, uploadErr("invalid", "unknown step")
}

// endStreamRead ends a read that waits on stream.
func endStreamRead(stream io.Closer) {
	if d, ok := stream.(interface{ SetReadDeadline(time.Time) error }); !ok || d.SetReadDeadline(time.Now()) != nil {
		_ = stream.Close()
	}
}

var errServerGone = uploadErr("incomplete", "the server ended the request")

// uploadTarget resolves path as sys-files-write would for a write. The
// function it returns says what else that plugin may write. With exact, path
// must be what it resolves to; openUploadDir follows no link that comes later.
func (r *Registry) uploadTarget(path string, exact bool) (string, allowFunc, error) {
	r.mu.RLock()
	l := r.plugins[uploadPluginID]
	r.mu.RUnlock()
	switch {
	case l == nil:
		return "", nil, uploadErr("denied", "plugin_not_installed: %s", uploadPluginID)
	case !l.entry.Enabled:
		return "", nil, uploadErr("denied", "plugin %s is disabled", uploadPluginID)
	case !l.pctx.granted[pluginbundle.CapFSWrite]:
		return "", nil, uploadErr("denied", "plugin %s may not write files", uploadPluginID)
	}
	target, err := l.pctx.checkFSWritePath(path)
	if err != nil {
		return "", nil, uploadErr("denied", "%v", err)
	}
	if exact && target != filepath.Clean(path) {
		return "", nil, errNotExact(path)
	}
	return target, l.pctx.fsWriteAllowed, nil
}

func errNotExact(path string) error {
	return uploadErr("target_changed", "a link is on the way to %s", path)
}

// LinkTo is what an upload to path would write when path itself is a link
// to something that exists, and "" otherwise.
func (r *Registry) LinkTo(ctx context.Context, path string) (to string) {
	look := func() {
		if target, _, err := r.uploadTarget(path, false); err == nil {
			to = linkTo(path, target)
		}
	}
	if u := runas.From(ctx); u == nil {
		look()
	} else if err := u.Do(look); err != nil {
		return ""
	}
	return to
}

// linkTo is target, to which path was resolved, if path itself is a link
// that leads somewhere.
func linkTo(path, target string) string {
	if link, err := os.Lstat(filepath.Clean(path)); err != nil || link.Mode()&fs.ModeSymlink == 0 {
		return ""
	}
	if info, err := os.Lstat(target); err != nil || info.Mode()&fs.ModeSymlink != 0 {
		return ""
	}
	return target
}

func (r *Registry) openUpload(ctx context.Context, id string, req *v2pb.FileUploadOpen) (*v2pb.FileUploadReply, error) {
	if req.GetSize() < 0 || req.GetPartSize() <= 0 || req.GetPartSize() > uploadMaxPartSize || req.GetKeepSeconds() < 0 {
		return nil, uploadErr("invalid", "bad size, part size or keep time")
	}
	target, allow, err := r.uploadTarget(req.GetPath(), req.GetExact())
	if err != nil {
		return nil, err
	}
	if u, err := r.loadUpload(id); err == nil {
		if err := u.checkUser(ctx); err != nil {
			return nil, err
		}
		return reopenUpload(u, req, allow)
	}
	dir := filepath.Dir(target)
	d, err := r.startUploadDir(target, req, allow)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	seen, old, err := d.replaceable(req.GetPath(), target, req.GetReplace())
	if err != nil {
		return nil, err
	}
	if err := r.checkRoom(dir, req.GetSize()); err != nil {
		return nil, err
	}

	u := &upload{
		ID: id, User: userName(ctx), Path: req.GetPath(), Target: target, Seen: seen,
		PartFile: filepath.Join(dir, ".platypus-upload-"+randomHex()+".part"),
		Size:     req.GetSize(), PartSize: req.GetPartSize(),
		Mode: req.GetMode() & uint32(fs.ModePerm), KeepSecs: keepSeconds(req.GetKeepSeconds()),
		Exact: req.GetExact(), SetOwner: ownerIDs(req.GetOwner()), SetMode: req.SetMode,
	}
	if u.Mode == 0 {
		u.Mode = 0o644
	}
	// The entry before the file, so that no crash leaves a file behind
	// that nobody knows of.
	if err := r.saveUpload(u); err != nil {
		return nil, err
	}
	if err := u.createPartFile(d, old); err != nil {
		return nil, errors.Join(err, r.dropUpload(u))
	}
	if err := r.saveUpload(u); err != nil {
		return nil, errors.Join(err, r.dropUpload(u))
	}
	return &v2pb.FileUploadReply{Target: seen.proto()}, nil
}

// startUploadDir opens the folder of target, and makes it if the upload may.
func (r *Registry) startUploadDir(target string, req *v2pb.FileUploadOpen, allow allowFunc) (*uploadDir, error) {
	d, err := openTargetDir(target, req.GetExact(), allow)
	if !errors.Is(err, fs.ErrNotExist) || !req.GetMkdirs() {
		return d, err
	}
	dir := filepath.Dir(target)
	if err := r.checkRoom(nearestDir(dir), req.GetSize()); err != nil {
		return nil, err
	}
	// 0750 as in hostFSWriteRange.
	if err := mkdirChecked(dir, 0o750, true, allow); err != nil {
		return nil, err
	}
	return openTargetDir(target, req.GetExact(), allow)
}

// openTargetDir is openUploadDir that says so when exact is what fails.
func openTargetDir(target string, exact bool, allow allowFunc) (*uploadDir, error) {
	d, err := openUploadDir(target, allow)
	if exact && leadsElsewhere(err) {
		return nil, errNotExact(target)
	}
	return d, err
}

// replaceable is statTarget for the start of an upload: a file that is
// there needs the user's consent and must be one a rename can replace.
func (d *uploadDir) replaceable(path, target string, consent bool) (targetInfo, fs.FileInfo, error) {
	seen, old, err := d.statTarget(target)
	if err != nil || !seen.Exists {
		return seen, old, err
	}
	if !consent {
		e := uploadErr("target_exists", "%s exists", target)
		e.reply.Target = seen.proto()
		e.reply.Target.LinkTo = linkTo(path, target)
		return seen, old, e
	}
	if isMountPoint(target) {
		return seen, old, uploadErr("target_unsupported", "%s is mounted there and cannot be replaced", target)
	}
	return seen, old, nil
}

// reopenUpload answers an open whose first answer was lost.
func reopenUpload(u *upload, req *v2pb.FileUploadOpen, allow allowFunc) (*v2pb.FileUploadReply, error) {
	if u.Path != req.GetPath() || u.Size != req.GetSize() || u.PartSize != req.GetPartSize() {
		return nil, uploadErr("invalid", "this upload id is in use for another file")
	}
	if u.Done {
		return nil, uploadErr("finished", "%s is complete", u.Target)
	}
	d, err := openUploadDir(u.PartFile, allow)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	f, info, err := u.openPart(d)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	return &v2pb.FileUploadReply{ReceivedBytes: info.Size(), Target: u.Seen.proto()}, nil
}

// createPartFile makes the part file in d, new and under no link. It takes
// the access rights of the file it will replace now, so that an agent
// that may not do that says so before the upload and not after it.
func (u *upload) createPartFile(d *uploadDir, old fs.FileInfo) error {
	mode := fs.FileMode(0o600)
	if old == nil && u.SetMode == nil {
		mode = fs.FileMode(u.Mode)
	}
	f, err := d.create(filepath.Base(u.PartFile), mode)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	u.PartID = d.fileID(info)
	if old == nil {
		// What the umask or the folder's default ACL left of it.
		u.Mode = uint32(info.Mode().Perm())
	}
	if err := u.takeAccess(d, f, info, old); err != nil {
		return err
	}
	return f.Chmod(0o600) // until it is complete; closes an ACL too
}

// takeAccess gives f what decides who may use it, but for the mode: the owner
// asked for, and the rest from old.
func (u *upload) takeAccess(d *uploadDir, f *os.File, info, old fs.FileInfo) error {
	owner := u.SetOwner
	if owner == nil {
		owner = ownerOf(old)
	}
	if err := takeOwner(f, info, owner); err != nil {
		return uploadErr("target_unsupported", "cannot set the owner of %s: %v", u.Target, err)
	}
	if old == nil {
		return nil
	}
	if err := takeAttrs(f, d, filepath.Base(u.Target)); err != nil {
		return uploadErr("target_unsupported", "cannot keep the access rights of %s: %v", u.Target, err)
	}
	return nil
}

func ownerIDs(o *v2pb.FileUploadOwner) *fileOwnerIDs {
	if o == nil {
		return nil
	}
	return &fileOwnerIDs{UID: o.GetUid(), GID: o.GetGid()}
}

// ownerOf is nil where there is no file, or the system does not say.
func ownerOf(info fs.FileInfo) *fileOwnerIDs {
	if info == nil {
		return nil
	}
	if uid, gid, ok := fileOwner(info); ok {
		return &fileOwnerIDs{UID: uid, GID: gid}
	}
	return nil
}

// takeOwner gives f the owner and group, if it has others.
func takeOwner(f *os.File, info fs.FileInfo, owner *fileOwnerIDs) error {
	if have := ownerOf(info); owner == nil || (have != nil && *have == *owner) {
		return nil
	}
	return f.Chown(int(owner.UID), int(owner.GID))
}

// openPart opens the part file, if it is still the one the agent made.
func (u *upload) openPart(d *uploadDir) (*os.File, fs.FileInfo, error) {
	name := filepath.Base(u.PartFile)
	seen, err := d.lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, uploadErr("parts_lost", "the part file is gone")
	}
	if err != nil {
		return nil, nil, err
	}
	if !u.owns(d, seen) {
		return nil, nil, uploadErr("parts_lost", "the part file was replaced")
	}
	f, err := d.open(name)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !u.owns(d, info) {
		err = uploadErr("parts_lost", "the part file was replaced")
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// openUpload is an upload that a step works on.
type openUpload struct {
	*upload
	dir  *uploadDir
	part *os.File // nil when it could not be opened
	info fs.FileInfo
}

func (o *openUpload) Close() {
	if o.part != nil {
		_ = o.part.Close()
	}
	if o.dir != nil {
		o.dir.Close()
	}
}

// openForStep loads an upload and opens its folder and its part file. The
// path is checked again: a folder may have become a link, or the plugin
// lost its permission. The caller closes the result, also after an error,
// unless it is nil.
func (r *Registry) openForStep(ctx context.Context, id string) (*openUpload, error) {
	u, err := r.loadUpload(id)
	if err != nil {
		return nil, err
	}
	if err := u.checkUser(ctx); err != nil {
		return nil, err
	}
	o := &openUpload{upload: u}
	if u.Done {
		return o, uploadErr("finished", "%s is complete", u.Target)
	}
	target, allow, err := r.uploadTarget(u.Path, u.Exact)
	if err != nil {
		return nil, err
	}
	if target != u.Target {
		return nil, uploadErr("denied", "%s leads to another place now", u.Path)
	}
	if o.dir, err = openTargetDir(target, u.Exact, allow); err != nil {
		return nil, err
	}
	o.part, o.info, err = u.openPart(o.dir)
	return o, err
}

func (r *Registry) writePart(ctx context.Context, id string, req *v2pb.FileUploadPart, stream io.Reader) (*v2pb.FileUploadReply, error) {
	u, err := r.openForStep(ctx, id)
	if u != nil {
		defer u.Close()
	}
	if err != nil {
		return nil, err
	}
	f, info := u.part, u.info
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
	u, err := r.openForStep(ctx, id)
	if u != nil {
		defer u.Close()
	}
	if u != nil && (u.Done || (u.part == nil && u.renamed())) {
		// The answer to an earlier finish was lost.
		return r.uploadDone(u.upload)
	}
	if err != nil {
		return nil, err
	}
	info := u.info
	if info.Size() != u.Size {
		return nil, uploadErr("parts_lost", "the part file has %d bytes, not %d", info.Size(), u.Size)
	}
	if err := r.checkUpload(ctx, u.upload, u.part, info, req.GetChain(), stream); err != nil {
		return nil, err
	}

	now, old, err := u.dir.statTarget(u.Target)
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
	if err := u.dress(u.dir, u.part, info, old); err != nil {
		return nil, err
	}
	if err := r.renameUpload(u); err != nil {
		return nil, err
	}
	return r.uploadDone(u.upload)
}

// renameUpload gives the part file the target's name.
func (r *Registry) renameUpload(u *openUpload) error {
	u.Renaming = true
	if err := r.saveUpload(u.upload); err != nil {
		return err
	}
	// Windows cannot rename an open file.
	err := u.part.Close()
	u.part = nil
	if err != nil {
		return err
	}
	if err := u.dir.rename(filepath.Base(u.PartFile), filepath.Base(u.Target)); err != nil {
		return err
	}
	u.dir.sync()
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
func (u *openUpload) renamed() bool {
	info, err := u.dir.lstat(filepath.Base(u.Target))
	return err == nil && u.Renaming && u.Checked != nil && u.owns(u.dir, info) &&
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
		_ = f.Close() // Windows cannot delete an open file.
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

// dress gives the finished file the access rights it was sent with, or those
// of the file it replaces. setuid and setgid are not carried over to content
// that somebody uploaded.
func (u *upload) dress(d *uploadDir, f *os.File, info, old fs.FileInfo) error {
	mode := fs.FileMode(u.Mode)
	if old != nil {
		mode = old.Mode().Perm()
	}
	if u.SetMode != nil {
		mode = fs.FileMode(*u.SetMode).Perm()
	}
	if err := u.takeAccess(d, f, info, old); err != nil {
		return err
	}
	// Last: it also sets the mask of an ACL.
	if err := f.Chmod(mode); err != nil {
		return err
	}
	return f.Sync()
}

func (r *Registry) abortUpload(ctx context.Context, id string) (*v2pb.FileUploadReply, error) {
	u, err := r.loadUpload(id)
	if err != nil {
		return nil, err
	}
	if runas.From(ctx) != nil { // the agent itself may end any
		if err := u.checkUser(ctx); err != nil {
			return nil, err
		}
	}
	if u.Done {
		return nil, uploadErr("finished", "%s is complete", u.Target)
	}
	return &v2pb.FileUploadReply{}, r.dropUpload(u)
}

// statTarget describes the file under the target's name; info is nil
// when there is none. Anything but a regular file is refused.
func (d *uploadDir) statTarget(target string) (targetInfo, fs.FileInfo, error) {
	info, err := d.lstat(filepath.Base(target))
	if errors.Is(err, fs.ErrNotExist) {
		return targetInfo{}, nil, nil
	}
	if err != nil {
		return targetInfo{}, nil, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		// The path is resolved: what is still a link leads nowhere.
		return targetInfo{}, nil, uploadErr("broken_link", "%s is a link that leads to no file", target)
	}
	if !info.Mode().IsRegular() {
		return targetInfo{}, nil, uploadErr("target_unsupported", "%s is not a regular file", target)
	}
	return targetInfo{Exists: true, Size: info.Size(), MTime: info.ModTime().UnixNano(), ID: d.fileID(info)}, info, nil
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
