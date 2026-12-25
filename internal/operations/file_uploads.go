package operations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Uploads in parts that survive a broken connection, a restart of the
// server and a reload of the page (docs/design/resumable-upload.md).
// The contents are on the host only, unlike those of held_files.go. The database has the position and
// the checksum so far, so any replica can take the next request.

const (
	maxOpenUploads  = 20 // per user
	maxUploadName   = 255
	uploadBeat      = 5 * time.Second // sign of life of a finish
	uploadStale     = 3 * uploadBeat
	uploadSweep     = time.Hour
	uploadTick      = 500 * time.Millisecond // between two events of a part
	uploadExpired   = "expired: nothing was sent for too long"
	uploadLostParts = "the host no longer has the data that was sent"
)

// UploadPolicy is what an admin sets for uploads (*settings.Registry).
type UploadPolicy interface {
	UploadKeep() time.Duration
	UploadMaxBytes() int64 // 0 = no limit
}

// FileUploads runs the uploads in parts.
type FileUploads struct {
	db     *storage.DB
	links  *core.AgentLinkService
	policy UploadPolicy
	audit  *TransferAudit
	// OnChange, when set, is told about every change of an upload; u is
	// nil once it has ended.
	OnChange func(ft *storage.FileTransfer, u *storage.FileUpload)
	now      func() time.Time
}

// NewFileUploads returns the uploads kept in db, over links to agents.
// A nil audit writes no activity rows.
func NewFileUploads(db *storage.DB, links *core.AgentLinkService, policy UploadPolicy, audit *TransferAudit) *FileUploads {
	return &FileUploads{db: db, links: links, policy: policy, audit: audit, now: time.Now}
}

// UploadStatus tells a client where an upload is.
type UploadStatus struct {
	TransferID string `json:"transfer_id"`
	// Status is the transfer's: running until the upload has ended.
	Status string `json:"status"`
	// State of a running upload: open, finishing, or target_changed
	// (finish again with replace, or cancel).
	State string `json:"state,omitempty"`
	// Error is why the last finish, or the whole upload, failed.
	Error    string `json:"error,omitempty"`
	Size     int64  `json:"size"`
	PartSize int64  `json:"part_size,omitempty"`
	// Received bytes are on the host; the next part starts there.
	Received int64 `json:"received"`
	// Chain is the checksum of what was received, in hex: 32 zero bytes,
	// then for each part SHA-256(chain before + SHA-256(part)).
	Chain     string        `json:"chain,omitempty"`
	Target    *UploadTarget `json:"target,omitempty"`
	ExpiresAt string        `json:"expires_at,omitempty"`
}

// UploadTarget is the file an upload would replace.
type UploadTarget struct {
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modified_at"`
	// LinkTo is set when the path itself is a link: the file it leads to,
	// which is the one that is replaced.
	LinkTo string `json:"link_to,omitempty"`
}

func msTime(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339) }

func uploadStatus(ft *storage.FileTransfer, u *storage.FileUpload) *UploadStatus {
	st := &UploadStatus{TransferID: ft.ID, Status: ft.Status, Error: ft.ErrorMessage, Size: ft.TotalBytes, Received: ft.BytesTransferred}
	if u == nil {
		return st
	}
	st.State, st.Error, st.PartSize = u.State, u.Error, u.PartSize
	st.Received, st.Chain, st.ExpiresAt = u.Received, u.Chain, msTime(u.ExpiresMs)
	if u.State == storage.UploadTargetChanged {
		st.Target = &UploadTarget{Size: u.TargetSize, ModifiedAt: msTime(u.TargetMTimeMs)}
	}
	return st
}

// UploadTargetExists is the cause of an already_exists error.
type UploadTargetExists struct{ Target UploadTarget }

func (e *UploadTargetExists) Error() string { return "the target exists" }

// UploadPosition is the cause of an upload_position error.
type UploadPosition struct{ Status *UploadStatus }

func (e *UploadPosition) Error() string { return "the upload is at another position" }

