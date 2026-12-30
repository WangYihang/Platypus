package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// InventoryStatusRequest names the host whose collection status to
// read.
type InventoryStatusRequest struct {
	HostTarget
}

func (r *InventoryStatusRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// InventoryStatusResult is a host's inventory collection status.
type InventoryStatusResult struct {
	HostID string `json:"host_id"`
	Online bool   `json:"online"`
	// ScheduleIntervalSeconds is the scheduled collection interval of
	// the environment and command history; 0 when scheduled collection
	// is off. IntervalSeconds of a kind is that kind's own.
	ScheduleIntervalSeconds int64                 `json:"schedule_interval_seconds"`
	PolicyMode              string                `json:"policy_mode" enums:"full,masked,disabled"`
	Kinds                   []InventoryKindStatus `json:"kinds"`
	// Reads are the readings that only a person starts and that were made here.
	Reads []ReadStatus `json:"reads"`
	// Actions are what is being done to containers and services now.
	Actions []Acting `json:"actions" jsonschema:"What is being done to containers and services of the host now."`
}

// InventoryKindStatus is the collection status of one inventory kind.
type InventoryKindStatus struct {
	Kind string `json:"kind" enums:"environment,command_history,ssh_audit,auth_events,autostart,containers,credential_files,network_security,package_audit,hardware,developer_tools,git_repositories,file_integrity,neighbours,services,backups,vulnerabilities"`
	// AutoCollect: the policy allows connect-time and scheduled
	// collection of this kind.
	AutoCollect bool `json:"auto_collect"`
	// IntervalSeconds is how often this kind is collected on a
	// schedule, now: a suspicious login makes some kinds hourly for a
	// day. 0 when it is not.
	IntervalSeconds int64 `json:"interval_seconds"`
	LastAttemptUnix int64 `json:"last_attempt_unix"`
	// ReadingSinceUnix: somebody asked to collect it now, and it is not done.
	ReadingSinceUnix int64 `json:"reading_since_unix,omitempty" jsonschema:"Somebody asked to collect it now and it is not done; absent when it is."`
	// WaitingTaskID: all places of the server are taken, and it waits for one
	// since then, as this task.
	WaitingTaskID       string `json:"waiting_task_id,omitempty" jsonschema:"It waits since then for a free place on the server, as this task."`
	LastSuccessUnix     int64  `json:"last_success_unix"`
	LastError           string `json:"last_error,omitempty"`
	LastTrigger         string `json:"last_trigger,omitempty" enums:"connect,manual,schedule,alert"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	// Warnings: what the last successful collection could not cover,
	// e.g. a home whose history it was denied (#512).
	Warnings []string `json:"warnings,omitempty"`
	// NextRunUnix is when the scheduler next collects this kind while
	// the host stays online; 0 when it is not scheduled (scheduling
	// off, kind off by policy, collector held back, no backup check applies, comparison with known
	// vulnerabilities turned off).
	NextRunUnix int64 `json:"next_run_unix"`
	// LookOnly: the host is set to look only and does not provide this kind,
	// so what is stored is no longer updated.
	LookOnly bool `json:"look_only,omitempty"`
	// PluginID is the system plugin that collects this kind.
	PluginID string `json:"plugin_id"`
	// CollectorMissing: the last attempt found the collector missing or
	// disabled on the agent, e.g. on an OS it does not support.
	CollectorMissing bool `json:"collector_missing,omitempty"`
	// MissingPermissions are the capabilities that the plugin asks for and
	// was not granted on this host. It reads nothing there and does not
	// always say so, so what was collected is not complete.
	MissingPermissions []string `json:"missing_permissions,omitempty"`
	// HeldBack is set when the server does not install the collector
	// on this agent because the agent is too old to run it (#463).
	HeldBack *PluginHold `json:"held_back,omitempty"`
}

// PluginHold is a plugin build the server holds back from an agent.
type PluginHold struct {
	Version string `json:"version"`
	// Reason, e.g. "needs agent upgrade: missing host_fs_listdir_page".
	Reason  string   `json:"reason"`
	Missing []string `json:"missing"`
	// NeedsAgentUpgrade: upgrading the agent resolves it.
	NeedsAgentUpgrade bool `json:"needs_agent_upgrade"`
}

func (s *Service) registerInventoryStatus() {
	s.GetInventoryStatus = define(s, Spec{
		Name:   "get_inventory_status",
		Action: authz.InventoryRead,
		Reach:  ReachHost,
		// A read: the web UI polls it, so only non-REST calls are
		// recorded.
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.status.view", Reads: true, Target: TargetHost},
	}, s.getInventoryStatus)
}

func (s *Service) getInventoryStatus(ctx context.Context, c *Call, _ *InventoryStatusRequest) (*InventoryStatusResult, error) {
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	// Before the statuses: what ends meanwhile is still read then, and not gone
	// without a result.
	reading, acts, err := s.readingOnHost(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load what is being done", Err: err}
	}
	statuses, err := s.db.InventoryStatuses().ListByHost(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory status", Err: err}
	}
	held, err := inventory.HeldBack(ctx, s.db, c.Host.AgentID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load plugin install blocks", Err: err}
	}
	ungranted, err := s.ungranted(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	sooner, err := inventory.LoadSooner(ctx, s.db, now)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load what is collected sooner", Err: err}
	}
	schedule := settings.New(s.db, nil)
	out := &InventoryStatusResult{
		HostID: c.Host.ID, Online: HostOnline(c.Host, now),
		ScheduleIntervalSeconds: int64(schedule.InventoryScheduleInterval().Seconds()), PolicyMode: policyMode(pol),
		Kinds: make([]InventoryKindStatus, 0, len(inventory.Kinds)), Reads: readStatuses(statuses, reading), Actions: actings(acts),
	}
	for _, kind := range inventory.Kinds {
		ks := kindStatus(c.Host, kind, pol, statuses[kind], inventory.Interval(schedule, kind), sooner, now.Unix())
		ks.ReadingSinceUnix, ks.WaitingTaskID = reading[kind].unix, reading[kind].waits
		ks.MissingPermissions = ungranted[ks.PluginID]
		if b := held[ks.PluginID]; b != nil {
			ks.HeldBack = pluginHold(b)
			ks.NextRunUnix = 0
		}
		if !inventory.Wanted(ctx, s.db, c.Host.ID, kind) {
			ks.NextRunUnix, ks.IntervalSeconds = 0, 0
		}
		out.Kinds = append(out.Kinds, ks)
	}
	return out, nil
}

// ungranted is what each plugin installed on the host asks for and was not
// granted, by plugin id. "log" needs no grant.
func (s *Service) ungranted(ctx context.Context, hostID string) (map[string][]string, error) {
	installed, err := s.db.HostPlugins().ReportedByHost(ctx, hostID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load installed plugins", Err: err}
	}
	out := map[string][]string{}
	for _, p := range installed {
		for _, scope := range p.Scopes {
			if scope.Family != string(pluginbundle.CapLog) && !slices.Contains(p.Granted, scope.Family) {
				out[p.PluginID] = append(out[p.PluginID], scope.Family)
			}
		}
	}
	return out, nil
}

func kindStatus(
	host *storage.Host, kind string, pol *storage.InventoryPolicy, st *storage.InventoryStatus, interval time.Duration,
	sooner inventory.Sooner, nowUnix int64,
) InventoryKindStatus {
	ks := InventoryKindStatus{Kind: kind, AutoCollect: pol.AutoCollects(kind), PluginID: inventory.PluginFor(kind, host.OS)}
	if st != nil {
		ks.LastAttemptUnix, ks.LastSuccessUnix = st.LastAttemptUnix, st.LastSuccessUnix
		ks.LastError, ks.LastTrigger, ks.ConsecutiveFailures = st.LastError, st.LastTrigger, st.ConsecutiveFailures
		ks.Warnings = st.LastWarnings
		ks.CollectorMissing = inventory.PluginUnavailable(errors.New(st.LastError))
	}
	ks.LookOnly = notUpdated(host, kind)
	if ks.LookOnly {
		return ks
	}
	if ks.AutoCollect && interval > 0 {
		var next int64
		next, interval = sooner.Next(st, host.ID, kind, interval)
		ks.NextRunUnix = max(next, nowUnix)
	}
	ks.IntervalSeconds = int64(interval.Seconds())
	return ks
}

func pluginHold(b *storage.PluginInstallBlock) *PluginHold {
	missing := b.Missing
	if missing == nil {
		missing = []string{}
	}
	return &PluginHold{
		Version: b.Version, Reason: b.Reason, Missing: missing,
		NeedsAgentUpgrade: strings.HasPrefix(b.Reason, plugincompat.NeedsUpgradePrefix),
	}
}
