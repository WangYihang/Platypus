package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// FleetUpgradesHandler is the project-level view of "agents too old
// for the current plugins" (#408) and the bulk agent upgrade that
// fixes it.
//
// The summary aggregates plugin_install_blocks (versions the reconcile
// holds back, #406) with each host's build version against the
// distributor's current agent build. The bulk upgrade runs the same
// flow as the single-host endpoint (runAgentUpgrade) on many agents,
// a bounded number at a time, in the background; the operator polls
// the batch for per-host progress. After an agent upgrades it
// reconnects, re-advertises on its SysInfo hello, and the reconcile
// installs the held-back versions and clears the blocks, so the
// summary empties without further action.
type FleetUpgradesHandler struct {
	db  *storage.DB
	svc *core.AgentLinkService

	// latestVersion returns the agent build the distributor currently
	// serves, "" when none is published or no distributor is set up.
	latestVersion func(ctx context.Context) string
	// versionCache keeps latestVersion's answer for the polled summary
	// (#435); starting an upgrade still reads it fresh.
	versionCache *versionCache
	// maxConcurrency caps how many upgrades of one batch run at once.
	maxConcurrency int
	// record writes one activity row; activity.Record unless a test
	// swaps it.
	record func(activity.Input)
	// retention is how long a finished batch stays pollable.
	retention time.Duration
	now       func() time.Time

	mu      sync.Mutex
	batches map[string]*upgradeBatch
	// busy maps agent_id → batch id of the upgrade running or queued
	// for it, so two batches never upgrade one agent at once.
	busy map[string]string

	// shared, when set (multi-replica, #425), mirrors every batch into
	// agent_upgrade_batches: any replica answers GET for it, a batch on
	// another replica counts for busy, and the leader closes the
	// batches of a replica that died. replicaID owns the batches this
	// replica runs.
	shared    *storage.UpgradeBatchesRepo
	replicaID string
}

// WithSharedBatches mirrors batches into the database for the other
// replicas (#425).
func (h *FleetUpgradesHandler) WithSharedBatches(db *storage.DB, replicaID string) *FleetUpgradesHandler {
	h.shared, h.replicaID = db.UpgradeBatches(), replicaID
	return h
}

// defaultBulkUpgradeConcurrency bounds parallel upgrades per batch.
// Each one downloads a full agent binary from the distributor; a
// handful at a time keeps the artifact store and the operator's
// uplink from being flooded by a large fleet.
const defaultBulkUpgradeConcurrency = 4

// NewFleetUpgradesHandler binds the handler to the database and the
// live link registry. The current agent build comes from the
// distributor's active channel manifest.
func NewFleetUpgradesHandler(db *storage.DB, svc *core.AgentLinkService) *FleetUpgradesHandler {
	return &FleetUpgradesHandler{
		db:             db,
		svc:            svc,
		latestVersion:  distributorAgentVersion,
		versionCache:   newVersionCache(latestVersionTTL),
		maxConcurrency: defaultBulkUpgradeConcurrency,
		record:         activity.Record,
		retention:      time.Hour,
		now:            time.Now,
		batches:        map[string]*upgradeBatch{},
		busy:           map[string]string{},
	}
}

// distributorAgentVersion reads the version the active channel's
// manifest pins. Same source as GET /api/v1/install/platforms, which
// the host page compares build_version against.
func distributorAgentVersion(ctx context.Context) string {
	d, ok := core.Ctx.Distributor.(*core.Distributor)
	if !ok || d == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, version, _ := d.LivePlatforms(ctx)
	return version
}

// ---- summary ------------------------------------------------------

type fleetUpgradeSummaryJSON struct {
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
	HeldBackPluginCount int                    `json:"held_back_plugin_count"`
	HeldBackPlugins     []heldBackPluginJSON   `json:"held_back_plugins"`
	Hosts               []fleetUpgradeHostJSON `json:"hosts"`
}

// heldBackPluginJSON is one (plugin, version) held back on Hosts hosts.
type heldBackPluginJSON struct {
	PluginID string   `json:"plugin_id"`
	Version  string   `json:"version"`
	Hosts    int      `json:"hosts"`
	Reasons  []string `json:"reasons"`
}

type fleetUpgradeHostJSON struct {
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
	HeldBack bool                     `json:"held_back"`
	Blocks   []pluginInstallBlockJSON `json:"blocks"`
}

