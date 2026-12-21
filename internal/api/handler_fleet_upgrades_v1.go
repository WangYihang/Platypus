package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// FleetUpgradesHandler is the project-level view of "agents too old
// for the current plugins" (#408) and the bulk agent upgrade that
// fixes it, over the upgrade operations.
//
// The summary aggregates plugin_install_blocks (versions the reconcile
// holds back, #406) with each host's build version against the
// distributor's current agent build. The bulk upgrade runs the same
// flow as the single-host endpoint on many agents, a bounded number at
// a time, in the background; the operator polls the batch for per-host
// progress. After an agent upgrades it reconnects, re-advertises on
// its SysInfo hello, and the reconcile installs the held-back versions
// and clears the blocks, so the summary empties without further
// action.
type FleetUpgradesHandler struct {
	db  *storage.DB
	svc *core.AgentLinkService
	// upg runs the upgrades and keeps the batches; one per server, so
	// every route sees the same batches.
	upg *operations.AgentUpgrades
}

// NewFleetUpgradesHandler binds the handler to the database and the
// live link registry. The current agent build comes from the
// distributor's active channel manifest.
func NewFleetUpgradesHandler(db *storage.DB, svc *core.AgentLinkService) *FleetUpgradesHandler {
	return &FleetUpgradesHandler{db: db, svc: svc, upg: operations.NewAgentUpgrades(db, svc)}
}

// WithSharedBatches mirrors batches into the database for the other
// replicas (#425).
func (h *FleetUpgradesHandler) WithSharedBatches(db *storage.DB, replicaID string) *FleetUpgradesHandler {
	h.upg.WithSharedBatches(db, replicaID)
	return h
}

// CloseOrphanedBatches finishes the batches of replicas without a
// heartbeat after liveSince. The cluster janitor calls it on the
// leader.
func (h *FleetUpgradesHandler) CloseOrphanedBatches(ctx context.Context, liveSince time.Time) (int, error) {
	return h.upg.CloseOrphanedBatches(ctx, liveSince)
}

// summary handles GET /api/v1/projects/:pid/agent_upgrades/summary.
//
// @Summary     Hosts that need an agent upgrade
// @Description Aggregates the plugin versions held back from each host because its agent
// @Description is too old (#406) and the hosts whose agent build trails the distributor's
// @Description current build. Lists only affected hosts.
// @Tags        agents
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.UpgradeSummary
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agent_upgrades/summary [get]
func (h *FleetUpgradesHandler) summary(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.db == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database not configured"})
			return
		}
		out, err := ops.UpgradeSummary.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
		if err != nil {
			writeOpJSONError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	}
}

// bulkUpgrade handles POST /api/v1/projects/:pid/agent_upgrades.
//
// @Summary     Upgrade many agents
// @Description Starts the single-host agent upgrade on each listed agent (or every
// @Description affected host), a bounded number at a time. Offline agents are skipped and
// @Description reported. Returns the batch at once (202); poll GET .../agent_upgrades/{batch_id}.
// @Description A batch holds at most 500 agents (after removing duplicates), else 400.
// @Description selector (e.g. "tag:env=prod") is recorded in the activity log only.
// @Tags        agents
// @Accept      json
// @Produce     json
// @Param       pid  path string                                  true "Project ID"
// @Param       body body operations.StartUpgradeBatchRequest     true "Agents and target"
// @Success     202 {object} operations.UpgradeBatch
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string "agent not in project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agent_upgrades [post]
func (h *FleetUpgradesHandler) bulkUpgrade(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.db == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database not configured"})
			return
		}
		var req operations.StartUpgradeBatchRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
			return
		}
		req.Project = c.Param("pid")
		b, err := ops.StartUpgradeBatch.Do(c.Request.Context(), restCaller(c), &req)
		if err != nil {
			writeOpJSONError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, b)
	}
}

// getBatch handles GET /api/v1/projects/:pid/agent_upgrades/:batch_id.
//
// @Summary     Progress of a bulk agent upgrade
// @Tags        agents
// @Produce     json
// @Param       pid      path string true "Project ID"
// @Param       batch_id path string true "Batch ID"
// @Success     200 {object} operations.UpgradeBatch
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agent_upgrades/{batch_id} [get]
func getBatch(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		b, err := ops.GetUpgradeBatch.Do(c.Request.Context(), restCaller(c), &operations.GetUpgradeBatchRequest{
			Project: c.Param("pid"), BatchID: c.Param("batch_id"),
		})
		if err != nil {
			writeOpJSONError(c, err)
			return
		}
		c.JSON(http.StatusOK, b)
	}
}

// RegisterV1FleetUpgradeRoutes mounts the project-level upgrade
// endpoints. They carry authentication only: the operations authorize.
// The summary needs hosts:read, like the host list it annotates;
// starting and polling a bulk upgrade need hosts:upgrade, as the
// single-host upgrade does, and starting one also spends the
// principal's RPC rate-limit budget, after authorization.
func RegisterV1FleetUpgradeRoutes(engine *gin.Engine, h *FleetUpgradesHandler, rbac *RBAC) {
	ops := operations.New(operations.Deps{
		DB: rbac.storage, Links: h.svc, Limiter: rbac.RPCThrottle(), Upgrades: h.upg,
	})
	g := engine.Group("/api/v1/projects/:pid/agent_upgrades")
	g.Use(rbac.RequireAuth())
	g.GET("/summary", h.summary(ops))
	g.POST("", h.bulkUpgrade(ops))
	g.GET("/:batch_id", getBatch(ops))
}