// UploadStart is a request to start an upload.
type UploadStart struct {
	ID       string // of the transfer
	Path     string
	FileName string // on the user's computer
	Size     int64
	Mkdirs   bool
	Replace  bool
	// Again is an upload that has ended, for the same file as the same user: Path
	// and Dropped are then those of it.
	Again string
	storage.Dropped
}

func (m *FileUploads) checkStart(ctx context.Context, files *HostFiles, userID string, req *UploadStart) error {
	switch limit := m.policy.UploadMaxBytes(); {
	case req.Path == "":
		return Errorf(apierror.CodeInvalidArgument, "path is required")
	case req.Size < 0:
		return Errorf(apierror.CodeInvalidArgument, "size must not be negative")
	case limit > 0 && req.Size > limit:
		return Errorf(apierror.CodeTooLarge, "the file has %d bytes; this server allows %d", req.Size, limit)
	case !plugincompat.Resolve(files.Host.AgentSupport).HasFeature(plugincompat.FeatureFileUploadParts):
		return uploadNeedsUpgrade()
	}
	n, err := m.db.FileUploads().CountOpen(ctx, userID)
	if err != nil {
		return uploadDBError(err)
	}
	if n >= maxOpenUploads {
		return tooManyUploads()
	}
	return nil
}

func tooManyUploads() error {
	return Errorf(apierror.CodeConflict, "%d of your uploads are unfinished; continue or cancel one first", maxOpenUploads)
}

func uploadDBError(err error) error {
	return &Error{Kind: apierror.CodeInternal, Msg: "uploads", Err: err}
}

// Start opens an upload on the host. The agent comes first: if the
// server stops in between, the agent deletes the empty file by itself.
func (m *FileUploads) Start(ctx context.Context, files *HostFiles, userID string, req UploadStart) (*UploadStatus, error) {
	if err := m.startAgain(ctx, files.Host, userID, &req); err != nil {
		return nil, err
	}
	files, err := files.asDropped(&req.Dropped)
	if err != nil {
		return nil, err
	}
	if err := m.checkStart(ctx, files, userID, &req); err != nil {
		return nil, err
	}
	ft := &storage.FileTransfer{
		ID: req.ID, ProjectID: files.Host.ProjectID, HostID: files.Host.ID, UserID: userID,
		Direction: storage.TransferDirectionUpload, Kind: storage.TransferKindFile,
		PathsJSON: TransferPath(req.Path), Status: storage.TransferStatusRunning,
		TotalBytes: req.Size, StartedAt: m.now().UTC(), Dropped: req.Dropped,
	}
	keep := m.policy.UploadKeep()
	_, err = uploadStep(ctx, files, &v2pb.FileUploadRequest{UploadId: ft.ID, Step: &v2pb.FileUploadRequest_Open{
		Open: &v2pb.FileUploadOpen{Path: req.Path, Size: req.Size, PartSize: UploadPartSize,
			Mkdirs: req.Mkdirs, Replace: req.Replace, Exact: req.Exact, KeepSeconds: int64(keep / time.Second)},
	}})
	if err != nil {
		return nil, m.startFailed(ctx, files, ft, err)
	}
	u := &storage.FileUpload{
		FileName: cutName(req.FileName), PartSize: UploadPartSize,
		Chain: hex.EncodeToString(make([]byte, sha256.Size)), Keep: keep,
	}
	if err := m.db.FileUploads().Create(ctx, ft, u, maxOpenUploads, m.now()); err != nil {
		_ = abortUpload(context.WithoutCancel(ctx), files, ft.ID)
		if errors.Is(err, storage.ErrTooManyUploads) {
			return nil, tooManyUploads()
		}
		return nil, uploadDBError(err)
	}
	m.changed(ft, u)
	return uploadStatus(ft, u), nil
}