// Summary handles GET /api/v1/projects/:pid/agent_upgrades/summary.
//
// @Summary     Hosts that need an agent upgrade
// @Description Aggregates the plugin versions held back from each host because its agent
// @Description is too old (#406) and the hosts whose agent build trails the distributor's
// @Description current build. Lists only affected hosts.
// @Tags        agents
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} fleetUpgradeSummaryJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agent_upgrades/summary [get]
func (h *FleetUpgradesHandler) Summary(c *gin.Context) {
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database not configured"})
		return
	}
	ctx := c.Request.Context()
	out, err := h.summary(ctx, c.Param("pid"), h.versionCache.get(ctx, h.latestVersion))
	if err != nil {
		log.Warn("agent upgrades: summary for %s: %v", c.Param("pid"), err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build upgrade summary"})
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *FleetUpgradesHandler) summary(ctx context.Context, projectID, latest string) (fleetUpgradeSummaryJSON, error) {
	out := fleetUpgradeSummaryJSON{
		LatestAgentVersion: latest,
		HeldBackPlugins:    []heldBackPluginJSON{},
		Hosts:              []fleetUpgradeHostJSON{},
	}
	hosts, err := h.db.Hosts().ListByProject(ctx, projectID)
	if err != nil {
		return out, err
	}
	blocks, err := h.db.PluginInstallBlocks().ListByProject(ctx, projectID)
	if err != nil {
		return out, err
	}
	byAgent := map[string][]storage.PluginInstallBlock{}
	for _, b := range blocks {
		byAgent[b.AgentID] = append(byAgent[b.AgentID], b)
	}

	type pluginKey struct{ id, version string }
	plugins := map[pluginKey]*heldBackPluginJSON{}
	pluginIDs := map[string]bool{}
	for _, host := range hosts {
		if host.AgentID == "" {
			continue
		}
		row := fleetUpgradeHostJSON{
			HostID:       host.ID,
			AgentID:      host.AgentID,
			Hostname:     host.Hostname,
			Online:       h.online(host.AgentID),
			BuildVersion: host.BuildVersion,
			LegacyAgent:  host.AgentSupport == nil,
			Outdated:     agentVersionOlder(host.BuildVersion, latest),
			Blocks:       []pluginInstallBlockJSON{},
		}
		for _, b := range byAgent[host.AgentID] {
			row.Blocks = append(row.Blocks, pluginInstallBlockJSON{
				PluginID: b.PluginID, Version: b.Version, Reason: b.Reason, Missing: nonNil(b.Missing),
				Source: b.Source, CreatedAtMs: b.CreatedAt, UpdatedAtMs: b.UpdatedAt,
			})
			// An "unsupported plugin" block is not fixed by an agent
			// upgrade; it shows on the host but does not count.
			if !strings.HasPrefix(b.Reason, plugincompat.NeedsUpgradePrefix) {
				continue
			}
			row.HeldBack = true
			pluginIDs[b.PluginID] = true
			k := pluginKey{b.PluginID, b.Version}
			p := plugins[k]
			if p == nil {
				p = &heldBackPluginJSON{PluginID: b.PluginID, Version: b.Version, Reasons: []string{}}
				plugins[k] = p
			}
			p.Hosts++
			if !containsString(p.Reasons, b.Reason) {
				p.Reasons = append(p.Reasons, b.Reason)
			}
		}
		if !row.HeldBack && !row.Outdated {
			continue
		}
		out.AffectedHosts++
		if row.Online {
			out.OnlineAffectedHosts++
		}
		if row.HeldBack {
			out.HeldBackHosts++
		}
		if row.Outdated {
			out.OutdatedHosts++
		}
		out.Hosts = append(out.Hosts, row)
	}
	for _, p := range plugins {
		out.HeldBackPlugins = append(out.HeldBackPlugins, *p)
	}
	sort.Slice(out.HeldBackPlugins, func(i, j int) bool {
		a, b := out.HeldBackPlugins[i], out.HeldBackPlugins[j]
		if a.PluginID != b.PluginID {
			return a.PluginID < b.PluginID
		}
		return a.Version < b.Version
	})
	out.HeldBackPluginCount = len(pluginIDs)
	return out, nil
}

func (h *FleetUpgradesHandler) online(agentID string) bool {
	if h.svc == nil {
		return false
	}
	_, ok := h.svc.Get(agentID)
	return ok
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// agentVersionOlder reports whether have trails latest. Either one
// empty means "unknown": not older. Both MAJOR.MINOR.PATCH (with an
// optional "v" prefix and pre-release / build suffix) compare
// numerically, a pre-release sorting before its release. A build
// version that is not semver (a dev build) differs from any release
// and is treated as older, matching the host page's "outdated" pill.
func agentVersionOlder(have, latest string) bool {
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

// ---- bulk upgrade -------------------------------------------------

type bulkUpgradeRequest struct {
	// AgentIDs to upgrade. Ignored when AllAffected is set.
	AgentIDs []string `json:"agent_ids"`
	// AllAffected upgrades every host the summary lists.
	AllAffected bool `json:"all_affected"`
	// TargetVersion / Channel as in the single-host endpoint: ""
	// means the channel head / "stable".
	TargetVersion string `json:"target_version"`
	Channel       string `json:"channel"`
	// MaxConcurrency lowers the server's cap; 0 keeps it.
	MaxConcurrency int `json:"max_concurrency"`
}

// Per-host states of a batch item.
const (
	upgradeItemQueued         = "queued"
	upgradeItemRunning        = "running"
	upgradeItemExited         = "exited"      // agent installed the build and is restarting
	upgradeItemFailed         = "failed"      // agent reported a failure, or the stream did not open
	upgradeItemInProgress     = "in_progress" // timed out waiting; may still finish
	upgradeItemSkippedOffline = "skipped_offline"
	upgradeItemSkippedBusy    = "skipped_busy" // another batch is upgrading it
	upgradeItemError          = "error"        // unexpected outcome
)

type upgradeBatchItemJSON struct {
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

type upgradeBatchJSON struct {
	ID             string                 `json:"id"`
	ProjectID      string                 `json:"project_id"`
	TargetVersion  string                 `json:"target_version"`
	Channel        string                 `json:"channel"`
	MaxConcurrency int                    `json:"max_concurrency"`
	CreatedAtMs    int64                  `json:"created_at_ms"`
	FinishedAtMs   int64                  `json:"finished_at_ms,omitempty"`
	Done           bool                   `json:"done"`
	Items          []upgradeBatchItemJSON `json:"items"`
}

// upgradeBatch is the in-memory state of one bulk upgrade. Guarded by
// the handler's mu. Batches are not persisted: the activity log is the
// durable record, a batch is only the live progress view.
type upgradeBatch struct {
	json upgradeBatchJSON
	// savedAt is when the shared copy was last written (#425).
	savedAt time.Time
}

// BulkUpgrade handles POST /api/v1/projects/:pid/agent_upgrades.
//
// @Summary     Upgrade many agents
// @Description Starts the single-host agent upgrade on each listed agent (or every
// @Description affected host), a bounded number at a time. Offline agents are skipped and
// @Description reported. Returns the batch at once (202); poll GET .../agent_upgrades/{batch_id}.
// @Tags        agents
// @Accept      json
// @Produce     json
// @Param       pid  path string             true "Project ID"
// @Param       body body bulkUpgradeRequest true "Agents and target"
// @Success     202 {object} upgradeBatchJSON
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string "agent not in project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agent_upgrades [post]
func (h *FleetUpgradesHandler) BulkUpgrade(rbac *RBAC) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.db == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database not configured"})
			return
		}
		var req bulkUpgradeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
			return
		}
		ctx := c.Request.Context()
		projectID := c.Param("pid")

		agentIDs := req.AgentIDs
		if req.AllAffected {
			sum, err := h.summary(ctx, projectID, h.latestVersion(ctx))
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "build upgrade summary"})
				return
			}
			agentIDs = agentIDs[:0:0]
			for _, row := range sum.Hosts {
				agentIDs = append(agentIDs, row.AgentID)
			}
		} else {
			if len(agentIDs) == 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "agent_ids must be non-empty, or set all_affected"})
				return
			}
			// Cross-project pivot guard, as the other bulk endpoints.
			if !rbac.checkAgentsInProject(c, agentIDs) {
				return
			}
		}
		agentIDs = dedupeAppend(nil, agentIDs)

		limit := h.maxConcurrency
		if req.MaxConcurrency > 0 && req.MaxConcurrency < limit {
			limit = req.MaxConcurrency
		}
		channel := req.Channel
		if channel == "" {
			channel = "stable"
		}
		claims, _ := ClaimsFromContext(c)
		tmpl := ActivityInput{}
		fillFromContext(c, &tmpl)

		batchID := uuid.NewString()
		now := h.now()
		b := &upgradeBatch{json: upgradeBatchJSON{
			ID: batchID, ProjectID: projectID, TargetVersion: req.TargetVersion,
			Channel: channel, MaxConcurrency: limit, CreatedAtMs: now.UnixMilli(),
			Items: make([]upgradeBatchItemJSON, 0, len(agentIDs)),
		}}
		for _, id := range agentIDs {
			item := upgradeBatchItemJSON{AgentID: id, State: upgradeItemQueued}
			if host, err := h.db.Hosts().GetByAgentID(ctx, id); err == nil {
				item.HostID, item.Hostname = host.ID, host.Hostname
			}
			if !h.online(id) {
				item.State = upgradeItemSkippedOffline
				item.ErrorMessage = "agent not connected"
			}
			b.json.Items = append(b.json.Items, item)
		}

		remoteBusy := h.sharedBusy(ctx)
		h.mu.Lock()
		h.pruneLocked(now)
		var queued []int
		skippedOffline := 0
		for i := range b.json.Items {
			it := &b.json.Items[i]
			switch {
			case it.State == upgradeItemSkippedOffline:
				skippedOffline++
			case h.busy[it.AgentID] != "":
				it.State = upgradeItemSkippedBusy
				it.ErrorMessage = "already being upgraded by batch " + h.busy[it.AgentID]
			case remoteBusy[it.AgentID] != "":
				it.State = upgradeItemSkippedBusy
				it.ErrorMessage = "already being upgraded by batch " + remoteBusy[it.AgentID]
			default:
				h.busy[it.AgentID] = batchID
				queued = append(queued, i)
			}
		}
		if len(queued) == 0 {
			b.json.Done = true
			b.json.FinishedAtMs = now.UnixMilli()
		}
		h.batches[batchID] = b
		snapshot := cloneBatch(b.json)
		h.mu.Unlock()
		h.createShared(ctx, snapshot)

		record := func(in ActivityInput) {
			in.ActorType, in.ActorUser, in.ActorTokenID = tmpl.ActorType, tmpl.ActorUser, tmpl.ActorTokenID
			in.ActorIP, in.ActorUA, in.RequestID = tmpl.ActorIP, tmpl.ActorUA, tmpl.RequestID
			if m, ok := in.Meta.(map[string]string); ok {
				m["batch_id"] = batchID
			}
			h.record(in)
		}
		pid := projectID
		record(ActivityInput{
			ProjectID:  &pid,
			Category:   storage.CategoryAdmin,
			Action:     "agent.upgrade.bulk",
			TargetType: "project",
			TargetID:   projectID,
			Outcome:    storage.OutcomeSuccess,
			Meta: map[string]string{
				"requested":       strconv.Itoa(len(agentIDs)),
				"queued":          strconv.Itoa(len(queued)),
				"skipped_offline": strconv.Itoa(skippedOffline),
				"target_version":  req.TargetVersion,
				"channel":         channel,
				"max_concurrency": strconv.Itoa(limit),
				"all_affected":    strconv.FormatBool(req.AllAffected),
			},
			At: now.UTC(),
		})

		if len(queued) > 0 {
			body := upgradeRequest{TargetVersion: req.TargetVersion, Channel: channel}
			go h.runBatch(b, queued, limit, projectID, body, claims.UserID, record)
		}
		c.JSON(http.StatusAccepted, snapshot)
	}
}

