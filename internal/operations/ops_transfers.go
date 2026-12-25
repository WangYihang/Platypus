package operations

import (
	"context"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// File transfers: the rows the streaming file routes write, listed per
// project or server-wide and cancelled while in flight.

// TransferCanceler tears down an in-flight transfer, here or on the
// replica that runs it.
type TransferCanceler interface {
	// CancelAnywhere cancels id; inFlight says its row is pending or
	// running, so another replica may run it. False: nothing to cancel.
	CancelAnywhere(id string, inFlight bool) bool
}

// TransferFilter narrows and pages a transfer list.
type TransferFilter struct {
	HostID string `json:"host_id,omitempty"`
	Status string `json:"status,omitempty"`
	// Direction is upload or download; Query a case-insensitive
	// substring of the paths.
	Direction string `json:"direction,omitempty"`
	Query     string `json:"query,omitempty"`
	ListPage
}

// ListTransfersRequest lists one project's transfers.
type ListTransfersRequest struct {
	Project string `json:"project"`
	TransferFilter
}

func (r *ListTransfersRequest) scope() Scope { return Scope{Project: r.Project} }

// ListAllTransfersRequest lists every project's transfers.
type ListAllTransfersRequest struct {
	TransferFilter
}

func (r *ListAllTransfersRequest) scope() Scope { return Scope{Global: true} }

// ListTransfersResult is one page of rows, newest first; NextCursor
// is "" on the last page.
type ListTransfersResult struct {
	Transfers  []*storage.FileTransfer `json:"transfers"`
	NextCursor string                  `json:"next_cursor,omitempty"`
	// HostNames has the names of the transfers' hosts by id.
	HostNames map[string]string `json:"-"`
	// Uploads has, by transfer id, the uploads in parts that go on.
	Uploads map[string]*storage.FileUpload `json:"-"`
}

// CancelTransferRequest cancels one in-flight transfer of a project.
type CancelTransferRequest struct {
	Project  string `json:"project"`
	Transfer string `json:"transfer"`
}

func (r *CancelTransferRequest) scope() Scope {
	return Scope{Project: r.Project, Transfer: r.Transfer}
}

func (s *Service) registerTransfers() {
	listAudit := &AuditSpec{Category: storage.CategoryFile, Action: "transfer.list", Reads: true}
	s.ListTransfers = define(s, Spec{
		Name: "list_transfers", Action: authz.FilesRead, Reach: ReachFiltered, HostUser: HostUserNoHost, Audit: listAudit,
	}, s.listTransfers)
	s.ListAllTransfers = define(s, Spec{
		Name: "list_all_transfers", Action: authz.FilesRead, Reach: ReachFiltered, HostUser: HostUserNoHost, Audit: listAudit,
	}, s.listAllTransfers)
	s.CancelTransfer = define(s, Spec{
		Name: "cancel_transfer", Action: authz.FilesWrite, Reach: ReachHost, HostUser: HostUserNoHost, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategoryFile, Action: "transfer.cancel"},
	}, s.cancelTransfer)
}

func (s *Service) listTransfers(ctx context.Context, c *Call, req *ListTransfersRequest) (*ListTransfersResult, error) {
	return s.transfers(ctx, c, req.Project, req.TransferFilter)
}

func (s *Service) listAllTransfers(ctx context.Context, c *Call, req *ListAllTransfersRequest) (*ListTransfersResult, error) {
	return s.transfers(ctx, c, "", req.TransferFilter)
}

func (s *Service) transfers(ctx context.Context, c *Call, project string, f TransferFilter) (*ListTransfersResult, error) {
	page, err := f.page()
	if err != nil {
		return nil, err
	}
	rows, next, err := s.db.FileTransfers().List(ctx, c.visible(), storage.FileTransferFilter{
		ProjectID: project, HostID: f.HostID, Status: f.Status, Direction: f.Direction, Query: strings.TrimSpace(f.Query), PageOpts: page,
	})
	if err != nil {
		return nil, listError("list transfers", err)
	}
	names, err := hostNames(ctx, s, rows, func(ft *storage.FileTransfer) string { return ft.HostID })
	if err != nil {
		return nil, err
	}
	uploads, err := s.openUploads(ctx, rows)
	if err != nil {
		return nil, err
	}
	return &ListTransfersResult{Transfers: rows, NextCursor: next, HostNames: names, Uploads: uploads}, nil
}

func (s *Service) openUploads(ctx context.Context, rows []*storage.FileTransfer) (map[string]*storage.FileUpload, error) {
	var ids []string
	for _, ft := range rows {
		if ft.Direction == storage.TransferDirectionUpload && ft.Status == storage.TransferStatusRunning {
			ids = append(ids, ft.ID)
		}
	}
	uploads, err := s.db.FileUploads().ByTransfers(ctx, ids)
	if err != nil {
		return nil, uploadDBError(err)
	}
	return uploads, nil
}

func (s *Service) cancelTransfer(ctx context.Context, c *Call, _ *CancelTransferRequest) (*Done, error) {
	ft := c.Transfer
	c.setMeta("transfer_id", ft.ID)
	if done, err := s.cancelUpload(ctx, ft); err != nil || done {
		return &Done{}, err
	}
	if s.cancels == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "transfer cancel not configured")
	}
	// First, so that the client cannot go on with it in between.
	if err := s.db.FileTransfers().ForbidResume(ctx, ft.ID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "cancel transfer", Err: err}
	}
	inFlight := ft.Status == storage.TransferStatusPending || ft.Status == storage.TransferStatusRunning
	if !s.cancels.CancelAnywhere(ft.ID, inFlight) {
		// The row exists but nothing runs it: most often the
		// transfer already finished.
		return nil, Errorf(apierror.CodeNotFound, "no in-flight transfer to cancel")
	}
	return &Done{}, nil
}

