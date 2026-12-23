package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/usage"
)

// The usage statistics an administrator can choose to share (#576): the
// server permission admin:settings, like the settings they are shown with.

func (s *Service) registerUsageStatistics() {
	s.GetUsageStatistics = define(s, Spec{Name: "get_usage_statistics", Action: authz.AdminSettings}, s.getUsageStatistics)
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

func usageState(st *usage.Statistics, err error) (*usage.Statistics, error) {
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read usage statistics", Err: err}
	}
	return st, nil
}