// runBatch upgrades the queued items, at most limit at a time.
func (h *FleetUpgradesHandler) runBatch(
	b *upgradeBatch, queued []int, limit int, projectID string,
	body upgradeRequest, actorUserID string, record func(ActivityInput),
) {
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for _, i := range queued {
		sem <- struct{}{}
		wg.Add(1)
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			h.runItem(b, i, projectID, body, actorUserID, record)
		}(i)
	}
	wg.Wait()
	h.mu.Lock()
	b.json.Done = true
	b.json.FinishedAtMs = h.now().UnixMilli()
	h.mu.Unlock()
	h.saveShared(b, true)
}

func (h *FleetUpgradesHandler) runItem(
	b *upgradeBatch, i int, projectID string, body upgradeRequest,
	actorUserID string, record func(ActivityInput),
) {
	update := func(fn func(it *upgradeBatchItemJSON)) {
		h.mu.Lock()
		fn(&b.json.Items[i])
		h.mu.Unlock()
		h.saveShared(b, false)
	}
	agentID := b.json.Items[i].AgentID // immutable after creation
	update(func(it *upgradeBatchItemJSON) {
		it.State = upgradeItemRunning
		it.StartedAtMs = h.now().UnixMilli()
	})
	resp, err := runAgentUpgrade(h.svc, projectID, agentID, body, actorUserID, record,
		func(p *v2pb.UpgradeProgress) {
			update(func(it *upgradeBatchItemJSON) {
				it.Phase = p.GetPhase().String()
				it.ResolvedVersion = p.GetResolvedVersion()
				it.BytesDone, it.BytesTotal = p.GetBytesDone(), p.GetBytesTotal()
			})
		})
	update(func(it *upgradeBatchItemJSON) {
		it.FinishedAtMs = h.now().UnixMilli()
		switch {
		case errors.Is(err, errAgentNotConnected):
			// Dropped off between the request and its turn.
			it.State = upgradeItemSkippedOffline
			it.ErrorMessage = "agent not connected"
			return
		case err != nil:
			it.State = upgradeItemFailed
			it.ErrorCode, it.ErrorMessage = resp.ErrorCode, resp.ErrorMessage
			return
		}
		if resp.Phase != "" {
			it.Phase = resp.Phase
		}
		if resp.ResolvedVer != "" {
			it.ResolvedVersion = resp.ResolvedVer
		}
		it.ErrorCode, it.ErrorMessage = resp.ErrorCode, resp.ErrorMessage
		switch resp.Status {
		case "exited":
			it.State = upgradeItemExited
		case "failed":
			it.State = upgradeItemFailed
		case "in_progress":
			it.State = upgradeItemInProgress
		default:
			it.State = upgradeItemError
		}
	})
	h.mu.Lock()
	if h.busy[agentID] == b.json.ID {
		delete(h.busy, agentID)
	}
	h.mu.Unlock()
}

