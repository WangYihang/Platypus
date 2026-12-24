package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Restoring a backup on a new server instead of making the first admin. Nobody
// can sign in yet: the bootstrap secret starts an upload, whose key does the
// rest. Every step checks that there is still no account.

// StartRestoreRequest begins an upload.
type StartRestoreRequest struct {
	Secret string
	Size   int64
}

func (*StartRestoreRequest) scope() Scope { return Scope{} }

// RestoreKey is the key of an upload.
type RestoreKey struct{ Key string }

// RestoreRequest is about the upload with this key.
type RestoreRequest struct{ Key string }

func (*RestoreRequest) scope() Scope { return Scope{} }

// RestorePartRequest is a part of the file.
type RestorePartRequest struct {
	Key    string
	Offset int64
	Data   []byte
}

func (*RestorePartRequest) scope() Scope { return Scope{} }

// UnlockRestoreRequest tries the password of the backup.
type UnlockRestoreRequest struct{ Key, Password string }

func (*UnlockRestoreRequest) scope() Scope { return Scope{} }

func (s *Service) registerRestore() {
	s.StartRestore = define(s, Spec{
		Name: "start_restore", Action: authz.Public, SideEffect: Destructive, Audit: authAudit("server.restore_upload"),
	}, s.startRestore)
	s.GetRestore = define(s, Spec{Name: "get_restore", Action: authz.Public}, s.getRestore)
	part := authAudit("server.restore_upload")
	part.FailuresOnly = true // the start has the row
	s.UploadRestorePart = define(s, Spec{Name: "upload_restore_part", Action: authz.Public, SideEffect: Additive, Audit: part}, s.uploadRestorePart)
	s.UnlockRestore = define(s, Spec{
		Name: "unlock_restore", Action: authz.Public, SideEffect: Additive, Audit: authAudit("server.restore_unlock"),
	}, s.unlockRestore)
	s.ConfirmRestore = define(s, Spec{
		Name: "confirm_restore", Action: authz.Public, SideEffect: Destructive, Audit: authAudit("server.restore_confirm"),
	}, s.confirmRestore)
	s.CancelRestore = define(s, Spec{
		Name: "cancel_restore", Action: authz.Public, SideEffect: Destructive, Audit: authAudit("server.restore_cancel"),
	}, s.cancelRestore)
}

func (s *Service) startRestore(ctx context.Context, c *Call, req *StartRestoreRequest) (*RestoreKey, error) {
	if s.restores == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "restoring is not set up here")
	}
	if err := s.maySetUp(ctx, c, req.Secret); err != nil {
		return nil, err
	}
	c.setMeta("bytes", req.Size)
	key, err := s.restores.Start(req.Size)
	if err != nil {
		return nil, restoreError(c, err)
	}
	return &RestoreKey{Key: key}, nil
}

// withRestore runs do on the upload with this key, if the server may still be
// replaced, and returns how the upload is then.
func (s *Service) withRestore(ctx context.Context, c *Call, key string, do func() error) (*backup.IncomingStatus, error) {
	if s.restores == nil {
		return nil, restoreError(c, backup.ErrNoIncoming)
	}
	// The key first: without it the answer is the same on every server.
	if _, err := s.restores.Status(key); err != nil {
		c.skipAudit() // anybody may ask, and the start of each upload has a row
		return nil, restoreError(c, err)
	}
	if err := s.notSetUp(ctx, c); err != nil {
		return nil, err
	}
	if err := do(); err != nil {
		return nil, restoreError(c, err)
	}
	st, err := s.restores.Status(key)
	if err != nil {
		return nil, restoreError(c, err)
	}
	return st, nil
}

func (s *Service) getRestore(ctx context.Context, c *Call, req *RestoreRequest) (*backup.IncomingStatus, error) {
	return s.withRestore(ctx, c, req.Key, func() error { return nil })
}

func (s *Service) uploadRestorePart(ctx context.Context, c *Call, req *RestorePartRequest) (*backup.IncomingStatus, error) {
	return s.withRestore(ctx, c, req.Key, func() error { return s.restores.Write(req.Key, req.Offset, req.Data) })
}

func (s *Service) unlockRestore(ctx context.Context, c *Call, req *UnlockRestoreRequest) (*backup.IncomingStatus, error) {
	st, err := s.withRestore(ctx, c, req.Key, func() error { return s.restores.Unlock(req.Key, req.Password) })
	if err == nil && st.Problem != "" {
		c.setOutcome(storage.OutcomeError, st.Err)
	}
	return st, err
}

func (s *Service) confirmRestore(ctx context.Context, c *Call, req *RestoreRequest) (*backup.IncomingStatus, error) {
	return s.withRestore(ctx, c, req.Key, func() error { return s.restores.Confirm(req.Key) })
}

func (s *Service) cancelRestore(_ context.Context, c *Call, req *RestoreRequest) (*Done, error) {
	if s.restores == nil {
		return nil, restoreError(c, backup.ErrNoIncoming)
	}
	if err := s.restores.Cancel(req.Key); err != nil {
		if errors.Is(err, backup.ErrNoIncoming) {
			c.skipAudit()
		}
		return nil, restoreError(c, err)
	}
	return &Done{}, nil
}

func restoreError(c *Call, err error) error {
	_, moved := errors.AsType[*backup.PositionError](err)
	switch {
	case errors.Is(err, backup.ErrNoIncoming):
		c.setOutcome(storage.OutcomeDenied, err.Error())
		return Errorf(apierror.CodeNotFound, "%s", err)
	case moved:
		return Errorf(apierror.CodeUploadPosition, "%s", err)
	case errors.Is(err, backup.ErrRestoring), errors.Is(err, backup.ErrNotReady):
		return Errorf(apierror.CodeConflict, "%s", err)
	case errors.Is(err, backup.ErrPostgres):
		return Errorf(apierror.CodeConflict, "this server uses PostgreSQL: restore with pg_restore, see docs/backup.md")
	case backup.ProblemOf(err) == backup.ProblemNoSpace:
		return Errorf(apierror.CodeNoSpace, "%s", err)
	case backup.ProblemOf(err) == backup.ProblemNotABackup:
		return Errorf(apierror.CodeInvalidArgument, "%s", err)
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "restore a backup", Err: err}
}
