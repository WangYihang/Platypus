package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Agent self-upgrade (#408): one agent, or a batch of them run in the
// background. Whether the caller may upgrade a project's agents is
// authz's (hosts:upgrade); the batch bookkeeping (concurrency, busy
// agents, retention, the shared copy for other replicas) is here.

// UpgradeTarget is the build an upgrade installs. Both fields are
// optional: "" means the channel head / "stable".
type UpgradeTarget struct {
	TargetVersion string `json:"target_version"`
	Channel       string `json:"channel"`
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
	Status       string `json:"status"` // "exited" | "failed" | "in_progress" | "unknown"
	Phase        string `json:"phase"`  // last phase observed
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
	AgentIDs []string `json:"agent_ids"`
	// AllAffected upgrades every host the summary lists.
	AllAffected bool `json:"all_affected"`
	// TargetVersion / Channel as for one agent.
	TargetVersion string `json:"target_version"`
	Channel       string `json:"channel"`
	// MaxConcurrency lowers the server's cap; 0 keeps it.
	MaxConcurrency int `json:"max_concurrency"`
	// Selector is how the caller chose the agents, such as
	// "tag:env=prod"; recorded in the activity log only.
	Selector string `json:"selector,omitempty"`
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
	// AffectedHosts = hosts listed below: held back or outdated.
	AffectedHosts       int `json:"affected_hosts"`
	OnlineAffectedHosts int `json:"online_affected_hosts"`
	HeldBackHosts       int `json:"held_back_hosts"`
	OutdatedHosts       int `json:"outdated_hosts"`
	// HeldBackPluginCount is the number of distinct plugins held back
	// on at least one host for want of an agent upgrade.
	HeldBackPluginCount int                  `json:"held_back_plugin_count"`
	HeldBackPlugins     []HeldBackPlugin     `json:"held_back_plugins"`
	Hosts               []UpgradeSummaryHost `json:"hosts"`
}

// HeldBackPlugin is one (plugin, version) held back on Hosts hosts.
type HeldBackPlugin struct {
	PluginID string   `json:"plugin_id"`
	Version  string   `json:"version"`
	Hosts    int      `json:"hosts"`
	Reasons  []string `json:"reasons"`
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
// from a host (#406).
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
	UpgradeItemError          = "error"        // unexpected outcome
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
		Name: "upgrade_agent", Action: authz.HostsUpgrade, SideEffect: Destructive,
		// The flow writes its own start and end rows; the operation's
		// row records only what stopped it before or at the start.
		Audit: &AuditSpec{Category: storage.CategoryAdmin, Action: "agent.upgrade", FailuresOnly: true},
	}, s.upgradeAgent)
	s.UpgradeSummary = define(s, Spec{Name: "upgrade_summary", Action: authz.HostsRead}, s.upgradeSummary)
	s.StartUpgradeBatch = define(s, Spec{
		Name: "start_upgrade_batch", Action: authz.HostsUpgrade, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAdmin, Action: "agent.upgrade.bulk", Target: TargetProject},
	}, s.startUpgradeBatch)
	s.GetUpgradeBatch = define(s, Spec{Name: "get_upgrade_batch", Action: authz.HostsUpgrade}, s.getUpgradeBatch)
}

func (s *Service) upgradeAgent(_ context.Context, c *Call, req *UpgradeAgentRequest) (*UpgradeOutcome, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	out, err := s.upg.run(c.Resource.ProjectID, agentID, req.UpgradeTarget, c.Caller, s.upg.recorder(c.Caller, nil), nil)
	switch {
	case errors.Is(err, errUpgradeOffline):
		return nil, Errorf(KindOffline, "agent not connected")
	case err != nil:
		return nil, &Error{Kind: KindUpstream, Msg: "open upgrade stream: " + err.Error(), Err: err}
	}
	return &out, nil
}

func (s *Service) upgradeSummary(ctx context.Context, _ *Call, req *ProjectRequest) (*UpgradeSummary, error) {
	out, err := s.upg.summary(ctx, req.Project, s.upg.cache.get(ctx, s.upg.LatestVersion))
	if err != nil {
		log.Warn("agent upgrades: summary for %s: %v", req.Project, err)
		return nil, &Error{Kind: KindInternal, Msg: "build upgrade summary", Err: err}
	}
	return &out, nil
}

