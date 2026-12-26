package api

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Uploads in parts (docs/design/resumable-upload.md): the HTTP
// side of operations.FileUploads.

// uploadIdle ends a request that sends nothing for this long; tests
// shorten it.
var uploadIdle = 60 * time.Second

// uploadStartBody is the JSON of POST /fs/uploads.
type uploadStartBody struct {
	// Absolute path on the host.
	Path string `json:"path" example:"/srv/backup/site.tar"`
	// Instead of path: a folder on the host, and the file in it, with / between
	// folders. The names in it are checked.
	Folder string `json:"folder,omitempty" example:"/srv/app"`
	Name   string `json:"name,omitempty" example:"photos/cat.jpg"`
	// From drop_place: writes as the user of the host that it is for.
	DropTicket string `json:"drop_ticket,omitempty"`
	// Instead of path: the transfer ID of your upload that has ended. This one is
	// for the same path and the same user of the host.
	Again string `json:"again,omitempty"`
	// Size of the file in bytes.
	Size int64 `json:"size" example:"10485760"`
	// Name of the file on your side, to recognise it when you go on.
	FileName string `json:"file_name,omitempty"`
	// Create missing directories.
	Mkdirs bool `json:"mkdirs,omitempty"`
	// Replace the file if there is one.
	Replace bool `json:"replace,omitempty"`
}

// uploadFinishBody is the JSON of POST /fs/uploads/{id}/finish.
type uploadFinishBody struct {
	// Replace the target although it appeared or changed meanwhile.
	Replace bool `json:"replace,omitempty"`
}

// uploadPositionJSON is the 409 body of a part that does not go on where
// the upload is (upload_position).
type uploadPositionJSON struct {
	apierror.Body
	Upload *operations.UploadStatus `json:"upload"`
}

// targetExistsJSON is the 409 body of an upload that would replace a
// file (already_exists): ask, then send replace.
type targetExistsJSON struct {
	apierror.Body
	Target operations.UploadTarget `json:"target"`
}

func registerFileUploads(routes *gin.RouterGroup, deps FileArchiveDeps) {
	deps.Uploads.OnChange = func(ft *storage.FileTransfer, u *storage.FileUpload) {
		publishTransfer(deps, ft, parsePathsJSON(ft.PathsJSON), u)
	}
	routes.POST("/fs/uploads", startFileUpload(deps))
	routes.GET("/fs/uploads/:id", fileUploadStatus(deps))
	routes.PUT("/fs/uploads/:id", fileUploadPart(deps))
	routes.POST("/fs/uploads/:id/finish", finishFileUpload(deps))
}

// uploadHost is openHostFiles for a request of an upload that goes on:
// the caller's access is checked again each time.
func uploadHost(c *gin.Context, deps FileArchiveDeps) (files *operations.HostFiles, userID string, done func(), ok bool) {
	caller := restCaller(c)
	files, done, ok = openHost(c, deps.ops.FsUpload, caller, &operations.HostFilesRequest{HostTarget: restAgentTarget(c), GoesOn: true})
	return files, caller.UserID, done, ok
}

// startFileUpload handles POST /fs/uploads.
//
// @Summary     Start an upload in parts
// @Description It survives a broken connection and a restart of the server. Send the parts
// @Description one after another with fs_upload_part, then fs_upload_finish. The file appears
// @Description on the host at the end, complete, or not at all. Needs files:write.
// @ID          fs_upload_start
// @Tags        files
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       body body uploadStartBody true "The file"
// @Success     201 {object} operations.UploadStatus
// @Failure     400 {object} errorJSON "invalid body, no path or a negative size"
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     409 {object} targetExistsJSON "the file exists (code already_exists); the agent is too old (needs_agent_upgrade); too many of your uploads are open, or the target is not a file (conflict)"
// @Failure     413 {object} errorJSON "larger than this server allows"
// @Failure     502 {object} errorJSON "the agent failed, or may not write there"
// @Failure     507 {object} errorJSON "no room on the host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/uploads [post]
func startFileUpload(deps FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		caller := restCaller(c)
		files, done, ok := openHostFiles(c, deps.ops.FsUpload, caller, "")
		if !ok {
			return
		}
		defer done()
		var req uploadStartBody
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		start, err := req.start(deps, files.Host, caller.UserID)
		if err != nil {
			writeError(c, err)
			return
		}
		st, err := deps.Uploads.Start(c.Request.Context(), files, caller.UserID, *start)
		if err != nil {
			writeCutError(c, err)
			return
		}
		offerDirect(c, deps, files.Host)
		c.JSON(http.StatusCreated, st)
	}
}