// startFailed records a start the agent refused as a failed transfer,
// as for any upload; that the target exists is only a question.
func (m *FileUploads) startFailed(ctx context.Context, files *HostFiles, ft *storage.FileTransfer, err error) error {
	out := uploadStepError(err)
	var re *uploadReplyError
	if errors.As(err, &re) && re.reply.GetError() == "target_exists" {
		t := re.reply.GetTarget()
		return &Error{Kind: apierror.CodeAlreadyExists, Msg: out.Error(), Err: &UploadTargetExists{UploadTarget{
			Size: t.GetSize(), ModifiedAt: msTime(t.GetMtimeUnixNano() / int64(time.Millisecond)), LinkTo: t.GetLinkTo()}}}
	}
	ctx = context.WithoutCancel(ctx)
	m.setOutcome(ft, storage.TransferStatusFailed, out.Error())
	repo := m.db.FileTransfers()
	if dbErr := errors.Join(repo.Create(ctx, ft), repo.Finish(ctx, ft.ID, ft.Status, 0, 0, ft.ErrorMessage, *ft.FinishedAt)); dbErr != nil {
		log.Warn("file_transfer create (upload): %v", dbErr)
	}
	m.changed(ft, nil)
	m.audit.On(files).Finished(ft, "upload.file", transferPath(ft), nil)
	return out
}

func cutName(s string) string {
	if len(s) > maxUploadName {
		return strings.ToValidUTF8(s[:maxUploadName], "")
	}
	return s
}

func (m *FileUploads) changed(ft *storage.FileTransfer, u *storage.FileUpload) {
	if m.OnChange != nil {
		m.OnChange(ft, u)
	}
}

// load returns the upload id of the user on the host; u is nil when it
// has ended. Only who started an upload may see and continue it here.
func (m *FileUploads) load(ctx context.Context, host *storage.Host, userID, id string) (ft *storage.FileTransfer, u *storage.FileUpload, err error) {
	ft, err = m.db.FileTransfers().Get(ctx, id)
	if errors.Is(err, storage.ErrNotFound) || (err == nil &&
		(ft.ProjectID != host.ProjectID || ft.HostID != host.ID || ft.Direction != storage.TransferDirectionUpload)) {
		return nil, nil, Errorf(apierror.CodeNotFound, "no such upload to this host")
	}
	if err != nil {
		return nil, nil, uploadDBError(err)
	}
	if ft.UserID != userID {
		return nil, nil, Errorf(apierror.CodeForbidden, "only who started an upload can continue it")
	}
	u, err = m.db.FileUploads().Get(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		// It may have ended since ft was read.
		if ft, err = m.db.FileTransfers().Get(ctx, id); err == nil {
			return ft, nil, nil
		}
	}
	if err != nil {
		return nil, nil, uploadDBError(err)
	}
	return ft, u, nil
}

// loadOpen is load for a request that needs an upload that goes on.
func (m *FileUploads) loadOpen(ctx context.Context, host *storage.Host, userID, id string) (*storage.FileTransfer, *storage.FileUpload, error) {
	ft, u, err := m.load(ctx, host, userID, id)
	if err == nil && u == nil {
		return nil, nil, uploadEnded(ft)
	}
	return ft, u, err
}

func uploadEnded(ft *storage.FileTransfer) error {
	msg := "the upload has ended: " + ft.Status
	if ft.ErrorMessage != "" {
		msg += ", " + ft.ErrorMessage
	}
	return Errorf(apierror.CodeGone, "%s", msg)
}

// Status tells where the upload is.
func (m *FileUploads) Status(ctx context.Context, host *storage.Host, userID, id string) (*UploadStatus, error) {
	ft, u, err := m.load(ctx, host, userID, id)
	if err != nil {
		return nil, err
	}
	return uploadStatus(ft, u), nil
}

// ToTakeParts is the target of an upload that still takes parts, and files as
// the user of the host whom it belongs to.
func (m *FileUploads) ToTakeParts(ctx context.Context, files *HostFiles, userID, id string) (_ *HostFiles, path string, err error) {
	ft, u, err := m.loadOpen(ctx, files.Host, userID, id)
	if err != nil {
		return nil, "", err
	}
	if files, err = files.asDropped(&ft.Dropped); err != nil {
		return nil, "", err
	}
	if u.State != storage.UploadOpen {
		return nil, "", wrongPosition(ft, u)
	}
	return files, transferPath(ft), nil
}