func (s *Service) getUpgradeBatch(ctx context.Context, _ *Call, req *GetUpgradeBatchRequest) (*UpgradeBatch, error) {
	b, ok := s.upg.batch(ctx, req.BatchID)
	if !ok || b.ProjectID != req.Project {
		return nil, Errorf(KindNotFound, "batch not found")
	}
	return &b, nil
}

func (s *Service) startUpgradeBatch(ctx context.Context, c *Call, req *StartUpgradeBatchRequest) (*UpgradeBatch, error) {
	agentIDs, err := s.upgradeBatchAgents(ctx, req)
	if err != nil {
		return nil, err
	}
	u := s.upg
	limit := u.MaxConcurrency
	if req.MaxConcurrency > 0 && req.MaxConcurrency < limit {
		limit = req.MaxConcurrency
	}
	target := UpgradeTarget{TargetVersion: req.TargetVersion, Channel: req.Channel}
	b := u.newBatch(ctx, req.Project, target, limit, agentIDs)
	queued, skippedOffline, snapshot := u.admit(ctx, b)

	c.setMeta("batch_id", b.json.ID)
	c.setMeta("requested", strconv.Itoa(len(agentIDs)))
	c.setMeta("queued", strconv.Itoa(len(queued)))
	c.setMeta("skipped_offline", strconv.Itoa(skippedOffline))
	c.setMeta("target_version", req.TargetVersion)
	c.setMeta("channel", target.channel())
	c.setMeta("max_concurrency", strconv.Itoa(limit))
	c.setMeta("all_affected", strconv.FormatBool(req.AllAffected))
	setSelectorMeta(c, req.Selector)

	if len(queued) > 0 {
		record := u.recorder(c.Caller, map[string]string{"batch_id": b.json.ID})
		go u.runBatch(b, queued, limit, target, c.Caller, record)
	}
	return &snapshot, nil
}

// upgradeBatchAgents is the batch's agents, deduplicated in order:
// the listed ones, or every host the summary lists. Either way a batch
// holds at most MaxBulkAgents agents.
func (s *Service) upgradeBatchAgents(ctx context.Context, req *StartUpgradeBatchRequest) ([]string, error) {
	if !req.AllAffected {
		if len(req.AgentIDs) == 0 {
			return nil, Errorf(KindInvalidArgument, "agent_ids must be non-empty, or set all_affected")
		}
		ids := dedupe(req.AgentIDs)
		if len(ids) > MaxBulkAgents {
			return nil, tooManyAgents(len(ids))
		}
		return ids, nil
	}
	sum, err := s.upg.summary(ctx, req.Project, s.upg.LatestVersion(ctx))
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "build upgrade summary", Err: err}
	}
	ids := make([]string, 0, len(sum.Hosts))
	for _, row := range sum.Hosts {
		ids = append(ids, row.AgentID)
	}
	ids = dedupe(ids)
	if len(ids) > MaxBulkAgents {
		return nil, tooManyAgents(len(ids))
	}
	return ids, nil
}