// start is what the body asks for.
func (b *uploadStartBody) start(deps FileArchiveDeps, host *storage.Host, userID string) (*operations.UploadStart, error) {
	out := &operations.UploadStart{
		ID: deps.IDGenerator(), Path: b.Path, FileName: b.FileName, Size: b.Size, Mkdirs: b.Mkdirs, Replace: b.Replace, Again: b.Again,
	}
	var err error
	if b.Folder != "" || b.Name != "" {
		if out.Path, err = operations.PathInFolder(host.OS, b.Folder, b.Name); err != nil {
			return nil, err
		}
	}
	if b.DropTicket != "" && deps.PreviewSigner != nil {
		t, err := deps.PreviewSigner.readDrop(b.DropTicket, host.ProjectID, host.AgentID, userID)
		if err != nil {
			return nil, err
		}
		out.Dropped = t.dropped(b.Folder)
	}
	return out, nil
}

// fileUploadStatus handles GET /fs/uploads/{id}.
//
// @Summary     Get the position of an upload in parts
// @Description Also after its end: status is then done, failed or canceled. Only who started
// @Description it may ask. Needs files:write.
// @ID          fs_upload_status
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       id path string true "Transfer ID of the upload"
// @Success     200 {object} operations.UploadStatus
// @Failure     403 {object} deniedJSON "missing files:write, or somebody else's upload"
// @Failure     404 {object} errorJSON "no such upload to this host, or the agent is offline"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/uploads/{id} [get]
func fileUploadStatus(deps FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		files, userID, done, ok := uploadHost(c, deps)
		if !ok {
			return
		}
		defer done()
		st, err := deps.Uploads.Status(c.Request.Context(), files.Host, userID, c.Param("id"))
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, st)
	}
}

// fileUploadPart handles PUT /fs/uploads/{id}.
//
// @Summary     Send the next part of an upload
// @Description Every part has part_size bytes, the last one what is left. A Content-Digest
// @Description header with sha-256 is checked. Only who started the upload may send. Needs
// @Description files:write.
// @ID          fs_upload_part
// @Tags        files
// @Accept      octet-stream
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       id path string true "Transfer ID of the upload"
// @Param       offset query int true "Where the part starts: received of the last answer" example(0)
// @Param       chain query string true "chain of the last answer, or your own over the same bytes" example(e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855)
// @Param       Content-Digest header string false "sha-256=:<base64>:"
// @Param       body body string true "The bytes of the part"
// @Success     200 {object} operations.UploadStatus
// @Failure     400 {object} errorJSON "wrong length, or the bytes do not match Content-Digest"
// @Failure     403 {object} deniedJSON "missing files:write, or somebody else's upload"
// @Failure     404 {object} errorJSON "no such upload to this host, or the agent is offline"
// @Failure     408 {object} errorJSON "the caller's access ended while it ran; the part does not count"
// @Failure     409 {object} uploadPositionJSON "the upload is at another position, or was given other bytes (code upload_position)"
// @Failure     410 {object} errorJSON "the upload has ended"
// @Failure     413 {object} errorJSON "larger than any part"
// @Failure     502 {object} errorJSON "the agent failed"
// @Failure     503 {object} errorJSON "the server stops; the part does not count, send it again"
// @Failure     504 {object} errorJSON "nothing was sent for a minute"
// @Failure     507 {object} errorJSON "no room on the host; make room and send the part again"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/uploads/{id} [put]
func fileUploadPart(deps FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		files, userID, done, ok := uploadHost(c, deps)
		if !ok {
			return
		}
		defer done()
		offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
		if err != nil {
			badRequest(c, "offset must be a number")
			return
		}
		digest, err := sha256Digest(c.GetHeader("Content-Digest"))
		if err != nil {
			badRequest(c, "%s", err)
			return
		}
		st, err := deps.Uploads.Part(c.Request.Context(), files, userID, operations.UploadPart{
			ID: c.Param("id"), Offset: offset, Chain: c.Query("chain"), Length: c.Request.ContentLength, Digest: digest,
			Arrived: c.GetHeader(directPartHeader) != "",
		}, newUploadBody(c))
		if operations.KindOf(err) == apierror.CodeUpstream && deps.on(files).cutReason(c.Request.Context(), err) == drain.MovedMessage {
			err = &operations.Error{Kind: apierror.CodeUnavailable, Msg: "the server stops; send the part again", Err: err}
		}
		if err != nil {
			writeCutError(c, err)
			return
		}
		c.JSON(http.StatusOK, st)
	}
}

