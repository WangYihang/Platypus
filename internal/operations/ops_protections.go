package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
)

// Protections says how the server is set where there is a stricter choice.
type Protections struct {
	// SecondFactor is of whom a second factor is required.
	SecondFactor string `json:"second_factor" enums:"nobody,administrators,everybody"`
	// MinPasswordLength is how many characters a new password needs.
	MinPasswordLength int `json:"min_password_length"`
	// UnknownPublishers: plugins of publishers that nobody trusts can be installed.
	UnknownPublishers bool `json:"unknown_publishers"`
	// AccountMessages: a channel of the server is told what happens to accounts.
	AccountMessages bool `json:"account_messages"`
	// KeyWithData: the key that encrypts the private keys is in the data directory.
	KeyWithData bool `json:"key_with_data"`
	// HostApproval: a new host waits until somebody approves it.
	HostApproval bool `json:"host_approval"`
}

// OldRecordingsRequest asks for the recordings that are older than Days.
type OldRecordingsRequest struct {
	Days int
}

func (*OldRecordingsRequest) scope() Scope { return Scope{Server: true} }

// OldRecordings is what recordings.retention_days would delete.
type OldRecordings struct {
	Count int `json:"count"`
}

func (s *Service) registerProtections() {
	s.GetProtections = define(s, Spec{Name: "get_protections", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.getProtections)
	s.CountOldRecordings = define(s, Spec{Name: "count_old_recordings", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.countOldRecordings)
}

func (s *Service) getProtections(ctx context.Context, _ *Call, _ *SettingsRequest) (*Protections, error) {
	reg, err := s.needSettings()
	if err != nil {
		return nil, err
	}
	told, err := s.db.Alerts().AccountEventsTold(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the channels", Err: err}
	}
	required, err := reg.RequireSecondFactor(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read who needs a second factor", Err: err}
	}
	shortest, err := s.minPasswordLength(ctx)
	if err != nil {
		return nil, err
	}
	return &Protections{
		SecondFactor:      required,
		MinPasswordLength: shortest,
		UnknownPublishers: reg.PluginsAllowUnknownPublishers(),
		AccountMessages:   told,
		KeyWithData:       s.keyWithData,
		HostApproval:      reg.EnrollmentRequireApproval(),
	}, nil
}

func (s *Service) countOldRecordings(ctx context.Context, _ *Call, req *OldRecordingsRequest) (*OldRecordings, error) {
	if req.Days < 1 || req.Days > 36500 {
		return nil, Errorf(apierror.CodeInvalidArgument, "days must be from 1 to 36500")
	}
	n, err := s.db.TerminalRecordings().CountFinishedBefore(ctx, time.Now().UTC().AddDate(0, 0, -req.Days))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count the recordings", Err: err}
	}
	return &OldRecordings{Count: n}, nil
}