// dedupe drops empty and repeated ids, keeping the first occurrence.
func dedupe(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := []string{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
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
// version read from the release manifest (#435). The summary is polled
// by every open Fleet page; a manifest read can be an object-store or
// network round trip. A newly published release shows within this.
const latestVersionTTL = 30 * time.Second

// sharedSaveInterval throttles progress writes of one batch; state
// changes of an item (start, finish) and the batch's end always write.
const sharedSaveInterval = time.Second

// errUpgradeOffline: the agent has no live link; nothing is audited.
var errUpgradeOffline = errors.New("agent not connected")

// AgentUpgrades runs agent upgrades and keeps the bulk batches. Batches
// live in memory (the activity log is the durable record); with
// WithSharedBatches they are mirrored into the database so every
// replica answers for them (#425).
//
// The exported fields are the knobs tests turn.
type AgentUpgrades struct {
	db    *storage.DB
	links *core.AgentLinkService

	// LatestVersion returns the agent build the distributor currently
	// serves, "" when none is published or no distributor is set up.
	LatestVersion func(ctx context.Context) string
	// MaxConcurrency caps how many upgrades of one batch run at once.
	MaxConcurrency int
	// Record writes one activity row.
	Record func(activity.Input)
	// Retention is how long a finished batch stays pollable.
	Retention time.Duration
	Now       func() time.Time

	cache *versionCache

	mu      sync.Mutex
	batches map[string]*upgradeBatch
	// busy maps agent_id → batch id of the upgrade running or queued
	// for it, so two batches never upgrade one agent at once.
	busy map[string]string

	shared    *storage.UpgradeBatchesRepo
	replicaID string
}

// upgradeBatch is the in-memory state of one batch, guarded by mu.
type upgradeBatch struct {
	json UpgradeBatch
	// savedAt is when the shared copy was last written (#425).
	savedAt time.Time
}

// NewAgentUpgrades binds the upgrade manager to the database and the
// live link registry. The current agent build comes from the
// distributor's active channel manifest.
func NewAgentUpgrades(db *storage.DB, links *core.AgentLinkService) *AgentUpgrades {
	return &AgentUpgrades{
		db:             db,
		links:          links,
		LatestVersion:  distributorAgentVersion,
		MaxConcurrency: DefaultUpgradeConcurrency,
		Record:         activity.Record,
		Retention:      time.Hour,
		Now:            time.Now,
		cache:          newVersionCache(latestVersionTTL),
		batches:        map[string]*upgradeBatch{},
		busy:           map[string]string{},
	}
}

// WithSharedBatches mirrors batches into the database for the other
// replicas (#425): any replica answers for a batch, a batch on another
// replica counts for busy, and the leader closes the batches of a
// replica that died. replicaID owns the batches this replica runs.
func (u *AgentUpgrades) WithSharedBatches(db *storage.DB, replicaID string) *AgentUpgrades {
	u.shared, u.replicaID = db.UpgradeBatches(), replicaID
	return u
}

// ResetVersionCache forgets the cached agent version.
func (u *AgentUpgrades) ResetVersionCache() {
	u.cache = newVersionCache(latestVersionTTL)
}

// distributorAgentVersion reads the version the active channel's
// manifest pins. Same source as GET /api/v1/install/platforms, which
// the host page compares build_version against.
func distributorAgentVersion(ctx context.Context) string {
	if core.Ctx == nil {
		return ""
	}
	d, ok := core.Ctx.Distributor.(*core.Distributor)
	if !ok || d == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, version, _ := d.LivePlatforms(ctx)
	return version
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
			for k, v := range extra {
				m[k] = v
			}
		}
		u.Record(in)
	}
}

