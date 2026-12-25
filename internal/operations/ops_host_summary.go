package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// HostRecentlyOfflineDays is for how many days an offline host asks for
// attention. A host away for longer is still counted as offline, but no
// longer as news: a machine that is gone for good would otherwise ask
// until someone archives it.
const HostRecentlyOfflineDays = 7

// hostSummaryNames is how many hosts each list of a HostSummary names.
const hostSummaryNames = 3

// HostSummary is a project's hosts counted by presence.
type HostSummary struct {
	storage.HostSummary
	// RecentlyOfflineDays is HostRecentlyOfflineDays.
	RecentlyOfflineDays int `json:"recently_offline_days"`
}

func (s *Service) registerHostSummary() {
	s.HostSummary = define(s, Spec{Name: "host_summary", Action: authz.HostsRead, Reach: ReachFiltered}, s.hostSummary)
}

func (s *Service) hostSummary(ctx context.Context, c *Call, req *ProjectRequest) (*HostSummary, error) {
	now := time.Now()
	sum, err := s.db.Hosts().Summary(ctx, c.visible(), req.Project, storage.HostSummaryOpts{
		OnlineAfter: now.Add(-HostOnlineWindow),
		RecentAfter: now.AddDate(0, 0, -HostRecentlyOfflineDays),
		Names:       hostSummaryNames,
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count hosts", Err: err}
	}
	return &HostSummary{HostSummary: *sum, RecentlyOfflineDays: HostRecentlyOfflineDays}, nil
}
