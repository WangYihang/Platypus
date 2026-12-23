package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/usage"
)

// The usage statistics an administrator can choose to share (#576): the
// server permission admin:settings, like the settings they are shown with.

// SetUsageStatisticsRequest is the answer of an administrator.
type SetUsageStatisticsRequest struct {
	Share bool
}

func (*SetUsageStatisticsRequest) scope() Scope { return Scope{Server: true} }

func (s *Service) registerUsageStatistics() {
	s.GetUsageStatistics = define(s, Spec{Name: "get_usage_statistics", Action: authz.AdminSettings}, s.getUsageStatistics)
	s.SetUsageStatistics = define(s, Spec{
		Name: "set_usage_statistics", Action: authz.AdminSettings, SideEffect: Destructive, Audit: settingsAudit("usage_statistics.set"),
	}, s.setUsageStatistics)
	s.DeleteUsageStatistics = define(s, Spec{
		Name: "delete_usage_statistics", Action: authz.AdminSettings, SideEffect: Destructive, Audit: settingsAudit("usage_statistics.delete"),
	}, s.deleteUsageStatistics)
}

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
	switch err := u.Share(ctx, req.Share); {
	case errors.Is(err, usage.ErrOff):
		return nil, Errorf(apierror.CodeNotConfigured, "%s", err.Error())
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store the answer", Err: err}
	}
	return usageState(u.Statistics(ctx))
}

func (s *Service) deleteUsageStatistics(ctx context.Context, _ *Call, _ *SettingsRequest) (*usage.Statistics, error) {
	u, err := s.needUsage()
	if err != nil {
		return nil, err
	}
	if err := u.Delete(ctx); err != nil {
		if refused, ok := errors.AsType[*usage.ReceiverError](err); ok {
			return nil, Errorf(apierror.CodeUpstream, "what was sent could not be deleted: %s; try again later", refused.Error())
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete what was sent", Err: err}
	}
	return usageState(u.Statistics(ctx))
}

func usageState(st *usage.Statistics, err error) (*usage.Statistics, error) {
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read usage statistics", Err: err}
	}
	return st, nil
}