// finishFileUpload handles POST /fs/uploads/{id}/finish.
//
// @Summary     Finish an upload in parts
// @Description The agent checks the whole file and gives it its name, which can take minutes:
// @Description ask fs_upload_status until status is not running. State open with an error, or
// @Description target_changed, means it did not work, and it may be sent again. Needs
// @Description files:write.
// @ID          fs_upload_finish
// @Tags        files
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       id path string true "Transfer ID of the upload"
// @Param       body body uploadFinishBody false "Whether to replace a file that changed"
// @Success     202 {object} operations.UploadStatus
// @Failure     403 {object} deniedJSON "missing files:write, or somebody else's upload"
// @Failure     404 {object} errorJSON "no such upload to this host, or the agent is offline"
// @Failure     409 {object} uploadPositionJSON "parts are missing (code upload_position)"
// @Failure     410 {object} errorJSON "the upload failed or was canceled"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/uploads/{id}/finish [post]
func finishFileUpload(deps FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		files, userID, done, ok := uploadHost(c, deps)
		if !ok {
			return
		}
		defer done()
		var req uploadFinishBody
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			badRequest(c, "invalid body: %s", err)
			return
		}
		st, err := deps.Uploads.Finish(c.Request.Context(), files, userID, c.Param("id"), req.Replace)
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, st)
	}
}

// sha256Digest reads the sha-256 of a Content-Digest header (RFC 9530);
// nil when it has none.
func sha256Digest(header string) ([]byte, error) {
	for d := range strings.SplitSeq(header, ",") {
		v, ok := strings.CutPrefix(strings.TrimSpace(d), "sha-256=:")
		if !ok {
			continue
		}
		v, ok = strings.CutSuffix(v, ":")
		sum, err := base64.StdEncoding.DecodeString(v)
		if !ok || err != nil || len(sum) != 32 {
			return nil, errors.New("Content-Digest: sha-256 is malformed")
		}
		return sum, nil
	}
	return nil, nil
}

// uploadBody is a request's body with a limit on silence (uploadIdle)
// whose Read another goroutine can end: closing the body does not.
type uploadBody struct {
	r    io.Reader
	conn *http.ResponseController

	mu      sync.Mutex
	answer  http.Header // of the answer, see lastOfConn; nil with HTTP/2
	ended   bool        // all of it was read
	stopped bool
}

func newUploadBody(c *gin.Context) *uploadBody {
	b := &uploadBody{r: c.Request.Body, conn: http.NewResponseController(c.Writer)}
	if c.Request.ProtoMajor == 1 {
		b.answer = c.Writer.Header()
	}
	return b
}

// lastOfConn makes this the last request of its connection, with b.mu held. When
// a read of an HTTP/1 connection fails, its own one for the end of the client
// included, net/http cancels the context of the connection, and with it all
// requests that would follow. HTTP/2 only has the one of the stream.
func (b *uploadBody) lastOfConn() {
	if b.answer != nil {
		b.answer.Set("Connection", "close")
	}
}

