package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// An earlier request may still run here or on another replica: the client
// noticed first that the connection broke.
const (
	runEndPause = 50 * time.Millisecond
	runEndTries = 100
)

// goOn continues the download id with the bytes that spec asks for.
func (d *fileDownload) goOn(id string, spec byteRangeSpec, ranged bool) {
	c := d.c
	if !ranged || spec.kind != rangeKindOpenEnded {
		badRequest(c, "a download goes on with the header Range: bytes=N-")
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	file, err := d.reopen(ctx, id, spec.start)
	if err != nil {
		refuseRead(c, d.deps, d.files, d.path, err)
		return
	}
	defer file.close()
	if spec.start >= file.size {
		c.Header("Content-Range", fmt.Sprintf("bytes */%d", file.size))
		writeCode(c, apierror.CodeRangeNotSatisfiable, "the file has %d bytes", file.size)
		return
	}
	if err := d.endEarlierRun(ctx); err != nil {
		writeCutError(c, err)
		return
	}
	// Registered first: somebody who cancels now stops either Resume or this.
	d.deps.Cancels.Register(id, cancel)
	defer d.unregister()
	if err := d.deps.Recorder.Resume(ctx, id, spec.start); err != nil {
		writeCutError(c, resumeError(err))
		return
	}
	d.ft.Status, d.ft.ErrorMessage, d.ft.FinishedAt = storage.TransferStatusRunning, "", nil
	d.ft.BytesTransferred, d.ft.WireBytes = spec.start, spec.start
	broadcastTransfer(d.deps, d.ft, []string{d.path})

	offerDirect(c, d.deps, d.files.Host)
	c.Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", spec.start, file.size-1, file.size))
	c.Header("Content-Length", fmt.Sprintf("%d", file.size-spec.start))
	c.Status(http.StatusPartialContent)
	d.send(ctx, file, spec.start)
}

// reopen opens the file of the caller's download id at offset, if it is still
// the same file.
func (d *fileDownload) reopen(ctx context.Context, id string, offset int64) (*fileRead, error) {
	if err := d.find(ctx, id); err != nil {
		return nil, err
	}
	ft := d.ft
	mtime, err := d.files.ModTime(ctx, d.path)
	if err != nil {
		return nil, err
	}
	file, err := openFileRead(ctx, d.files, d.path, "fs-read-"+d.files.Host.AgentID, offset, 0)
	if err != nil {
		return nil, err
	}
	if mtime != ft.SourceMtimeNS || file.size != ft.TotalBytes {
		file.close()
		return nil, errFileChanged()
	}
	return file, nil
}

func errFileChanged() error {
	return operations.Errorf(apierror.CodeChangedMeanwhile, "the file changed since the download began; start again")
}

// find sets d.ft to the caller's download id, if it can go on at all.
func (d *fileDownload) find(ctx context.Context, id string) error {
	if d.deps.Recorder == nil {
		return operations.Errorf(apierror.CodeNotConfigured, "transfers are not recorded")
	}
	ft, err := d.deps.Recorder.Get(ctx, id)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return &operations.Error{Kind: apierror.CodeInternal, Msg: "transfer lookup", Err: err}
	}
	if err != nil || !d.owns(ft) {
		return operations.Errorf(apierror.CodeNotFound, "you have no such download of this file")
	}
	if d.ft = ft; ft.SourceMtimeNS == 0 {
		return resumeError(storage.ErrNotFound)
	}
	return nil
}

func (d *fileDownload) owns(ft *storage.FileTransfer) bool {
	return ft.UserID == d.userID && ft.HostID == d.files.Host.ID && ft.ProjectID == d.files.Host.ProjectID &&
		ft.Direction == storage.TransferDirectionDownload && ft.Kind == storage.TransferKindFile &&
		ft.PathsJSON == operations.TransferPath(d.path)
}

// endEarlierRun stops the request that still sends this download, and waits
// for its end. A run whose server is gone never ends its row, so only one on
// this server is waited for to the last.
func (d *fileDownload) endEarlierRun(ctx context.Context) error {
	id := d.ft.ID
	if !d.deps.Cancels.CancelAnywhere(id, d.ft.Status == storage.TransferStatusRunning) {
		return nil
	}
	for range runEndTries {
		ft, err := d.deps.Recorder.Get(ctx, id)
		if err != nil {
			return &operations.Error{Kind: apierror.CodeInternal, Msg: "transfer lookup", Err: err}
		}
		if ft.Status != storage.TransferStatusRunning && !d.deps.Cancels.Runs(id) {
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(runEndPause):
		}
	}
	if d.deps.Cancels.Runs(id) {
		return operations.Errorf(apierror.CodeUnavailable, "an earlier request for this download has not ended yet; try again")
	}
	return nil
}

func resumeError(err error) error {
	if errors.Is(err, storage.ErrNotFound) {
		return operations.Errorf(apierror.CodeConflict, "this download cannot go on: it was canceled, or the date of the file was not known; start again")
	}
	return &operations.Error{Kind: apierror.CodeInternal, Msg: "resume transfer", Err: err}
}
