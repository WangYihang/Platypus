package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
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

// TransferFilter narrows a transfer list.
type TransferFilter struct {
	HostID string `json:"host_id,omitempty"`
	Status string `json:"status,omitempty"`
	Limit  int    `json:"limit,omitempty"`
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

// ListTransfersResult is the rows, newest first.
type ListTransfersResult struct {
	Transfers []*storage.FileTransfer `json:"transfers"`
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
		Name: "list_transfers", Action: authz.FilesRead, Audit: listAudit,
	}, s.listTransfers)
	s.ListAllTransfers = define(s, Spec{
		Name: "list_all_transfers", Action: authz.FilesRead, Audit: listAudit,
	}, s.listAllTransfers)
	s.CancelTransfer = define(s, Spec{
		Name: "cancel_transfer", Action: authz.FilesWrite, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategoryFile, Action: "transfer.cancel"},
	}, s.cancelTransfer)
}

func (s *Service) listTransfers(ctx context.Context, _ *Call, req *ListTransfersRequest) (*ListTransfersResult, error) {
	return s.transfers(ctx, req.Project, req.TransferFilter)
}

func (s *Service) listAllTransfers(ctx context.Context, _ *Call, req *ListAllTransfersRequest) (*ListTransfersResult, error) {
	return s.transfers(ctx, "", req.TransferFilter)
}

func (s *Service) transfers(ctx context.Context, project string, f TransferFilter) (*ListTransfersResult, error) {
	filter := storage.FileTransferFilter{ProjectID: project, HostID: f.HostID, Status: f.Status}
	if f.Limit > 0 {
		filter.Limit = f.Limit
	}
	rows, err := s.db.FileTransfers().List(ctx, filter)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: err.Error(), Err: err}
	}
	return &ListTransfersResult{Transfers: rows}, nil
}

func (s *Service) cancelTransfer(_ context.Context, c *Call, _ *CancelTransferRequest) (*Done, error) {
	ft := c.Transfer
	c.setMeta("transfer_id", ft.ID)
	if s.cancels == nil {
		return nil, Errorf(KindUnsupported, "transfer cancel not configured")
	}
	inFlight := ft.Status == storage.TransferStatusPending || ft.Status == storage.TransferStatusRunning
	if !s.cancels.CancelAnywhere(ft.ID, inFlight) {
		// The row exists but nothing runs it: most often the
		// transfer already finished.
		return nil, Errorf(KindNotFound, "no in-flight transfer to cancel")
	}
	return &Done{}, nil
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
	rec *activity.Recorder
}

// NewTransferAudit returns a TransferAudit writing through rec.
func NewTransferAudit(rec *activity.Recorder) *TransferAudit { return &TransferAudit{rec: rec} }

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
	for k, v := range extra {
		meta[k] = v
	}
	pid := ft.ProjectID
	in := activity.Input{
		ProjectID:   &pid,
		ActorType:   storage.ActorTypeUser,
		ActorUser:   ft.UserID,
		Category:    storage.CategoryFile,
		Action:      action,
		TargetType:  "agent",
		TargetID:    ft.HostID,
		TargetLabel: label,
		Outcome:     outcome,
		Error:       ft.ErrorMessage,
		Meta:        meta,
	}
	if ft.FinishedAt != nil {
		in.At = *ft.FinishedAt
	}
	a.rec.Record(in)
}