func (b *uploadBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return 0, os.ErrDeadlineExceeded
	}
	deadline := time.Now().Add(uploadIdle)
	_ = b.conn.SetReadDeadline(deadline)
	b.mu.Unlock()

	n, err := b.r.Read(p)

	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.stopped {
		// HTTP/2 ends the body at the deadline even if nobody reads, as
		// while the host is slow.
		_ = b.conn.SetReadDeadline(time.Time{})
	}
	if err != nil && !errors.Is(err, io.EOF) {
		b.lastOfConn()
	}
	switch {
	case errors.Is(err, io.EOF):
		// The server now waits for the client to go away: a deadline
		// would end that, and with it the request's context.
		b.ended = true
	case errors.Is(err, os.ErrDeadlineExceeded) && !time.Now().Before(deadline):
		// Even if stopped: the server cancels the request first.
		err = operations.Errorf(apierror.CodeTimeout, "nothing was sent for %s", uploadIdle)
	}
	return n, err
}

// Stop implements operations.UploadBody. It may come when the last byte was read
// and Read has not noted it yet. Who calls it waits for it before the answer.
func (b *uploadBody) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended || b.stopped {
		return
	}
	b.stopped = true
	b.lastOfConn()
	_ = b.conn.SetReadDeadline(time.Unix(1, 0))
}

// uploadWhole serves PUT /fs/upload with the agent's code for uploads in
// parts. False, with nothing written, when the agent or the target needs
// the plain write.
func uploadWhole(ctx context.Context, c *gin.Context, deps FileArchiveDeps, files *operations.HostFiles, ft *storage.FileTransfer, dst string) bool {
	size := c.Request.ContentLength
	if size < 0 || c.Query("append") == "true" {
		return false
	}
	tick := uploadProgress(ctx, deps, ft, dst)
	var sent int64
	err := operations.UploadWhole(ctx, files, operations.WholeUpload{
		ID: ft.ID, Path: dst, Size: size, Mkdirs: c.Query("mkdirs") == "true",
		Progress: func(n int64) { sent = n; tick(n) },
	}, newUploadBody(c))
	switch {
	case errors.Is(err, operations.ErrOldWrite):
		return false
	case err == nil:
		finalizeUpload(deps, ft, storage.TransferStatusDone, size, "", dst)
		c.JSON(http.StatusOK, gin.H{"bytes_written": size, "transfer_id": ft.ID})
		return true
	}
	status := storage.TransferStatusFailed
	switch kind := operations.KindOf(err); {
	case kind == apierror.CodeCanceled, kind == apierror.CodeInvalidArgument, // the client stopped sending
		operations.AccessEnded(ctx), errors.Is(err, context.Canceled):
		status = storage.TransferStatusCanceled
	}
	// Not statusFromCtx: the HTTP server ends the context also when the
	// agent's refusal stops the reading of the body.
	finalizeUpload(deps, ft, status, sent, endReason(ctx, err), dst)
	writeCutError(c, err)
	return true
}

// uploadProgress records how much of an upload in one request was sent,
// now and then.
func uploadProgress(ctx context.Context, deps FileArchiveDeps, ft *storage.FileTransfer, dst string) func(sent int64) {
	lastBytes, lastAt := int64(0), time.Now()
	return func(sent int64) {
		if sent-lastBytes < progressFlushBytes && time.Since(lastAt) < progressFlushInterval {
			return
		}
		_ = deps.Recorder.UpdateProgress(ctx, ft.ID, sent, sent, ft.TotalBytes)
		ft.BytesTransferred, ft.WireBytes = sent, sent
		broadcastTransfer(deps, ft, []string{dst})
		lastBytes, lastAt = sent, time.Now()
	}
}

// transferUpload is what a transfer that is an upload in parts, and has
// not ended, adds to its row.
type transferUpload struct {
	// Name of the file on the side of who uploads it.
	FileName string `json:"file_name"`
	PartSize int64  `json:"part_size"`
	Received int64  `json:"received"`
	// open, finishing or target_changed.
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// When the last part came.
	LastActiveAt string `json:"last_active_at"`
	ExpiresAt    string `json:"expires_at"`
}

func toTransferUpload(u *storage.FileUpload) *transferUpload {
	if u == nil {
		return nil
	}
	at := func(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339) }
	return &transferUpload{
		FileName: u.FileName, PartSize: u.PartSize, Received: u.Received, State: u.State, Error: u.Error,
		LastActiveAt: at(u.LastActiveMs), ExpiresAt: at(u.ExpiresMs),
	}
}