// cancelUpload cancels ft if it is an upload in parts, which no replica
// need be working on; false when it is not.
func (s *Service) cancelUpload(ctx context.Context, ft *storage.FileTransfer) (bool, error) {
	host, err := s.db.Hosts().GetByID(ctx, ft.HostID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return false, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
	}
	return s.uploads.Cancel(ctx, ft, host)
}

// TransferRecorder writes file_transfers rows for the streaming file
// routes: created when a transfer starts, its progress, its outcome.
type TransferRecorder struct {
	db *storage.DB
}

// NewTransferRecorder returns a recorder over db.
func NewTransferRecorder(db *storage.DB) *TransferRecorder { return &TransferRecorder{db: db} }

// Create inserts the row of a starting transfer.
func (r *TransferRecorder) Create(ctx context.Context, ft *storage.FileTransfer) error {
	return r.db.FileTransfers().Create(ctx, ft)
}

// Get returns the row of transfer id, or storage.ErrNotFound.
func (r *TransferRecorder) Get(ctx context.Context, id string) (*storage.FileTransfer, error) {
	return r.db.FileTransfers().Get(ctx, id)
}

// Resume makes the row of a download run again, from bytes on.
func (r *TransferRecorder) Resume(ctx context.Context, id string, bytes int64) error {
	return r.db.FileTransfers().Resume(ctx, id, bytes)
}

// UpdateProgress records the bytes moved so far.
func (r *TransferRecorder) UpdateProgress(ctx context.Context, id string, bytes, wireBytes, total int64) error {
	return r.db.FileTransfers().UpdateProgress(ctx, id, bytes, wireBytes, total)
}

// Finish records the outcome.
func (r *TransferRecorder) Finish(ctx context.Context, id, status string, bytes, wireBytes int64, errMsg string, at time.Time) error {
	return r.db.FileTransfers().Finish(ctx, id, status, bytes, wireBytes, errMsg, at)
}

// TransferAudit writes the activity row of a finished transfer, the
// outcome the opening operation leaves to it (AuditSpec.FailuresOnly).
// A nil *TransferAudit records nothing.
type TransferAudit struct {
	rec    *activity.Recorder
	caller *Caller // nil: only the user of the transfer is known
	parts  *partReads
	as     string // the user of the host, "" for the agent
}

// NewTransferAudit returns a TransferAudit writing through rec.
func NewTransferAudit(rec *activity.Recorder) *TransferAudit {
	return &TransferAudit{rec: rec, parts: &partReads{}}
}

// By returns a for the requests of caller, whose token and address its rows
// then name.
func (a *TransferAudit) By(caller *Caller) *TransferAudit {
	if a == nil {
		return nil
	}
	return &TransferAudit{rec: a.rec, caller: caller, parts: a.parts, as: a.as}
}

// On returns a for what is done with files: its rows then name the user of the
// host, if it is done as one.
func (a *TransferAudit) On(files *HostFiles) *TransferAudit {
	if a == nil {
		return nil
	}
	return &TransferAudit{rec: a.rec, caller: a.caller, parts: a.parts, as: files.as.Name()}
}

// Access records that the caller did action (download.file, upload.file) with
// the file at path, without a transfer in the list; failure says why it failed.
func (a *TransferAudit) Access(host *storage.Host, action, path, failure string, meta map[string]any) {
	if a == nil || a.rec == nil || a.caller == nil {
		return
	}
	in := activity.Input{
		ProjectID: &host.ProjectID, Category: storage.CategoryFile, Action: action,
		TargetType: "host", TargetID: host.ID, TargetLabel: path,
		Outcome: storage.OutcomeSuccess, Error: failure,
	}
	if meta != nil || a.as != "" {
		in.Meta = a.withUser(meta)
	}
	if failure != "" {
		in.Outcome = storage.OutcomeError
	}
	setActor(&in, a.caller)
	a.rec.Record(in)
}

func (a *TransferAudit) withUser(meta map[string]any) map[string]any {
	if a.as == "" {
		return meta
	}
	out := map[string]any{"host_user": a.as}
	maps.Copy(out, meta)
	return out
}

// Finished records ft's outcome (its status, bytes, error and finish
// time) as action (download.archive, download.file, upload.file) on
// its host, labelled label; extra adds to the row's meta.
func (a *TransferAudit) Finished(ft *storage.FileTransfer, action, label string, extra map[string]any) {
	if a == nil || a.rec == nil {
		return
	}
	outcome := storage.OutcomeSuccess
	if ft.Status == storage.TransferStatusFailed {
		outcome = storage.OutcomeError
	}
	meta := map[string]any{
		"transfer_id":       ft.ID,
		"bytes_transferred": ft.BytesTransferred,
		"status":            ft.Status,
	}
	if ft.Origin != "" {
		meta["origin"] = ft.Origin
	}
	if ft.HostUser != "" {
		meta["host_user"] = ft.HostUser
	}
	maps.Copy(meta, extra)
	meta = a.withUser(meta)
	pid := ft.ProjectID
	in := activity.Input{
		ProjectID:   &pid,
		ActorType:   storage.ActorTypeUser,
		ActorUser:   ft.UserID,
		Category:    storage.CategoryFile,
		Action:      action,
		TargetType:  "host",
		TargetID:    ft.HostID,
		TargetLabel: label,
		Outcome:     outcome,
		Error:       ft.ErrorMessage,
		Meta:        meta,
	}
	if ft.FinishedAt != nil {
		in.At = *ft.FinishedAt
	}
	if a.caller != nil {
		setActor(&in, a.caller)
	}
	a.rec.Record(in)
}
