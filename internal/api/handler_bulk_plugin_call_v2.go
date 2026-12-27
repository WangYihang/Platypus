package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
)

// BulkPluginCallRequest is the JSON body shape of the bulk plugin
// invoke endpoint. Each agent in agent_ids gets the SAME plugin_call
// dispatched in parallel; the response carries one row per input
// agent in input order.
//
// payload is the opaque plugin-defined request bytes (typically JSON
// the plugin's wasm parses, but free-form). Encoded as base64 in JSON
// per Go's default []byte encoding.
type BulkPluginCallRequest struct {
	AgentIDs       []string `json:"agent_ids"`
	PluginID       string   `json:"plugin_id" example:"com.example.disk-monitor"`
	Method         string   `json:"method" example:"read"`
	Payload        []byte   `json:"payload,omitempty" swaggertype:"string" format:"base64"`
	TimeoutMS      uint32   `json:"timeout_ms,omitempty"`
	MaxConcurrency int      `json:"max_concurrency,omitempty"`
}

// BulkPluginCallResult is the per-agent outcome. Exactly one of
// payload / error carries content. ok is the convenience flag
// callers test against (true == payload populated, no error). The
// error string is human-readable; machine-readable categorisation
// (offline / transport / app-error) is reserved for a follow-up if
// the operator UI needs to differentiate.
type BulkPluginCallResult struct {
	AgentID string `json:"agent_id"`
	Ok      bool   `json:"ok"`
	// Base64.
	Payload []byte `json:"payload,omitempty" swaggertype:"string" format:"base64"`
	Error   string `json:"error,omitempty"`
}

type BulkPluginCallResponse struct {
	Results []BulkPluginCallResult `json:"results"`
}

// RegisterV2BulkRPCRoutes mounts the routes for many agents. They only
// authenticate: each operation authorizes the project and every agent, and
// then takes one token of the caller's RPC budget.
//
// dist has the agent build that upgrades compare with, nil for none. It
// returns the runner of the bulk tasks, which the caller sets up and starts
// before serving requests.
func RegisterV2BulkRPCRoutes(engine *gin.Engine, svc *core.AgentLinkService, rbac *RBAC, dist *core.Distributor) *operations.BulkTasks {
	tasks := operations.NewBulkTasks(rbac.storage, svc, dist)
	deps := rbac.deps(svc)
	deps.BulkTasks = tasks
	ops := operations.New(deps)
	base := engine.Group("/api/v1/projects/:pid/agents/bulk")
	base.Use(rbac.RequireAuth())
	base.POST("/plugin_call", v2BulkPluginCall(ops))
	base.POST("/exec", v2BulkExec(ops))
	base.POST("/connect", v2BulkConnect(ops))
	base.POST("/sys_info", v2BulkSysInfo(ops))
	registerV1BulkTaskRoutes(engine, ops, rbac)
	registerV1SSHKeyRoutes(engine, ops, rbac)
	registerV1SendFileRoutes(engine, ops, rbac)
	return tasks
}

// bulkTargets is the bulk request of a /projects/:pid/agents/bulk route.
// selector, if any, is how the caller chose them, for the activity log.
func bulkTargets(c *gin.Context, agentIDs []string, maxConcurrency int, selector string) operations.BulkRequest {
	return operations.BulkRequest{Project: c.Param("pid"), Agents: agentIDs, MaxConcurrency: maxConcurrency, Selector: selector}
}

// v2BulkPluginCall adapts POST /agents/bulk/plugin_call to the
// bulk_plugin_call operation. Per-agent failures are isolated; the
// HTTP response is 200 even when every result row carries an error —
// the caller is expected to scan the results table.
//
// @Summary     Bulk plugin RPC across N agents
// @Description Dispatches the same plugin_call to every agent_id in parallel.
// @Description Per-agent failures (offline / app error) appear in the corresponding
// @Description result row's `error` field; the HTTP status is 200 unless the request
// @Description body itself was malformed (400) or one of the listed agents is not in
// @Description the project (403).
// @Description Needs rpc:invoke, and for a method of a system plugin the permission of
// @Description the matching operation too (docs/permissions.md). A method whose result
// @Description the inventory policy masks, or that only the server calls, is a 403.
// @Description What is done to a service goes on when the client leaves; get_inventory_status shows it.
// @ID          bulk_plugin_call
// @Tags        bulk-rpc
// @Accept      json
// @Produce     json
// @Param       pid  path string                  true "Project ID"
// @Param       body body BulkPluginCallRequest   true "Bulk plugin call request"
// @Success     200 {object} BulkPluginCallResponse
// @Failure     400 {object} errorJSON "invalid body / agent_ids / plugin_id / method"
// @Failure     403 {object} deniedJSON "agent not in project, a missing permission, or a method that cannot be called generically"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "something is being done to this service on one of the hosts"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/plugin_call [post]
func v2BulkPluginCall(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req BulkPluginCallRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.BulkPluginCall.Do(c.Request.Context(), restCaller(c), &operations.BulkPluginCallRequest{
			BulkRequest: bulkTargets(c, req.AgentIDs, req.MaxConcurrency, ""),
			PluginID:    req.PluginID,
			Method:      req.Method,
			Payload:     req.Payload,
			TimeoutMs:   req.TimeoutMS,
		})
		if err != nil {
			writeError(c, err)
			return
		}
		out := BulkPluginCallResponse{Results: make([]BulkPluginCallResult, len(res.Replies))}
		for i, r := range res.Replies {
			out.Results[i] = bulkPluginCallRow(r)
		}
		log.L.Info("http.rpc.bulk.plugin_call",
			"project_id", c.Param("pid"),
			"plugin_id", req.PluginID,
			"method", req.Method,
			"agents", len(req.AgentIDs),
		)
		c.JSON(http.StatusOK, out)
	}
}

// bulkPluginCallRow projects one agent's reply onto its result row.
func bulkPluginCallRow(r operations.BulkReply) BulkPluginCallResult {
	row := BulkPluginCallResult{AgentID: r.AgentID, Error: r.Err}
	if r.Err != "" {
		return row
	}
	pc := r.Resp.GetPluginCall()
	switch {
	case pc == nil:
		row.Error = "unexpected_response_type"
	case pc.GetError() != "":
		row.Error = pc.GetError()
	default:
		row.Ok = true
		row.Payload = pc.GetPayload()
	}
	return row
}
