package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// v2FileDownloadTracked serves the bytes of one file. A whole file has a row in
// file_transfers, so it is seen in the list while it runs and can be canceled
// there; handler_file_download_resume.go goes on with it. Without a recorder,
// in tests, the bytes come all the same.
//
// @Summary     Download a file
// @Description Listed as a transfer, whose ID is in the header X-Transfer-Id. After a broken
// @Description connection, a request with that ID in the header X-Transfer-Id and Range:
// @Description bytes=N- goes on with it from byte N: 206. If the file changed meanwhile or
// @Description somebody canceled the transfer, it is a 409. A request for one range without an
// @Description ID is answered 206 and not listed, nor is one with offset or length. All are in the activity log; further ranges of
// @Description the same file may share an entry for 5 minutes, with a second one when further ones add up to more than
// @Description 1 MiB or half of the file. In place of the bearer token it takes
// @Description exp and preview_token of fs_preview_token. Needs files:read.
// @ID          fs_download
// @Tags        files
// @Produce     octet-stream,json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/var/log/nginx/error.log)
// @Param       offset query int false "Start at this byte"
// @Param       length query int false "At most this many bytes; 0 for all"
// @Param       user query string false "From fs_preview_token"
// @Param       exp query int false "From fs_preview_token"
// @Param       preview_token query string false "From fs_preview_token"
// @Param       Range header string false "One range of bytes, such as bytes=100-"
// @Param       X-Transfer-Id header string false "The download to go on with, from the header of its first answer"
// @Success     200 {file} file
// @Success     206 {file} file "the range"
// @Failure     400 {object} errorJSON "no path, offset or length is no number from 0 on, or an X-Transfer-Id without Range: bytes=N-"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline; or the caller has no such download"
// @Failure     408 {object} errorJSON "the caller's access ended while it ran"
// @Failure     409 {object} errorJSON "the download cannot go on: the file changed, or it was canceled"
// @Failure     416 {object} errorJSON "the range is not in the file"
// @Failure     502 {object} errorJSON "the agent failed, for example because there is no such file"
// @Failure     503 {object} errorJSON "an earlier request for the download has not ended yet"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/read [get]
func v2FileDownloadTracked(deps FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Query("path")
		caller := restGrantCaller(c)
		files, done, ok := openHostFiles(c, deps.ops.FsDownload, caller, path)
		if !ok {
			return
		}
		defer done()
		if path == "" {
			badRequest(c, "path query param required")
			return
		}
		d := &fileDownload{c: c, deps: deps.by(caller).on(files), files: files, path: path, userID: caller.UserID}
		if caller.Grant != nil {
			d.userID = caller.Grant.MadeBy
		}
		// A request for one range is not listed as a transfer: a video that
		// seeks 50 times would fill the list. Several or malformed ranges get
		// the whole file.
		spec, ranged := parseSingleByteRange(c.GetHeader("Range"))
		switch id := c.GetHeader(transferIDHeader); {
		case id != "":
			d.goOn(id, spec, ranged)
		case ranged:
			serveFsReadRange(c, d.deps, files, path, spec)
		default:
			d.byQuery()
		}
	}
}

const transferIDHeader = "X-Transfer-Id"

// fileDownload is one request for the bytes of a file that is listed.
type fileDownload struct {
	c      *gin.Context
	deps   FileArchiveDeps
	files  *operations.HostFiles
	path   string
	userID string
	ft     *storage.FileTransfer // nil without a recorder
	// moved: the client left this request for a direct connection, which has
	// ft now.
	moved bool
}

func (d *fileDownload) unregister() {
	if !d.moved {
		d.deps.Cancels.Unregister(d.ft.ID)
	}
}

// byQuery sends the part that offset and length name, or the whole file.
func (d *fileDownload) byQuery() {
	offset, err := parseInt64Query(d.c, "offset")
	length, err2 := parseInt64Query(d.c, "length")
	switch {
	case err != nil || err2 != nil:
		badRequest(d.c, "offset and length are numbers from 0 on")
	case offset > 0 || length > 0:
		d.part(offset, length)
	default:
		d.start()
	}
}

// part sends the bytes that offset and length name, for example a page of the
// viewer. Like a range, it is not listed as a transfer.
func (d *fileDownload) part(offset, length int64) {
	ctx, cancel := context.WithCancel(d.c.Request.Context())
	defer cancel()
	file, err := openFileRead(ctx, d.files, d.path, "fs-read-"+d.c.Param("agent_id"), offset, length)
	if err != nil {
		refuseRead(d.c, d.deps, d.files, d.path, err)
		return
	}
	defer file.close()
	n := max(file.size-offset, 0)
	if length > 0 {
		n = min(n, length)
	}
	d.deps.Activity.PartRead(d.files.Host, d.path, offset, n, file.size)
	d.c.Status(http.StatusOK)
	d.send(ctx, file, 0)
}

