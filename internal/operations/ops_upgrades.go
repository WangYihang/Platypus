package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Agent self-upgrade: one agent, or a batch of them, which is a
// stored bulk task of kind "agent_upgrade". Whether the caller may
// upgrade a project's agents is authz's (hosts:upgrade).

// bulkKindAgentUpgrade is the kind of an agent upgrade batch's task. Its
// stored request is an UpgradeTarget, a host's result an UpgradeOutcome.
const bulkKindAgentUpgrade = "agent_upgrade"

// UpgradeTarget is the build an upgrade installs. Both fields are
// optional: "" means the channel head / "stable".
type UpgradeTarget struct {
	// optional is for the API description. omitempty would say so too, but
	// this is also stored as the request of a bulk task, which has both.
	TargetVersion string `json:"target_version" validate:"optional"`
	Channel       string `json:"channel" validate:"optional"`
}

func (t UpgradeTarget) channel() string {
	if t.Channel == "" {
		return "stable"
	}
	return t.Channel
}

// UpgradeAgentRequest upgrades one agent.
type UpgradeAgentRequest struct {
	HostTarget
	UpgradeTarget
}

func (r *UpgradeAgentRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// UpgradeOutcome is how an upgrade ended, as far as the server saw.
type UpgradeOutcome struct {
	Status       string `json:"status" enums:"exited,failed,in_progress,unknown"` // "exited" | "failed" | "in_progress" | "unknown"
	Phase        string `json:"phase"`                                            // last phase observed
	ResolvedVer  string `json:"resolved_version,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
	BytesDone    uint64 `json:"bytes_done,omitempty"`
	BytesTotal   uint64 `json:"bytes_total,omitempty"`
}

// StartUpgradeBatchRequest starts a bulk upgrade in Project.
type StartUpgradeBatchRequest struct {
	Project string `json:"-"`
	// AgentIDs to upgrade. Ignored when AllAffected is set.
	AgentIDs []string `json:"agent_ids,omitempty"`
	// AllAffected upgrades every host the summary lists.
	AllAffected bool `json:"all_affected,omitempty" example:"true"`
	// TargetVersion / Channel as for one agent.
	TargetVersion string `json:"target_version,omitempty"`
	Channel       string `json:"channel,omitempty"`
	// MaxConcurrency lowers the server's cap; 0 keeps it.
	MaxConcurrency int `json:"max_concurrency,omitempty"`
	// Selector is how the caller chose the agents, such as
	// "tag:env=prod"; recorded in the activity log only.
	Selector string `json:"selector,omitempty"`
	// RetryOf is the task this call repeats (bulk_task_retry).
	RetryOf string `json:"-"`
}

// The listed agents are authorized one by one; all_affected takes the
// project's own hosts, so the project check is enough.
func (r *StartUpgradeBatchRequest) scope() Scope {
	if r.AllAffected {
		return Scope{Project: r.Project}
	}
	return Scope{Project: r.Project, Agents: r.AgentIDs, Bulk: true}
}

// GetUpgradeBatchRequest names one batch of Project.
type GetUpgradeBatchRequest struct {
	Project string `json:"project"`
	BatchID string `json:"batch_id"`
}

func (r *GetUpgradeBatchRequest) scope() Scope { return Scope{Project: r.Project} }

// UpgradeSummary is the project's hosts that need an agent upgrade.
type UpgradeSummary struct {
	// LatestAgentVersion is the distributor's current agent build; ""
	// when none is published (then no host counts as outdated).
	LatestAgentVersion string `json:"latest_agent_version"`
	// AffectedHosts = hosts listed below: held back or outdated, and of
	// a platform the build exists for.
	AffectedHosts       int `json:"affected_hosts"`
	OnlineAffectedHosts int `json:"online_affected_hosts"`
	HeldBackHosts       int `json:"held_back_hosts"`
	OutdatedHosts       int `json:"outdated_hosts"`
	// HeldBackPluginCount is the number of distinct plugins held back
	// on at least one host for want of an agent upgrade.
	HeldBackPluginCount int              `json:"held_back_plugin_count"`
	HeldBackPlugins     []HeldBackPlugin `json:"held_back_plugins"`
	// Affected hosts only.
	Hosts []UpgradeSummaryHost `json:"hosts"`
}

// HeldBackPlugin is one (plugin, version) held back on Hosts hosts.
type HeldBackPlugin struct {
	PluginID string `json:"plugin_id"`
	// The version held back, not the one installed.
	Version string   `json:"version"`
	Hosts   int      `json:"hosts"`
	Reasons []string `json:"reasons"`
}

// UpgradeSummaryHost is one affected host.
type UpgradeSummaryHost struct {
	HostID       string `json:"host_id"`
	AgentID      string `json:"agent_id"`
	Hostname     string `json:"hostname"`
	Online       bool   `json:"online"`
	BuildVersion string `json:"build_version"`
	// LegacyAgent: the agent never advertised what it can run (built
	// before #406).
	LegacyAgent bool `json:"legacy_agent"`
	// Outdated: build_version is older than LatestAgentVersion.
	Outdated bool `json:"outdated"`
	// HeldBack: at least one plugin version waits for an agent
	// upgrade on this host.
	HeldBack bool                 `json:"held_back"`
	Blocks   []PluginInstallBlock `json:"blocks"`
}

// PluginInstallBlock is a plugin version the reconcile holds back
// from a host.
type PluginInstallBlock struct {
	PluginID    string   `json:"plugin_id"`
	Version     string   `json:"version"`
	Reason      string   `json:"reason"`
	Missing     []string `json:"missing"`
	Source      string   `json:"source"`
	CreatedAtMs int64    `json:"created_at_ms"`
	UpdatedAtMs int64    `json:"updated_at_ms"`
}

// Per-host states of a batch item.
const (
	UpgradeItemQueued         = "queued"
	UpgradeItemRunning        = "running"
	UpgradeItemExited         = "exited"      // agent installed the build and is restarting
	UpgradeItemFailed         = "failed"      // agent reported a failure, or the stream did not open
	UpgradeItemInProgress     = "in_progress" // timed out waiting; may still finish
	UpgradeItemSkippedOffline = "skipped_offline"
	UpgradeItemSkippedBusy    = "skipped_busy" // another batch is upgrading it
	UpgradeItemError          = "error"        // cancelled, or the server stopped during the upgrade
)

// UpgradeBatchItem is one agent of a batch.
type UpgradeBatchItem struct {
	AgentID         string `json:"agent_id"`
	HostID          string `json:"host_id"`
	Hostname        string `json:"hostname"`
	State           string `json:"state"`
	Phase           string `json:"phase,omitempty"`
	ResolvedVersion string `json:"resolved_version,omitempty"`
	ErrorCode       string `json:"error_code,omitempty"`
	ErrorMessage    string `json:"error_message,omitempty"`
	BytesDone       uint64 `json:"bytes_done,omitempty"`
	BytesTotal      uint64 `json:"bytes_total,omitempty"`
	StartedAtMs     int64  `json:"started_at_ms,omitempty"`
	FinishedAtMs    int64  `json:"finished_at_ms,omitempty"`
}

// UpgradeBatch is the progress of one bulk upgrade.
type UpgradeBatch struct {
	ID             string             `json:"id"`
	ProjectID      string             `json:"project_id"`
	TargetVersion  string             `json:"target_version"`
	Channel        string             `json:"channel"`
	MaxConcurrency int                `json:"max_concurrency"`
	CreatedAtMs    int64              `json:"created_at_ms"`
	FinishedAtMs   int64              `json:"finished_at_ms,omitempty"`
	Done           bool               `json:"done"`
	Items          []UpgradeBatchItem `json:"items"`
}

func (s *Service) registerUpgrades() {
	s.UpgradeAgent = define(s, Spec{
		Name: "upgrade_agent", Action: authz.HostsUpgrade, Reach: ReachHost, SideEffect: Destructive,
		// The flow writes its own start and end rows; the operation's
		// row records only what stopped it before or at the start.
		Audit: &AuditSpec{Category: storage.CategoryAdmin, Action: "agent.upgrade", FailuresOnly: true},
	}, s.upgradeAgent)
	s.UpgradeSummary = define(s, Spec{Name: "upgrade_summary", Action: authz.HostsRead, Reach: ReachFiltered}, s.upgradeSummary)
	s.StartUpgradeBatch = define(s, Spec{
		Name: "start_upgrade_batch", Action: authz.HostsUpgrade, Reach: ReachFiltered, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAdmin, Action: "agent.upgrade.bulk", Target: TargetProject},
	}, s.startUpgradeBatch)
	s.GetUpgradeBatch = define(s, Spec{Name: "get_upgrade_batch", Action: authz.HostsUpgrade, Reach: ReachFiltered}, s.getUpgradeBatch)
}

func (s *Service) upgradeAgent(ctx context.Context, c *Call, req *UpgradeAgentRequest) (*UpgradeOutcome, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	s.tellWorkers(ctx, c, ActUpgradeAgent, "")
	// Detached from the request: the upgrade must not abort because the
	// caller went away.
	out, err := s.upg.run(context.WithoutCancel(ctx), c.Resource.ProjectID, agentID, req.UpgradeTarget, c.Caller, s.upg.recorder(c.Caller, nil), nil)
	switch {
	case errors.Is(err, errUpgradeOffline):
		return nil, Errorf(apierror.CodeOffline, "agent not connected")
	case err != nil:
		return nil, &Error{Kind: apierror.CodeUpstream, Msg: "open upgrade stream: " + err.Error(), Err: err}
	}
	return &out, nil
}

func (s *Service) upgradeSummary(ctx context.Context, c *Call, req *ProjectRequest) (*UpgradeSummary, error) {
	out, err := s.upg.summary(ctx, c.visible(), req.Project, s.upg.cache.get(ctx, s.upg.Latest))
	if err != nil {
		log.Warn("agent upgrades: summary for %s: %v", req.Project, err)
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "build upgrade summary", Err: err}
	}
	return &out, nil
}

func (s *Service) getUpgradeBatch(ctx context.Context, c *Call, req *GetUpgradeBatchRequest) (*UpgradeBatch, error) {
	reach := c.visible()
	t, err := s.db.BulkTasks().Get(ctx, reach, req.BatchID)
	switch {
	case t == nil && !errors.Is(err, storage.ErrNotFound):
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read upgrade batch", Err: err}
	case t == nil:
		if reach.Limited() {
			return nil, Errorf(apierror.CodeNotFound, "batch not found")
		}
		return s.bulk.oldUpgradeBatch(ctx, req.Project, req.BatchID)
	case t.Kind != bulkKindAgentUpgrade || t.ProjectID != req.Project:
		return nil, Errorf(apierror.CodeNotFound, "batch not found")
	}
	return s.upgradeBatch(ctx, reach, t)
}

func (s *Service) startUpgradeBatch(ctx context.Context, c *Call, req *StartUpgradeBatchRequest) (*UpgradeBatch, error) {
	reach := c.visible()
	hosts, err := s.upgradeBatchHosts(ctx, reach, c.Hosts, req)
	if err != nil {
		return nil, err
	}
	busy, err := s.bulk.oldUpgradesRunning(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read upgrade batches", Err: err}
	}
	const busyWhy = "already being upgraded by batch"
	for _, h := range hosts {
		switch old := busy[h.AgentID]; {
		case !s.upg.online(h.AgentID):
			h.State, h.Error = storage.BulkOffline, "agent not connected"
		case old != "":
			h.State, h.Code, h.Error = storage.BulkFailed, storage.BulkCodeBusy, busyWhy+" "+old
		}
	}
	target := UpgradeTarget{TargetVersion: req.TargetVersion, Channel: req.Channel}
	target.Channel = target.channel()
	request, err := json.Marshal(target)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store bulk task", Err: err}
	}
	limit := s.upg.MaxConcurrency
	if req.MaxConcurrency > 0 && req.MaxConcurrency < limit {
		limit = req.MaxConcurrency
	}
	t, err := s.createBulkTask(ctx, c, &BulkRequest{Selector: req.Selector, MaxConcurrency: limit}, &storage.BulkTask{
		Kind: bulkKindAgentUpgrade, Title: target.title(), Request: string(request), RetryOf: req.RetryOf, Exclusive: busyWhy,
	}, "", hosts)
	if err != nil {
		return nil, err
	}

	c.setMeta("batch_id", t.ID)
	c.setMeta("requested", strconv.Itoa(len(hosts)))
	c.setMeta("queued", strconv.Itoa(t.Counts[storage.BulkQueued]))
	c.setMeta("skipped_offline", strconv.Itoa(t.Counts[storage.BulkOffline]))
	c.setMeta("target_version", target.TargetVersion)
	c.setMeta("channel", target.Channel)
	c.setMeta("max_concurrency", strconv.Itoa(limit))
	c.setMeta("all_affected", strconv.FormatBool(req.AllAffected))
	setSelectorMeta(c, req.Selector)

	b, err := s.upgradeBatch(ctx, reach, t)
	if t.FinishedAt == 0 { // else no host is left to upgrade
		s.bulk.start(ctx, t.ID, nil)
	}
	return b, err
}

// title says in one line what an upgrade to t installs.
func (t UpgradeTarget) title() string {
	version := t.TargetVersion
	if version == "" {
		version = "latest"
	}
	return TruncateForAudit(version+" ("+t.channel()+")", 256)
}

// upgradeBatchHosts is the batch's hosts, each once, in order: the listed
// ones, or every host in reach the summary lists. Either way a batch holds at
// most MaxBulkAgents hosts.
func (s *Service) upgradeBatchHosts(ctx context.Context, reach storage.HostReach, listed []*storage.Host, req *StartUpgradeBatchRequest) ([]*storage.BulkTaskHost, error) {
	if !req.AllAffected {
		if len(req.AgentIDs) == 0 {
			return nil, Errorf(apierror.CodeInvalidArgument, "agent_ids must be non-empty, or set all_affected")
		}
		return taskHosts(listed), nil
	}
	sum, err := s.upg.summary(ctx, reach, req.Project, s.upg.Latest(ctx))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "build upgrade summary", Err: err}
	}
	if len(sum.Hosts) > MaxBulkAgents {
		return nil, tooManyAgents(len(sum.Hosts))
	}
	hosts := make([]*storage.BulkTaskHost, len(sum.Hosts))
	for i, h := range sum.Hosts {
		hosts[i] = &storage.BulkTaskHost{HostID: h.HostID, AgentID: h.AgentID, Hostname: h.Hostname}
	}
	return hosts, nil
}

// upgradeBatch is t, an agent upgrade task, with its hosts in reach, as the
// upgrade routes show it.
func (s *Service) upgradeBatch(ctx context.Context, reach storage.HostReach, t *storage.BulkTask) (*UpgradeBatch, error) {
	hosts, err := s.db.BulkTasks().Hosts(ctx, reach, t.ID, storage.BulkHostFilter{})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read upgrade batch", Err: err}
	}
	// A request sealed with another key leaves the target empty.
	var target UpgradeTarget
	_ = json.Unmarshal([]byte(t.Request), &target)
	b := &UpgradeBatch{
		ID: t.ID, ProjectID: t.ProjectID, TargetVersion: target.TargetVersion, Channel: target.Channel,
		MaxConcurrency: t.MaxConcurrency, CreatedAtMs: t.CreatedAt, FinishedAtMs: t.FinishedAt, Done: t.FinishedAt != 0,
		Items: make([]UpgradeBatchItem, len(hosts)),
	}
	for i, h := range hosts {
		b.Items[i] = upgradeBatchItem(h)
	}
	return b, nil
}

func upgradeBatchItem(h *storage.BulkTaskHost) UpgradeBatchItem {
	it := UpgradeBatchItem{
		AgentID: h.AgentID, HostID: h.HostID, Hostname: h.Hostname, State: upgradeItemState(h),
		StartedAtMs: h.StartedAt, FinishedAtMs: h.FinishedAt,
	}
	if out := upgradeOutcomeOf(h); out != nil {
		it.Phase, it.ResolvedVersion, it.BytesDone, it.BytesTotal = out.Phase, out.ResolvedVer, out.BytesDone, out.BytesTotal
		it.ErrorCode, it.ErrorMessage = out.ErrorCode, out.ErrorMessage
	}
	if it.ErrorMessage == "" && it.State != UpgradeItemInProgress {
		it.ErrorMessage = h.Error
	}
	return it
}

// upgradeOutcomeOf is what h's agent reported of its upgrade so far, nil
// before it did.
func upgradeOutcomeOf(h *storage.BulkTaskHost) *UpgradeOutcome {
	var out UpgradeOutcome
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &out) != nil {
		return nil
	}
	return &out
}

// upgradeItemState is the state of h in the words of the upgrade routes.
func upgradeItemState(h *storage.BulkTaskHost) string {
	switch {
	case h.State == storage.BulkQueued:
		return UpgradeItemQueued
	case h.State == storage.BulkRunning:
		return UpgradeItemRunning
	case h.State == storage.BulkSucceeded:
		return UpgradeItemExited
	case h.State == storage.BulkOffline:
		return UpgradeItemSkippedOffline
	case h.State == storage.BulkFailed && h.Code == storage.BulkCodeBusy:
		return UpgradeItemSkippedBusy
	case h.State == storage.BulkFailed:
		return UpgradeItemFailed
	case h.State == storage.BulkUnknown && h.Code == bulkCodeNoReply:
		return UpgradeItemInProgress
	}
	return UpgradeItemError
}

// ---- the upgrade manager ---------------------------------------------

// DefaultUpgradeConcurrency bounds parallel upgrades per batch. Each
// one downloads a full agent binary from the distributor; a handful at
// a time keeps the artifact store and the operator's uplink from being
// flooded by a large fleet.
const DefaultUpgradeConcurrency = 4

// upgradeStreamTimeout caps how long an upgrade waits for the agent to
// reach a terminal phase. Generous enough that even a 100 MB binary on
// a 10 Mbit link finishes inside the window (~80s), with margin for
// slow disks and the post-rename flush. Beyond this, the agent's flow
// keeps running but the caller gets "in progress".
const upgradeStreamTimeout = 5 * time.Minute

// latestVersionTTL is how long the upgrade summary reuses the agent
// version read from the release manifest. The summary is polled
// by every open Fleet page; a manifest read can be an object-store or
// network round trip. A newly published release shows within this.
const latestVersionTTL = 30 * time.Second

// upgradeSaveInterval throttles the progress stored of one agent; a new
// phase is always stored.
const upgradeSaveInterval = time.Second

// errUpgradeOffline: the agent has no live link; nothing is audited.
var errUpgradeOffline = errors.New("agent not connected")

// AgentRelease is the agent build an upgrade installs.
type AgentRelease struct {
	Version string
	// Platforms are the "os/arch" pairs it exists for, nil if unknown.
	Platforms []string
}

// runsOn reports whether there is an agent for h's platform. What is not
// known does not rule it out.
func (r AgentRelease) runsOn(h *storage.Host) bool {
	return r.Platforms == nil || h.OS == "" || h.Arch == "" || slices.Contains(r.Platforms, h.OS+"/"+h.Arch)
}

// AgentUpgrades runs agent upgrades.
//
// The exported fields are the knobs tests turn.
type AgentUpgrades struct {
	db    *storage.DB
	links *core.AgentLinkService

	// Latest returns the agent build the distributor currently serves, the
	// zero value when none is published or no distributor is set up.
	Latest func(ctx context.Context) AgentRelease
	// MaxConcurrency caps how many upgrades of one batch run at once.
	MaxConcurrency int
	// Record writes one activity row.
	Record func(activity.Input)

	cache *versionCache
}

// NewAgentUpgrades binds the upgrade manager to the database and the
// live link registry. The current agent build comes from the active
// channel manifest of dist, the same source as GET
// /api/v1/install/platforms, which the host page compares build_version
// against. dist may be nil: then no build is known.
func NewAgentUpgrades(db *storage.DB, links *core.AgentLinkService, dist *core.Distributor) *AgentUpgrades {
	return &AgentUpgrades{
		db:             db,
		links:          links,
		Latest:         func(ctx context.Context) AgentRelease { return distributorAgent(ctx, dist) },
		MaxConcurrency: DefaultUpgradeConcurrency,
		Record:         activity.Record,
		cache:          newVersionCache(latestVersionTTL),
	}
}

// ResetVersionCache forgets the cached agent version.
func (u *AgentUpgrades) ResetVersionCache() {
	u.cache = newVersionCache(latestVersionTTL)
}

// distributorAgent reads what the active channel's manifest pins. Same
// source as GET /api/v1/install/platforms, which
// the host page compares build_version against.
func distributorAgent(ctx context.Context, dist *core.Distributor) AgentRelease {
	live := dist.LivePlatforms(ctx)
	out := AgentRelease{Version: live.Version}
	if live.Limited != "" {
		return out // the other platforms could not be read
	}
	for _, a := range live.Artifacts {
		out.Platforms = append(out.Platforms, a.OS+"/"+a.Arch)
	}
	return out
}

func (u *AgentUpgrades) online(agentID string) bool {
	if u.links == nil {
		return false
	}
	_, ok := u.links.Get(agentID)
	return ok
}

// recorder writes activity rows on behalf of caller, adding extra to
// each row's meta.
func (u *AgentUpgrades) recorder(caller *Caller, extra map[string]string) func(activity.Input) {
	return func(in activity.Input) {
		setActor(&in, caller)
		if m, ok := in.Meta.(map[string]string); ok {
			maps.Copy(m, extra)
		}
		u.Record(in)
	}
}

// bulkKind is agent upgrades as bulk tasks.
func (u *AgentUpgrades) bulkKind() bulkKind {
	return bulkKind{
		action: authz.HostsUpgrade, category: storage.CategoryAdmin, act: ActUpgradeAgent,
		prepare: func(_ context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
			var target UpgradeTarget
			if err := json.Unmarshal([]byte(t.Request), &target); err != nil {
				return nil, errors.New("bad upgrade request")
			}
			by := taskCreator(t)
			record := u.recorder(by, map[string]string{"batch_id": t.ID})
			return &bulkWork{
				timeout: upgradeStreamTimeout,
				run: func(ctx context.Context, h *storage.Host, _ authz.HostUser, progress func(string)) bulkOutcome {
					out, err := u.run(ctx, t.ProjectID, h.AgentID, target, by, record, saveUpgradeProgress(progress))
					return out.bulkOutcome(err)
				},
			}, nil
		},
	}
}

// saveUpgradeProgress passes the frames of one upgrade on to save.
func saveUpgradeProgress(save func(string)) func(*v2pb.UpgradeProgress) {
	var (
		saved time.Time
		phase v2pb.UpgradeProgress_Phase
	)
	return func(p *v2pb.UpgradeProgress) {
		if upgradeTerminal(p.GetPhase()) || (p.GetPhase() == phase && time.Since(saved) < upgradeSaveInterval) {
			return // the outcome is stored next, or this one with a later frame
		}
		saved, phase = time.Now(), p.GetPhase()
		save(outcomeSoFar(p).json())
	}
}

// outcomeSoFar is p as an outcome that is not known yet.
func outcomeSoFar(p *v2pb.UpgradeProgress) UpgradeOutcome {
	return UpgradeOutcome{
		Status: "in_progress", Phase: p.GetPhase().String(), ResolvedVer: p.GetResolvedVersion(),
		BytesDone: p.GetBytesDone(), BytesTotal: p.GetBytesTotal(),
		ErrorCode: p.GetErrorCode(), ErrorMessage: p.GetErrorMessage(),
	}
}

func (o UpgradeOutcome) json() string {
	raw, _ := json.Marshal(o) // strings and numbers always marshal
	return string(raw)
}

// bulkOutcome is an upgrade's outcome in a bulk task. An agent that
// installed the build exits, which is success; one whose stream ended
// before it said so may still finish, which is unknown.
func (o UpgradeOutcome) bulkOutcome(err error) bulkOutcome {
	out := bulkOutcome{result: o.json()}
	var unsent *link.NotSentError
	switch {
	case errors.Is(err, errUpgradeOffline):
		// Dropped off between the request and its turn.
		return bulkOutcome{state: storage.BulkOffline, err: "agent not connected"}
	case errors.As(err, &unsent):
		out.state, out.code, out.err = storage.BulkFailed, bulkCodeNotSent, err.Error()
	case err != nil:
		out.state, out.code, out.err = storage.BulkUnknown, bulkCodeNoReply, err.Error()
	case o.Status == "exited":
		out.state = storage.BulkSucceeded
	case o.Status == "failed":
		out.state, out.code, out.err = storage.BulkFailed, bulkCodeAgentError, o.ErrorMessage
	default:
		out.state, out.code = storage.BulkUnknown, bulkCodeNoReply
		out.err = "the agent did not say how the upgrade ended; it may still finish"
	}
	return out
}

// run upgrades one agent, for upgrade_agent and the bulk tasks. It reads the
// progress up to a last phase or upgradeStreamTimeout and audits
// agent.upgrade.start and .end. onFrame, if set, gets every frame. The error
// is errUpgradeOffline without a live link (nothing is audited), or that of
// opening the stream; else see the outcome's Status: exited, failed,
// in_progress or unknown.
func (u *AgentUpgrades) run(
	ctx context.Context, projectID, agentID string, target UpgradeTarget, caller *Caller,
	record func(activity.Input), onFrame func(*v2pb.UpgradeProgress),
) (UpgradeOutcome, error) {
	if u.links == nil {
		return UpgradeOutcome{}, errUpgradeOffline
	}
	sess, sessionID, ok := u.links.GetWithSessionID(agentID)
	if !ok {
		return UpgradeOutcome{}, errUpgradeOffline
	}
	channel := target.channel()
	metaBytes, err := proto.Marshal(&v2pb.AgentUpgradeRequest{
		TargetVersion: target.TargetVersion,
		Channel:       channel,
		Actor:         "user:" + caller.UserID,
	})
	if err != nil {
		return UpgradeOutcome{Status: "failed"}, &link.NotSentError{Err: fmt.Errorf("marshal upgrade request: %w", err)}
	}

	// Audit the start up-front so a caller who goes away still leaves
	// a forensic trail.
	end := upgradeEnd{record: record, projectID: projectID, agentID: agentID, sessionID: sessionID, startedAt: time.Now().UTC()}
	record(activity.Input{
		ProjectID:   &end.projectID,
		Category:    storage.CategoryAdmin,
		Action:      "agent.upgrade.start",
		TargetType:  "agent",
		TargetID:    agentID,
		TargetLabel: agentID,
		Outcome:     storage.OutcomeSuccess,
		Meta: map[string]string{
			"target_version":  target.TargetVersion,
			"channel":         channel,
			"link_session_id": sessionID,
		},
		At: end.startedAt,
	})

	ctx, cancel := context.WithTimeout(ctx, upgradeStreamTimeout)
	defer cancel()
	stream, err := core.Streams(sess, authz.AsAgent()).OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE, metaBytes, "upgrade-"+agentID+"-"+sessionID)
	if err != nil {
		log.Warn("agent.upgrade: open stream agent=%s err=%v", agentID, err)
		end.write("failed", "stream_open_failed", err.Error())
		return UpgradeOutcome{Status: "failed", ErrorCode: "stream_open_failed", ErrorMessage: err.Error()}, err
	}
	defer func() { _ = stream.Close() }()

	final, drainErr := drainUpgradeProgress(ctx, stream, onFrame)
	return end.finish(final, drainErr), nil
}

// upgradeEnd writes the "agent.upgrade.end" row of one upgrade.
type upgradeEnd struct {
	record                        func(activity.Input)
	projectID, agentID, sessionID string
	startedAt                     time.Time
}

// finish classifies the last frame and records the outcome.
func (e upgradeEnd) finish(final *v2pb.UpgradeProgress, drainErr error) UpgradeOutcome {
	out := outcomeSoFar(final)
	switch {
	case drainErr != nil:
		// Timeout or link drop while still waiting. Most likely the
		// agent is mid-download on a slow link; the upgrade may yet
		// complete. A separate "timeout" outcome tells it apart from a
		// hard fail in the audit log.
		log.Info("agent.upgrade: drain timeout agent=%s err=%v", e.agentID, drainErr)
		e.write("in_progress", "drain_timeout", drainErr.Error())
	case final.GetPhase() == v2pb.UpgradeProgress_PHASE_EXITING:
		out.Status = "exited"
		e.write("exited", "", "")
	case final.GetPhase() == v2pb.UpgradeProgress_PHASE_FAILED:
		out.Status = "failed"
		e.write("failed", final.GetErrorCode(), final.GetErrorMessage())
	default:
		// drainUpgradeProgress returns no error only on a terminal
		// phase; surface an unknown one instead of succeeding.
		out.Status = "unknown"
		log.Warn("agent.upgrade: unexpected non-terminal phase agent=%s phase=%v", e.agentID, final.GetPhase())
	}
	return out
}

// write records the "agent.upgrade.end" row. Every exit path (exited,
// failed, drain_timeout, stream_open_failed) emits the same shape,
// which the UI's history tab groups on.
func (e upgradeEnd) write(status, errCode, errMsg string) {
	now := time.Now().UTC()
	outcome := storage.OutcomeSuccess
	if status != "exited" {
		outcome = storage.OutcomeError
	}
	meta := map[string]string{
		"status":          status,
		"link_session_id": e.sessionID,
		"duration_ms":     fmt.Sprintf("%d", now.Sub(e.startedAt).Milliseconds()),
	}
	if errCode != "" {
		meta["error_code"] = errCode
	}
	if errMsg != "" {
		meta["error_message"] = errMsg
	}
	pid := e.projectID
	e.record(activity.Input{
		ProjectID:   &pid,
		Category:    storage.CategoryAdmin,
		Action:      "agent.upgrade.end",
		TargetType:  "agent",
		TargetID:    e.agentID,
		TargetLabel: e.agentID,
		Outcome:     outcome,
		Meta:        meta,
		At:          now,
	})
}

// drainUpgradeProgress reads UpgradeProgress frames until the agent
// reports a terminal phase or the context expires. Returns the most
// recent frame seen plus any drain error (typically a deadline).
func drainUpgradeProgress(ctx context.Context, stream io.ReadWriteCloser, onFrame func(*v2pb.UpgradeProgress)) (*v2pb.UpgradeProgress, error) {
	// A read does not look at ctx: closing the stream ends it.
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	last := &v2pb.UpgradeProgress{}
	for {
		var p v2pb.UpgradeProgress
		if err := link.ReadFrame(stream, &p); err != nil {
			// A read error after a terminal frame is a clean close;
			// before one (link drop, EOF) it is a drain error.
			if upgradeTerminal(last.GetPhase()) {
				return last, nil
			}
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return last, err
		}
		last = proto.Clone(&p).(*v2pb.UpgradeProgress)
		if onFrame != nil {
			onFrame(last)
		}
		log.L.Debug("agent.upgrade.progress",
			"phase", p.GetPhase().String(),
			"bytes_done", p.GetBytesDone(),
			"bytes_total", p.GetBytesTotal(),
			"resolved_version", p.GetResolvedVersion(),
		)
		if upgradeTerminal(p.Phase) {
			return last, nil
		}
	}
}

func upgradeTerminal(p v2pb.UpgradeProgress_Phase) bool {
	return p == v2pb.UpgradeProgress_PHASE_EXITING || p == v2pb.UpgradeProgress_PHASE_FAILED
}

// ---- version cache --------------------------------------------------------

// versionCache remembers one release for ttl. Concurrent callers on a
// miss wait for a single fetch instead of each reading the manifest.
type versionCache struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	value   AgentRelease
	fetched time.Time
	valid   bool
}

func newVersionCache(ttl time.Duration) *versionCache {
	return &versionCache{ttl: ttl, now: time.Now}
}

// get returns the cached value, calling fetch when it is missing or
// older than ttl.
func (c *versionCache) get(ctx context.Context, fetch func(context.Context) AgentRelease) AgentRelease {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.valid && c.now().Sub(c.fetched) < c.ttl {
		return c.value
	}
	c.value, c.fetched, c.valid = fetch(ctx), c.now(), true
	return c.value
}

// ---- versions -----------------------------------------------------------------

// AgentVersionOlder reports whether have trails latest (version.Compare,
// the order in which an agent accepts an upgrade). Either one empty means
// "unknown": not older. A build version that is no version at all counts
// as older than any release.
func AgentVersionOlder(have, latest string) bool {
	if have == "" || version.Canonical(latest) == "" {
		return false
	}
	return version.Compare(have, latest) < 0
}
