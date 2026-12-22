package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
)

// AgentUpgradeHandler handles the self-upgrade of a single agent, over
// the upgrade_agent operation. The flow is server-initiated: the
// caller POSTs a target version + channel, the server opens a
// STREAM_TYPE_AGENT_UPGRADE stream against the live link, drains
// progress frames, and waits for the agent to reach a terminal phase.
//
// We deliberately wait for completion (or first hard error) rather
// than fire-and-forget. Operators clicking the button want to know
// whether their fleet host actually picked up the new build before
// they move on. The HTTP request stays open for at most five minutes;
// longer-running installs (very slow links) still complete on the
// agent side, but the API response returns "in progress" and the
// audit trail is the source of truth.
type AgentUpgradeHandler struct {
	svc *core.AgentLinkService
}

// NewAgentUpgradeHandler binds the handler to the live link
// registry. Constructor lives next to its consumer in main.go so
// the wiring stays grep-able.
func NewAgentUpgradeHandler(svc *core.AgentLinkService) *AgentUpgradeHandler {
	return &AgentUpgradeHandler{svc: svc}
}

// upgradeRequest is the POST body. Both fields are optional:
//   - target_version="" means "current head of channel"
//   - channel=""        means "stable" (server default)
type upgradeRequest = operations.UpgradeTarget

// upgradeResponse summarises the outcome the operator sees in the
// browser.
type upgradeResponse = operations.UpgradeOutcome

// trigger handles POST /api/v1/projects/:pid/agents/:agent_id/upgrade.
//
// @Summary     Upgrade an agent
// @Description Waits for the agent to install the build and restart. Look at status in
// @Description the answer: 200 is also given when the agent reports that the upgrade
// @Description failed. Needs hosts:upgrade.
// @ID          upgrade_agent
// @Tags        agents
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       body body upgradeRequest false "Version and channel; the latest stable one without it"
// @Success     200 {object} upgradeResponse "ended: status is exited or failed"
// @Success     202 {object} upgradeResponse "still running: status is in_progress"
// @Failure     403 {object} deniedJSON "missing hosts:upgrade"
// @Failure     404 {object} errorJSON "no such host in the project, or its agent is offline"
// @Failure     502 {object} errorJSON "the agent failed or ended in an unknown phase"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/upgrade [post]
func trigger(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body upgradeRequest
		// Body is optional: an empty POST means "channel=stable, latest".
		_ = c.ShouldBindJSON(&body)
		resp, err := ops.UpgradeAgent.Do(c.Request.Context(), restCaller(c), &operations.UpgradeAgentRequest{
			HostTarget:    restAgentTarget(c),
			UpgradeTarget: body,
		})
		if err != nil {
			writeError(c, err)
			return
		}
		// Status-code policy: 200 for every outcome where the REST
		// layer itself succeeded (the upgrade flow ran end-to-end and
		// we have a terminal phase, even if that phase is FAILED). The
		// body's `status` field carries the operational outcome;
		// clients branch on it. 202 when the drain timed out with the
		// agent still mid-flow; 502 for an unknown phase.
		switch resp.Status {
		case "in_progress":
			c.JSON(http.StatusAccepted, resp)
		case "exited", "failed":
			c.JSON(http.StatusOK, resp)
		default:
			writeCode(c, apierror.CodeUpstream, "the agent ended in an unknown phase %q", resp.Status)
		}
	}
}

// RegisterV1AgentUpgradeRoutes mounts POST
// /api/v1/projects/:pid/agents/:agent_id/upgrade. The route carries
// authentication only: the operation authorizes (hosts:upgrade on the
// project) and checks the agent belongs to it.
//
// The agent path param has to be `:agent_id` to share the
// `/api/v1/projects/:pid/agents/:agent_id/...` prefix with the fs/
// terminal/exec handlers — Gin's trie refuses to register two
// distinct wildcard names under the same prefix and panics on
// startup if it sees `:aid` here alongside `:agent_id` elsewhere.
func RegisterV1AgentUpgradeRoutes(engine *gin.Engine, h *AgentUpgradeHandler, rbac *RBAC) {
	ops := newRESTOperations(rbac, h.svc, nil)
	g := engine.Group("/api/v1/projects/:pid/agents")
	g.Use(rbac.RequireAuth())
	g.POST("/:agent_id/upgrade", trigger(ops))
}
