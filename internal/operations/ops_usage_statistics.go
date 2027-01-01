package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/usage"
)

// The usage statistics that an administrator can choose to share (#578).

// SetUsageStatisticsRequest is the answer of an administrator. Only a person
// can give it, not a token.
type SetUsageStatisticsRequest struct {
	Share bool
}

func (*SetUsageStatisticsRequest) scope() Scope { return Scope{Server: true, Session: true} }

func (s *Service) needUsage() (*usage.Service, error) {
	if s.usage == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "usage statistics not configured")
	}
	return s.usage, nil
}

func (s *Service) getUsageStatistics(ctx context.Context, _ *Call, _ *SettingsRequest) (*usage.Statistics, error) {
	u, err := s.needUsage()
	if err != nil {
		return nil, err
	}
	return usageState(u.Statistics(ctx))
}

func (s *Service) setUsageStatistics(ctx context.Context, c *Call, req *SetUsageStatisticsRequest) (*usage.Statistics, error) {
	u, err := s.needUsage()
	if err != nil {
		return nil, err
	}
	c.setMeta("share", req.Share)
	changed, err := u.Share(ctx, req.Share)
	switch {
	case errors.Is(err, usage.ErrOff):
		return nil, Errorf(apierror.CodeNotConfigured, "%s", err.Error())
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store the answer", Err: err}
	case !changed:
		c.skipAudit() // such as a no in the setup of a server
	}
	return usageState(u.Statistics(ctx))
}

func usageState(st *usage.Statistics, err error) (*usage.Statistics, error) {
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read usage statistics", Err: err}
	}
	return st, nil
}
