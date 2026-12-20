package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// InventoryStatusRequest names the host whose collection status to
// read.
type InventoryStatusRequest struct {
	HostTarget
}

func (r *InventoryStatusRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// InventoryStatusResult is a host's inventory collection status (#461).
type InventoryStatusResult struct {
	HostID string `json:"host_id"`
	Online bool   `json:"online"`
	// ScheduleIntervalSeconds is the scheduled collection interval;
	// 0 when scheduled collection is off.
	ScheduleIntervalSeconds int64                 `json:"schedule_interval_seconds"`
	PolicyMode              string                `json:"policy_mode"`
	Kinds                   []InventoryKindStatus `json:"kinds"`
}

// InventoryKindStatus is the collection status of one inventory kind.
type InventoryKindStatus struct {
	Kind string `json:"kind"`
	// AutoCollect: the policy allows connect-time and scheduled
	// collection of this kind.
	AutoCollect         bool   `json:"auto_collect"`
	LastAttemptUnix     int64  `json:"last_attempt_unix"`
	LastSuccessUnix     int64  `json:"last_success_unix"`
	LastError           string `json:"last_error,omitempty"`
	LastTrigger         string `json:"last_trigger,omitempty"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	// NextRunUnix is when the scheduler next collects this kind while
	// the host stays online; 0 when it is not scheduled (scheduling
	// off, kind off by policy).
	NextRunUnix int64 `json:"next_run_unix"`
}

func (s *Service) registerInventoryStatus() {
	s.GetInventoryStatus = define(s, Spec{
		Name:   "get_inventory_status",
		Action: authz.InventoryRead,
	}, s.getInventoryStatus)
}

func (s *Service) getInventoryStatus(ctx context.Context, c *Call, _ *InventoryStatusRequest) (*InventoryStatusResult, error) {
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load inventory policy", Err: err}
	}
	statuses, err := s.db.InventoryStatuses().ListByHost(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "load inventory status", Err: err}
	}
	now := time.Now().UTC()
	interval := settings.New(s.db, nil).InventoryScheduleInterval()
	out := &InventoryStatusResult{
		HostID: c.Host.ID, Online: HostOnline(c.Host.LastSeenAt, now),
		ScheduleIntervalSeconds: int64(interval.Seconds()), PolicyMode: policyMode(pol),
		Kinds: make([]InventoryKindStatus, 0, len(inventory.Kinds)),
	}
	for _, kind := range inventory.Kinds {
		out.Kinds = append(out.Kinds, kindStatus(c.Host.ID, kind, pol, statuses[kind], interval, now.Unix()))
	}
	return out, nil
}

func kindStatus(
	hostID, kind string, pol *storage.InventoryPolicy, st *storage.InventoryStatus, interval time.Duration, nowUnix int64,
) InventoryKindStatus {
	ks := InventoryKindStatus{Kind: kind, AutoCollect: pol.AutoCollects(kind)}
	if st != nil {
		ks.LastAttemptUnix, ks.LastSuccessUnix = st.LastAttemptUnix, st.LastSuccessUnix
		ks.LastError, ks.LastTrigger, ks.ConsecutiveFailures = st.LastError, st.LastTrigger, st.ConsecutiveFailures
	}
	if ks.AutoCollect && interval > 0 {
		ks.NextRunUnix = max(inventory.NextRun(st, hostID, kind, interval), nowUnix)
	}
	return ks
}
