package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/checks"
)

// ServerChecks says whether the server is well.
type ServerChecks struct {
	// Checks are the rows, the worst first.
	Checks []checks.Check `json:"checks"`
	// Problems are the warnings and problems. One with the same cause as
	// another does not count again.
	Problems int `json:"problems"`
	// Unknown are those that could not be found out.
	Unknown int `json:"unknown"`
}

func (s *Service) getServerChecks(ctx context.Context, c *Call, _ *SettingsRequest) (*ServerChecks, error) {
	if s.checks == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "the server does not check itself")
	}
	out := &ServerChecks{Checks: s.checks.Results(ctx)}
	out.Problems, out.Unknown = checks.Count(out.Checks)
	for i, row := range out.Checks {
		if row.Project == "" {
			continue
		}
		may, err := s.authz.Uses(ctx, &c.Caller.Principal, authz.AlertsManage, authz.Resource{ProjectID: row.Project})
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "check the permission", Err: err}
		}
		if !may {
			out.Checks[i] = checks.Check{Name: row.Name, State: row.State, Reason: checks.Text{Code: "channel_hidden"}, Since: row.Since, AsOf: row.AsOf}
		}
	}
	return out, nil
}