// GetBatch handles GET /api/v1/projects/:pid/agent_upgrades/:batch_id.
//
// @Summary     Progress of a bulk agent upgrade
// @Tags        agents
// @Produce     json
// @Param       pid      path string true "Project ID"
// @Param       batch_id path string true "Batch ID"
// @Success     200 {object} upgradeBatchJSON
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agent_upgrades/{batch_id} [get]
func (h *FleetUpgradesHandler) GetBatch(c *gin.Context) {
	h.mu.Lock()
	b, ok := h.batches[c.Param("batch_id")]
	var snapshot upgradeBatchJSON
	if ok {
		snapshot = cloneBatch(b.json)
	}
	h.mu.Unlock()
	if !ok {
		snapshot, ok = h.loadShared(c.Request.Context(), c.Param("batch_id"))
	}
	if !ok || snapshot.ProjectID != c.Param("pid") {
		c.JSON(http.StatusNotFound, gin.H{"error": "batch not found"})
		return
	}
	c.JSON(http.StatusOK, snapshot)
}

// pruneLocked drops batches finished longer than retention ago.
func (h *FleetUpgradesHandler) pruneLocked(now time.Time) {
	cutoff := now.Add(-h.retention).UnixMilli()
	for id, b := range h.batches {
		if b.json.Done && b.json.FinishedAtMs < cutoff {
			delete(h.batches, id)
		}
	}
}