// UploadPart is one part from a client.
type UploadPart struct {
	ID     string
	Offset int64
	// Chain is the checksum of what comes before it, as the client has it.
	Chain string
	// Length is that of the body.
	Length int64
	// Digest, when set, is the SHA-256 the client gives for the part.
	Digest []byte
	// Arrived: the client sent it to the host directly (#646), so there is no
	// body, and Digest is needed. Finish finds out if that is not true.
	Arrived bool
}

// fits refuses a part that does not have size bytes, or came directly and has any.
func (p *UploadPart) fits(size int64) error {
	switch {
	case p.Arrived && (p.Length != 0 || p.Digest == nil):
		return Errorf(apierror.CodeInvalidArgument, "a part that arrived directly has a Content-Digest and no body")
	case !p.Arrived && p.Length != size:
		return Errorf(apierror.CodeInvalidArgument, "the part at %d has %d bytes, not %d", p.Offset, size, p.Length)
	}
	return nil
}

// Part takes the part that comes next.
func (m *FileUploads) Part(ctx context.Context, files *HostFiles, userID string, p UploadPart, body UploadBody) (*UploadStatus, error) {
	ft, u, err := m.loadOpen(ctx, files.Host, userID, p.ID)
	if err != nil {
		return nil, err
	}
	if files, err = files.asDropped(&ft.Dropped); err != nil {
		return nil, err
	}
	if u.State != storage.UploadOpen || p.Offset != u.Received || !strings.EqualFold(p.Chain, u.Chain) || u.Received >= ft.TotalBytes {
		return nil, wrongPosition(ft, u)
	}
	size := min(u.PartSize, ft.TotalBytes-u.Received)
	if err := p.fits(size); err != nil {
		return nil, err
	}
	chain, err := hex.DecodeString(u.Chain)
	if err != nil {
		return nil, uploadDBError(err)
	}
	sum := p.Digest
	if !p.Arrived {
		sum, err = sendUploadPart(ctx, files, uploadPart{id: p.ID, offset: p.Offset, size: size, digest: p.Digest,
			progress: m.partProgress(ft, u)}, body)
	}
	// What the host has counts, also when the client is gone.
	ctx = context.WithoutCancel(ctx)
	if err != nil {
		return nil, m.partFailed(ctx, files, ft, err)
	}
	next := hex.EncodeToString(nextChain(chain, sum))
	moved, err := m.db.FileUploads().Advance(ctx, u, u.Received+size, next, m.now())
	if err != nil {
		return nil, uploadDBError(err)
	}
	ft, u, err = m.loadOpen(ctx, files.Host, userID, p.ID)
	if err != nil {
		return nil, err
	}
	if !moved {
		return nil, wrongPosition(ft, u)
	}
	m.changed(ft, u)
	return uploadStatus(ft, u), nil
}

// partProgress shows how much of a part was sent. Only its end counts: a
// break takes the shown bytes back to where the part began.
func (m *FileUploads) partProgress(ft *storage.FileTransfer, u *storage.FileUpload) func(sent int64) {
	shown, last := clone(ft), m.now()
	return func(sent int64) {
		if now := m.now(); now.Sub(last) >= uploadTick {
			last = now
			shown.BytesTransferred, shown.WireBytes = u.Received+sent, u.Received+sent
			m.changed(shown, u)
		}
	}
}

func wrongPosition(ft *storage.FileTransfer, u *storage.FileUpload) error {
	return &Error{Kind: apierror.CodeUploadPosition, Msg: "the upload is at another position",
		Err: &UploadPosition{uploadStatus(ft, u)}}
}

