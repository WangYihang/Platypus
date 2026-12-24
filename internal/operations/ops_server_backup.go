package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ServerBackup is what the server knows of its own backups.
type ServerBackup struct {
	// LastAt is nil when platypus-server backup never ran.
	LastAt *time.Time
	Bytes  int64
	// Overdue: the last one is older than the setting backup.warn_days, or
	// there is none and the server is older than that.
	Overdue bool
	// WarnDays is that setting.
	WarnDays int
}

func (s *Service) getServerBackup(ctx context.Context, _ *Call, _ *SettingsRequest) (*ServerBackup, error) {
	reg, err := s.needSettings()
	if err != nil {
		return nil, err
	}
	out := &ServerBackup{WarnDays: reg.BackupWarnDays()}
	var last storage.LastBackup
	ok, err := s.db.State(ctx, storage.StateLastBackup, &last)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the last backup", Err: err}
	}
	since := last.At
	if ok {
		out.LastAt, out.Bytes = &last.At, last.Bytes
	} else if since, err = s.db.InstalledAt(ctx); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the age of the server", Err: err}
	}
	out.Overdue = out.WarnDays > 0 && s.now().Sub(since) > time.Duration(out.WarnDays)*24*time.Hour
	return out, nil
}