// run is the one upgrade flow shared by upgrade_agent and the batch
// runner. It audits "agent.upgrade.start", opens a
// STREAM_TYPE_AGENT_UPGRADE stream on the agent's live link, drains
// progress until a terminal phase (or upgradeStreamTimeout), and audits
// "agent.upgrade.end". onFrame, when non-nil, sees every progress
// frame. The error is errUpgradeOffline when the agent has no live link
// (nothing is audited), or the stream-open failure (audited as
// failed). Otherwise the outcome's Status is exited | failed |
// in_progress | unknown.
//
// The flow runs on a context detached from any request: the upgrade
// must not abort mid-flight because the caller went away.
func (u *AgentUpgrades) run(
	projectID, agentID string, target UpgradeTarget, caller *Caller,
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
		return UpgradeOutcome{}, fmt.Errorf("marshal upgrade request: %w", err)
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

	ctx, cancel := context.WithTimeout(context.Background(), upgradeStreamTimeout)
	defer cancel()
	stream, err := sess.Open(v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE, metaBytes, "upgrade-"+agentID+"-"+sessionID)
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
	out := UpgradeOutcome{
		Phase:        final.GetPhase().String(),
		ResolvedVer:  final.GetResolvedVersion(),
		BytesDone:    final.GetBytesDone(),
		BytesTotal:   final.GetBytesTotal(),
		ErrorCode:    final.GetErrorCode(),
		ErrorMessage: final.GetErrorMessage(),
	}
	switch {
	case drainErr != nil:
		// Timeout or link drop while still waiting. Most likely the
		// agent is mid-download on a slow link; the upgrade may yet
		// complete. A separate "timeout" outcome tells it apart from a
		// hard fail in the audit log.
		out.Status = "in_progress"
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
	last := &v2pb.UpgradeProgress{}
	for {
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		default:
		}
		var p v2pb.UpgradeProgress
		if err := link.ReadFrame(stream, &p); err != nil {
			// A read error after a terminal frame is a clean close;
			// before one (link drop, EOF) it is a drain error.
			if upgradeTerminal(last.GetPhase()) {
				return last, nil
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

// ---- batches ------------------------------------------------------------

// newBatch builds a batch of agentIDs, offline agents already skipped.
func (u *AgentUpgrades) newBatch(ctx context.Context, projectID string, target UpgradeTarget, limit int, agentIDs []string) *upgradeBatch {
	b := &upgradeBatch{json: UpgradeBatch{
		ID: uuid.NewString(), ProjectID: projectID, TargetVersion: target.TargetVersion,
		Channel: target.channel(), MaxConcurrency: limit, CreatedAtMs: u.Now().UnixMilli(),
		Items: make([]UpgradeBatchItem, 0, len(agentIDs)),
	}}
	for _, id := range agentIDs {
		item := UpgradeBatchItem{AgentID: id, State: UpgradeItemQueued}
		if host, err := u.db.Hosts().GetByAgentID(ctx, id); err == nil {
			item.HostID, item.Hostname = host.ID, host.Hostname
		}
		if !u.online(id) {
			item.State = UpgradeItemSkippedOffline
			item.ErrorMessage = "agent not connected"
		}
		b.json.Items = append(b.json.Items, item)
	}
	return b
}

// admit marks the batch's agents busy, skipping those another batch is
// upgrading, stores the batch and returns the queued items, the
// number skipped offline and a snapshot.
func (u *AgentUpgrades) admit(ctx context.Context, b *upgradeBatch) ([]int, int, UpgradeBatch) {
	remoteBusy := u.sharedBusy(ctx)
	now := u.Now()
	u.mu.Lock()
	u.pruneLocked(now)
	var queued []int
	skippedOffline := 0
	for i := range b.json.Items {
		it := &b.json.Items[i]
		switch {
		case it.State == UpgradeItemSkippedOffline:
			skippedOffline++
		case u.busy[it.AgentID] != "":
			it.State = UpgradeItemSkippedBusy
			it.ErrorMessage = "already being upgraded by batch " + u.busy[it.AgentID]
		case remoteBusy[it.AgentID] != "":
			it.State = UpgradeItemSkippedBusy
			it.ErrorMessage = "already being upgraded by batch " + remoteBusy[it.AgentID]
		default:
			u.busy[it.AgentID] = b.json.ID
			queued = append(queued, i)
		}
	}
	if len(queued) == 0 {
		b.json.Done = true
		b.json.FinishedAtMs = now.UnixMilli()
	}
	u.batches[b.json.ID] = b
	snapshot := cloneBatch(b.json)
	u.mu.Unlock()
	u.createShared(ctx, snapshot)
	return queued, skippedOffline, snapshot
}

// runBatch upgrades the queued items, at most limit at a time.
func (u *AgentUpgrades) runBatch(
	b *upgradeBatch, queued []int, limit int, target UpgradeTarget,
	caller *Caller, record func(activity.Input),
) {
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for _, i := range queued {
		sem <- struct{}{}
		wg.Add(1)
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			u.runItem(b, i, target, caller, record)
		}(i)
	}
	wg.Wait()
	u.mu.Lock()
	b.json.Done = true
	b.json.FinishedAtMs = u.Now().UnixMilli()
	u.mu.Unlock()
	u.saveShared(b, true)
}

func (u *AgentUpgrades) runItem(b *upgradeBatch, i int, target UpgradeTarget, caller *Caller, record func(activity.Input)) {
	update := func(fn func(it *UpgradeBatchItem)) {
		u.mu.Lock()
		fn(&b.json.Items[i])
		u.mu.Unlock()
		u.saveShared(b, false)
	}
	agentID := b.json.Items[i].AgentID // immutable after creation
	update(func(it *UpgradeBatchItem) {
		it.State = UpgradeItemRunning
		it.StartedAtMs = u.Now().UnixMilli()
	})
	out, err := u.run(b.json.ProjectID, agentID, target, caller, record, func(p *v2pb.UpgradeProgress) {
		update(func(it *UpgradeBatchItem) {
			it.Phase = p.GetPhase().String()
			it.ResolvedVersion = p.GetResolvedVersion()
			it.BytesDone, it.BytesTotal = p.GetBytesDone(), p.GetBytesTotal()
		})
	})
	update(func(it *UpgradeBatchItem) {
		it.FinishedAtMs = u.Now().UnixMilli()
		settleItem(it, out, err)
	})
	u.mu.Lock()
	if u.busy[agentID] == b.json.ID {
		delete(u.busy, agentID)
	}
	u.mu.Unlock()
}

// settleItem records an upgrade's outcome on its batch item.
func settleItem(it *UpgradeBatchItem, out UpgradeOutcome, err error) {
	switch {
	case errors.Is(err, errUpgradeOffline):
		// Dropped off between the request and its turn.
		it.State = UpgradeItemSkippedOffline
		it.ErrorMessage = "agent not connected"
		return
	case err != nil:
		it.State = UpgradeItemFailed
		it.ErrorCode, it.ErrorMessage = out.ErrorCode, out.ErrorMessage
		return
	}
	if out.Phase != "" {
		it.Phase = out.Phase
	}
	if out.ResolvedVer != "" {
		it.ResolvedVersion = out.ResolvedVer
	}
	it.ErrorCode, it.ErrorMessage = out.ErrorCode, out.ErrorMessage
	switch out.Status {
	case "exited":
		it.State = UpgradeItemExited
	case "failed":
		it.State = UpgradeItemFailed
	case "in_progress":
		it.State = UpgradeItemInProgress
	default:
		it.State = UpgradeItemError
	}
}

// batch returns a snapshot of batch id, from memory or the shared copy.
func (u *AgentUpgrades) batch(ctx context.Context, id string) (UpgradeBatch, bool) {
	u.mu.Lock()
	b, ok := u.batches[id]
	var snapshot UpgradeBatch
	if ok {
		snapshot = cloneBatch(b.json)
	}
	u.mu.Unlock()
	if ok {
		return snapshot, true
	}
	return u.loadShared(ctx, id)
}

// pruneLocked drops batches finished longer than Retention ago.
func (u *AgentUpgrades) pruneLocked(now time.Time) {
	cutoff := now.Add(-u.Retention).UnixMilli()
	for id, b := range u.batches {
		if b.json.Done && b.json.FinishedAtMs < cutoff {
			delete(u.batches, id)
		}
	}
}

func cloneBatch(b UpgradeBatch) UpgradeBatch {
	b.Items = append([]UpgradeBatchItem{}, b.Items...)
	return b
}

// ---- version cache --------------------------------------------------------

// versionCache remembers one string for ttl. Concurrent callers on a
// miss wait for a single fetch instead of each reading the manifest.
type versionCache struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	value   string
	fetched time.Time
	valid   bool
}

func newVersionCache(ttl time.Duration) *versionCache {
	return &versionCache{ttl: ttl, now: time.Now}
}

// get returns the cached value, calling fetch when it is missing or
// older than ttl.
func (c *versionCache) get(ctx context.Context, fetch func(context.Context) string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.valid && c.now().Sub(c.fetched) < c.ttl {
		return c.value
	}
	c.value, c.fetched, c.valid = fetch(ctx), c.now(), true
	return c.value
}

// ---- versions -----------------------------------------------------------------

// AgentVersionOlder reports whether have trails latest. Either one
// empty means "unknown": not older. Both MAJOR.MINOR.PATCH (with an
// optional "v" prefix and pre-release / build suffix) compare
// numerically, a pre-release sorting before its release. A build
// version that is not semver (a dev build) differs from any release
// and is treated as older, matching the host page's "outdated" pill.
func AgentVersionOlder(have, latest string) bool {
	if have == "" || latest == "" || have == latest {
		return false
	}
	lv, lpre, lok := parseAgentVersion(latest)
	if !lok {
		return false
	}
	hv, hpre, hok := parseAgentVersion(have)
	if !hok {
		return true
	}
	for i := range hv {
		if hv[i] != lv[i] {
			return hv[i] < lv[i]
		}
	}
	return hpre && !lpre
}

func parseAgentVersion(v string) (nums [3]int, prerelease, ok bool) {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v, prerelease = v[:i], true
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nums, false, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nums, false, false
		}
		nums[i] = n
	}
	return nums, prerelease, true
}