// partFailed is the error for a part the agent did not take. The upload
// goes on, unless the agent lost its data.
func (m *FileUploads) partFailed(ctx context.Context, files *HostFiles, ft *storage.FileTransfer, err error) error {
	switch replyCode(err) {
	case "unknown_upload", "parts_lost":
		m.end(ctx, files, ft, storage.TransferStatusFailed, uploadLostParts)
	case "superseded", "finished":
	default:
		return uploadStepError(err)
	}
	ft, u, err := m.loadOpen(ctx, files.Host, ft.UserID, ft.ID)
	if err != nil {
		return err
	}
	return wrongPosition(ft, u)
}

// Finish has the agent check the file and give it its name. That can
// take minutes: Status tells the outcome. It may be repeated, and is
// when the replica that ran it stopped.
func (m *FileUploads) Finish(ctx context.Context, files *HostFiles, userID, id string, replace bool) (*UploadStatus, error) {
	ft, u, err := m.load(ctx, files.Host, userID, id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		if ft.Status == storage.TransferStatusDone {
			return uploadStatus(ft, nil), nil
		}
		return nil, uploadEnded(ft)
	}
	if u.Received != ft.TotalBytes {
		return nil, wrongPosition(ft, u)
	}
	if files, err = files.asDropped(&ft.Dropped); err != nil {
		return nil, err
	}
	chain, err := hex.DecodeString(u.Chain)
	if err != nil {
		return nil, uploadDBError(err)
	}
	now := m.now()
	began, err := m.db.FileUploads().BeginFinish(ctx, u, now, now.Add(-uploadStale))
	if err != nil {
		return nil, uploadDBError(err)
	}
	if began {
		u.State, u.Error = storage.UploadFinishing, ""
		m.changed(ft, u)
		ft, u := clone(ft), clone(u)
		go func() {
			_ = log.Guard("the finish of an upload", func() error {
				m.finish(context.WithoutCancel(ctx), files, ft, u, finishStep(id, chain, replace))
				return nil
			})
		}()
	}
	return m.Status(ctx, files.Host, userID, id)
}

// finish runs step and stores its outcome. It outlives the request, so it
// has its own watch on the caller's access: when that is over, the agent
// stops and the upload stays as it was before.
func (m *FileUploads) finish(ctx context.Context, files *HostFiles, ft *storage.FileTransfer, u *storage.FileUpload, step *v2pb.FileUploadRequest) {
	watched, unwatch := files.WatchAccess(ctx)
	defer unwatch()
	ctx, cancel := context.WithCancel(watched)
	defer cancel()
	// Beside the agent's progress, which waits for a slow disk.
	go m.beat(ctx, cancel, u)
	_, err := uploadStep(ctx, files, step)
	ctx = context.WithoutCancel(ctx)
	switch code := replyCode(err); {
	case err == nil:
		m.end(ctx, files, ft, storage.TransferStatusDone, "")
		return
	case code == "superseded":
		return // another finish or a cancel took over
	case slices.Contains([]string{"unknown_upload", "parts_lost"}, code):
		m.end(ctx, files, ft, storage.TransferStatusFailed, uploadLostParts)
		return
	case code == "checksum":
		m.end(ctx, files, ft, storage.TransferStatusFailed, "the file on the host is not what was sent: start again")
		return
	case code == "target_changed":
		var re *uploadReplyError
		errors.As(err, &re)
		u.State = storage.UploadTargetChanged
		u.TargetSize = re.reply.GetTarget().GetSize()
		u.TargetMTimeMs = re.reply.GetTarget().GetMtimeUnixNano() / int64(time.Millisecond)
	case AccessEnded(watched):
		u.State, u.Error = storage.UploadOpen, ErrAccessEnded.Error()
	default:
		u.State, u.Error = storage.UploadOpen, uploadStepError(err).Error()
	}
	settled, err := m.db.FileUploads().Settle(ctx, u)
	if err != nil {
		log.Warn("upload finish: %v", err)
	}
	if settled {
		m.changed(ft, u)
	}
}

func clone[T any](v *T) *T { c := *v; return &c }