// ---- shared batches (#425) ------------------------------------------

// sharedSaveInterval throttles progress writes of one batch; state
// changes of an item (start, finish) and the batch's end always write.
const sharedSaveInterval = time.Second

func batchStatus(b upgradeBatchJSON) string {
	if b.Done {
		return storage.UpgradeBatchDone
	}
	return storage.UpgradeBatchRunning
}

func (h *FleetUpgradesHandler) createShared(ctx context.Context, b upgradeBatchJSON) {
	if h.shared == nil {
		return
	}
	raw, _ := json.Marshal(b)
	now := h.now()
	if err := h.shared.Create(ctx, storage.UpgradeBatch{
		ID: b.ID, ProjectID: b.ProjectID, OwnerReplica: h.replicaID,
		Status: batchStatus(b), State: string(raw), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		log.L.Warn("agent upgrade batch: share", "batch_id", b.ID, "error", err.Error())
	}
}

// saveShared writes b's current state; progress-only updates at most
// once per sharedSaveInterval unless force.
func (h *FleetUpgradesHandler) saveShared(b *upgradeBatch, force bool) {
	if h.shared == nil {
		return
	}
	now := h.now()
	h.mu.Lock()
	if !force && now.Sub(b.savedAt) < sharedSaveInterval {
		h.mu.Unlock()
		return
	}
	b.savedAt = now
	snap := cloneBatch(b.json)
	h.mu.Unlock()
	raw, _ := json.Marshal(snap)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.shared.Update(ctx, snap.ID, batchStatus(snap), string(raw), now); err != nil {
		log.L.Warn("agent upgrade batch: save", "batch_id", snap.ID, "error", err.Error())
	}
}

func (h *FleetUpgradesHandler) loadShared(ctx context.Context, id string) (upgradeBatchJSON, bool) {
	if h.shared == nil {
		return upgradeBatchJSON{}, false
	}
	row, err := h.shared.Get(ctx, id)
	if err != nil {
		return upgradeBatchJSON{}, false
	}
	var b upgradeBatchJSON
	if json.Unmarshal([]byte(row.State), &b) != nil {
		return upgradeBatchJSON{}, false
	}
	return b, true
}

// sharedBusy maps agent_id → batch id for the agents another replica's
// unfinished batch has queued or running.
func (h *FleetUpgradesHandler) sharedBusy(ctx context.Context) map[string]string {
	out := map[string]string{}
	if h.shared == nil {
		return out
	}
	rows, err := h.shared.Unfinished(ctx)
	if err != nil {
		return out
	}
	for _, row := range rows {
		if row.OwnerReplica == h.replicaID {
			continue // this replica's own batches are in h.busy
		}
		var b upgradeBatchJSON
		if json.Unmarshal([]byte(row.State), &b) != nil {
			continue
		}
		for _, it := range b.Items {
			if it.State == upgradeItemQueued || it.State == upgradeItemRunning {
				out[it.AgentID] = b.ID
			}
		}
	}
	return out
}

// CloseOrphanedBatches finishes the unfinished batches of replicas
// without a heartbeat after liveSince: their queued and running items
// become errors (the upgrade may or may not have happened; the host
// page shows the agent's version). The cluster janitor calls it on the
// leader.
func (h *FleetUpgradesHandler) CloseOrphanedBatches(ctx context.Context, liveSince time.Time) (int, error) {
	if h.shared == nil {
		return 0, nil
	}
	rows, err := h.shared.DeadOwned(ctx, liveSince)
	if err != nil {
		return 0, err
	}
	now := h.now()
	closed := 0
	for _, row := range rows {
		var b upgradeBatchJSON
		if json.Unmarshal([]byte(row.State), &b) != nil {
			b = upgradeBatchJSON{ID: row.ID, ProjectID: row.ProjectID}
		}
		for i := range b.Items {
			it := &b.Items[i]
			if it.State == upgradeItemQueued || it.State == upgradeItemRunning {
				it.State = upgradeItemError
				it.ErrorMessage = "server replica stopped during the upgrade"
				it.FinishedAtMs = now.UnixMilli()
			}
		}
		b.Done, b.FinishedAtMs = true, now.UnixMilli()
		raw, _ := json.Marshal(b)
		if err := h.shared.Update(ctx, row.ID, storage.UpgradeBatchDone, string(raw), now); err != nil {
			return closed, err
		}
		closed++
	}
	if err := h.shared.DeleteFinishedBefore(ctx, now.Add(-h.retention)); err != nil {
		return closed, err
	}
	return closed, nil
}

func cloneBatch(b upgradeBatchJSON) upgradeBatchJSON {
	b.Items = append([]upgradeBatchItemJSON{}, b.Items...)
	return b
}

// RegisterV1FleetUpgradeRoutes mounts the project-level upgrade
// endpoints. The summary is readable by any project member, like the
// host list it annotates. Starting and polling a bulk upgrade needs
// the project admin role the single-host upgrade needs; starting one
// also spends the principal's RPC rate-limit budget, like the other
// bulk agent endpoints.
func RegisterV1FleetUpgradeRoutes(engine *gin.Engine, h *FleetUpgradesHandler, rbac *RBAC) {
	viewer := engine.Group("/api/v1/projects/:pid/agent_upgrades")
	viewer.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleViewer))
	viewer.GET("/summary", h.Summary)

	admin := engine.Group("/api/v1/projects/:pid/agent_upgrades")
	admin.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleAdmin))
	admin.POST("", rbac.RequireRPCRateLimit(), h.BulkUpgrade(rbac))
	admin.GET("/:batch_id", h.GetBatch)
}