// start sends the whole file.
func (d *fileDownload) start() {
	c := d.c
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	var mtime int64
	if d.deps.Recorder != nil {
		// Before the file is read: a change after this is noticed.
		var err error
		if mtime, err = d.files.ModTime(ctx, d.path); err != nil {
			log.Warn("download of %s cannot go on after a break, its date is unknown: %v", d.path, err)
		}
	}
	file, err := openFileRead(ctx, d.files, d.path, "fs-read-"+c.Param("agent_id"), 0, 0)
	if err != nil {
		refuseRead(c, d.deps, d.files, d.path, err)
		return
	}
	defer file.close()

	if d.deps.Recorder != nil {
		d.ft = &storage.FileTransfer{
			ID: d.deps.IDGenerator(), ProjectID: c.Param("pid"), HostID: d.files.Host.ID, UserID: d.userID,
			Direction: storage.TransferDirectionDownload, Kind: storage.TransferKindFile,
			PathsJSON: operations.TransferPath(d.path), Status: storage.TransferStatusRunning,
			TotalBytes: file.size, StartedAt: time.Now().UTC(), SourceMtimeNS: mtime,
		}
		if err := d.deps.Recorder.Create(c.Request.Context(), d.ft); err != nil {
			log.Warn("file_transfer create (download): %v", err)
		}
		d.deps.Cancels.Register(d.ft.ID, cancel)
		defer d.unregister()
		broadcastTransfer(d.deps, d.ft, []string{d.path})
	}
	if d.ft != nil && mtime != 0 {
		offerDirect(c, d.deps, d.files.Host)
	}
	if file.size > 0 {
		c.Header("Content-Length", fmt.Sprintf("%d", file.size))
	}
	c.Status(http.StatusOK)
	d.send(ctx, file, 0)
}

// send streams file as the body, of which the client has the first from bytes, and records
// the outcome. ctx ends it.
func (d *fileDownload) send(ctx context.Context, file *fileRead, from int64) {
	c := d.c
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", fileAttachment(d.path))
	c.Header("Accept-Ranges", "bytes") // so that pdf.js and video.js ask for ranges
	if d.ft != nil {
		c.Header(transferIDHeader, d.ft.ID)
	}
	defer breakWhenDone(ctx, c)()

	at, savedAt, savedTime := from, from, time.Now()
	for {
		data, err := file.next()
		if errors.Is(err, io.EOF) {
			d.finish(storage.TransferStatusDone, from, at, "")
			return
		}
		if err != nil {
			// Before the break, which ends ctx as a client that goes away does.
			status, reason := statusFromCtx(ctx, storage.TransferStatusFailed), d.deps.cutReason(ctx, err)
			breakResponse(c)
			d.end(c.Request.Context().Err() != nil, status, from, at, reason)
			return
		}
		if _, err := c.Writer.Write(data); err != nil {
			d.end(ctx.Err() == nil || c.Request.Context().Err() != nil, storage.TransferStatusCanceled, from, at, endReason(ctx, errClientGone))
			return
		}
		at += int64(len(data))
		if at-savedAt >= progressFlushBytes || time.Since(savedTime) >= progressFlushInterval {
			d.progress(at)
			savedAt, savedTime = at, time.Now()
		}
		c.Writer.Flush()
	}
}

// breakWhenDone breaks the response once ctx is done: a write to a client that
// has gone silent would wait for many minutes. Call the result before the
// handler returns.
func breakWhenDone(ctx context.Context, c *gin.Context) (stop func()) {
	broken := make(chan struct{})
	unless := context.AfterFunc(ctx, func() {
		defer close(broken)
		breakResponse(c)
	})
	return func() {
		if !unless() {
			<-broken
		}
	}
}

// progress records that the client was sent the first at bytes. A file is not
// compressed, so one number serves for both counters.
func (d *fileDownload) progress(at int64) {
	if d.ft == nil {
		return
	}
	d.ft.BytesTransferred, d.ft.WireBytes = at, at
	_ = d.deps.Recorder.UpdateProgress(d.c.Request.Context(), d.ft.ID, at, at, d.ft.TotalBytes)
	broadcastTransfer(d.deps, d.ft, []string{d.path})
}

// end is finish for a download that is not complete. left: its client went away,
// perhaps for a direct connection, on which the download goes on.
func (d *fileDownload) end(left bool, status string, from, at int64, errMsg string) {
	if d.ft != nil && d.deps.directs != nil {
		d.ft.BytesTransferred = at
		if left && !operations.AccessEnded(d.c.Request.Context()) && d.deps.directs.take(d.ft, d.deps.Cancels) {
			d.moved = true
			return
		}
		d.deps.directs.end(d.ft.ID)
	}
	d.finish(status, from, at, errMsg)
}

func (d *fileDownload) finish(status string, from, at int64, errMsg string) {
	if d.ft == nil {
		return
	}
	var extra map[string]any
	if from > 0 {
		extra = map[string]any{"from_byte": from}
	}
	finalizeFile(d.deps, d.ft, "download.file", status, at, errMsg, d.path, extra)
}

// refuseRead answers a read that could not start, and records why.
func refuseRead(c *gin.Context, deps FileArchiveDeps, files *operations.HostFiles, path string, err error) {
	deps.Activity.Access(files.Host, "download.file", path, endReason(c.Request.Context(), err), nil)
	writeCutError(c, err)
}

// parseInt64Query is the query parameter key, zero if it is missing.
func parseInt64Query(c *gin.Context, key string) (int64, error) {
	s := c.Query(key)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(s, 10, 63)
	return int64(n), err // #nosec G115 -- 63 bits
}