// beat shows other requests that the finish of u runs, and stops it when
// the upload ended.
func (m *FileUploads) beat(ctx context.Context, stop func(), u *storage.FileUpload) {
	t := time.NewTicker(uploadBeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if alive, err := m.db.FileUploads().Touch(ctx, u, m.now()); err == nil && !alive {
			stop()
			return
		}
	}
}

func (m *FileUploads) setOutcome(ft *storage.FileTransfer, status, msg string) {
	at := m.now().UTC()
	ft.Status, ft.ErrorMessage, ft.FinishedAt = status, msg, &at
}

// end ends an upload, if nobody did before, and reports it. files is nil when
// the server ends it by itself.
func (m *FileUploads) end(ctx context.Context, files *HostFiles, ft *storage.FileTransfer, status, msg string) bool {
	ft = clone(ft)
	m.setOutcome(ft, status, msg)
	ended, err := m.db.FileUploads().End(ctx, ft)
	if err != nil {
		log.Warn("upload end: %v", err)
	}
	if ended {
		m.changed(ft, nil)
		audit := m.audit
		if files != nil {
			audit = audit.On(files)
		}
		audit.Finished(ft, "upload.file", transferPath(ft), nil)
	}
	return ended
}

// Cancel ends the upload of a transfer; false when it has none. With the
// agent connected the data on the host is deleted at once, else later by
// the agent itself.
func (m *FileUploads) Cancel(ctx context.Context, ft *storage.FileTransfer, host *storage.Host) (bool, error) {
	if m == nil {
		return false, nil
	}
	if _, err := m.db.FileUploads().Get(ctx, ft.ID); errors.Is(err, storage.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, uploadDBError(err)
	}
	ctx = context.WithoutCancel(ctx)
	if files := m.hostFiles(host); files != nil && replyCode(abortUpload(ctx, files, ft.ID)) == "finished" {
		m.end(ctx, nil, ft, storage.TransferStatusDone, "")
		return false, Errorf(apierror.CodeConflict, "the upload is complete already")
	}
	if !m.end(ctx, nil, ft, storage.TransferStatusCanceled, "canceled") {
		return false, Errorf(apierror.CodeNotFound, "no in-flight transfer to cancel")
	}
	return true, nil
}

// hostFiles is a handle for uploads on a connected host, else nil.
func (m *FileUploads) hostFiles(host *storage.Host) *HostFiles {
	return uploadsTo(m.links, host)
}

func uploadsTo(links *core.AgentLinkService, host *storage.Host) *HostFiles {
	if links == nil || host == nil {
		return nil
	}
	sess, ok := links.Get(host.AgentID)
	if !ok {
		return nil
	}
	return &HostFiles{Host: host, sess: sess, as: authz.AsAgent(), allowed: map[v2pb.StreamType]bool{v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD: true}}
}

// Run ends uploads that are not kept any longer, every hour until ctx
// ends. The agent deletes their data by itself.
func (m *FileUploads) Run(ctx context.Context) {
	t := time.NewTicker(uploadSweep)
	defer t.Stop()
	for {
		m.expire(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *FileUploads) expire(ctx context.Context) {
	ids, err := m.db.FileUploads().Expired(ctx, m.now())
	if err != nil {
		log.Warn("expired uploads: %v", err)
	}
	for _, id := range ids {
		ft, err := m.db.FileTransfers().Get(ctx, id)
		if err != nil {
			log.Warn("expired upload %s: %v", id, err)
			continue
		}
		m.end(ctx, nil, ft, storage.TransferStatusFailed, uploadExpired)
	}
}

// TransferPath is the PathsJSON of a transfer of one file.
func TransferPath(path string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // the lists search in it
	_ = enc.Encode([]string{path})
	return strings.TrimSpace(b.String())
}

// transferPath is the first path of a transfer.
func transferPath(ft *storage.FileTransfer) string {
	var paths []string
	if json.Unmarshal([]byte(ft.PathsJSON), &paths) != nil || len(paths) == 0 {
		return ""
	}
	return paths[0]
}
