package api

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
)

// RegisterV2AgentRPCRoutes wires the one-shot RPC endpoints into
// the Gin engine. Each route is a thin adapter over an operation
// (internal/operations): parse query/body, call the operation, write
// its result as JSON.
//
// Semantics are uniform across the set:
//   - Agent not connected → 404
//   - Agent-reported err  → 502 with the error text
//   - RPC not implemented by this agent build → 501 with "unsupported"
//
// URL shapes are project-scoped: every endpoint is mounted under
// /api/v1/projects/:pid/agents/:agent_id/... . The routes carry
// authentication only: each operation authorizes the caller on :pid
// and checks the agent belongs to it, which closes the cross-project
// pivot. Exec and the file mutations draw on the per-principal RPC
// rate limit inside the operation, after authorization (#441).
func RegisterV2AgentRPCRoutes(engine *gin.Engine, svc *core.AgentLinkService, rbac *RBAC) {
	ops := newRESTOperations(rbac, svc, nil)
	base := engine.Group("/api/v1/projects/:pid/agents/:agent_id")
	base.Use(rbac.RequireAuth())

	registerV2FileRPCRoutes(base.Group(""), ops)
	base.GET("/sys", logRPCHandler("sys_info", v2RPCSysInfo(ops)))
	base.POST("/exec", logRPCHandler("exec", v2RPCExec(ops)))
}

// logRPCHandler wraps a per-endpoint gin handler with start / finish
// structured logs so each v2 agent-RPC HTTP call is traceable
// without touching each body. The activity row is the operation's. The CallAgentRPC round-trip itself
// is logged independently in internal/core; these two layers together
// show: handler wallclock vs. RPC wallclock vs. middleware overhead.
//
// `http.rpc.start` and `http.rpc.finish` carry agent_id, project_id,
// rpc_method and the canonical HTTP fields (`http_method`,
// `http_path`, `client_ip`). Naming intentionally avoids `path`
// because that key is also used by RPC payloads (e.g. list_dir.path);
// `http_path` keeps them disjoint.
func logRPCHandler(method string, fn gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		baseFields := []any{
			"rpc_method", method,
			"agent_id", c.Param("agent_id"),
			"project_id", c.Param("pid"),
			"http_method", c.Request.Method,
			"http_path", c.Request.URL.Path,
			"client_ip", c.ClientIP(),
		}
		log.L.Info("http.rpc.start", baseFields...)
		fn(c)
		status := c.Writer.Status()
		elapsed := time.Since(start)
		log.L.Info("http.rpc.finish", append(baseFields,
			"http_status", status,
			"elapsed_ms", elapsed.Milliseconds(),
		)...)
	}
}

// writeRPCOpError writes an operation error the way the agent RPC
// routes always have: refusals as the JSON body of the middleware
// they replaced, anything else as text with the status from
// operations.HTTPStatus.
func writeRPCOpError(c *gin.Context, err error) { writeOpTextError(c, err) }

// v2RPCSysInfo adapts GET /sys to the agent_sysinfo operation.
func v2RPCSysInfo(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.AgentSysInfo.Do(c.Request.Context(), restCaller(c), &operations.SysInfoRequest{
			HostTarget: restAgentTarget(c),
		})
		if err != nil {
			writeRPCOpError(c, err)
			return
		}
		c.JSON(http.StatusOK, res.Raw)
	}
}

// v2RPCExecBody is the JSON request shape for POST /exec. Kept
// separate from ExecRequest so the wire layer is JSON rather than
// protobuf for this public endpoint.
type v2RPCExecBody struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Cwd       string            `json:"cwd"`
	Env       map[string]string `json:"env"`
	TimeoutMs uint32            `json:"timeout_ms"`
}

// v2RPCExec adapts POST /exec to the exec operation.
func v2RPCExec(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024))
		if err != nil {
			c.String(http.StatusBadRequest, "read body: %s", err)
			return
		}
		var in v2RPCExecBody
		if err := json.Unmarshal(body, &in); err != nil {
			c.String(http.StatusBadRequest, "parse body: %s", err)
			return
		}
		res, err := ops.Exec.Do(c.Request.Context(), restCaller(c), &operations.ExecRequest{
			HostTarget: restAgentTarget(c),
			Command:    in.Command,
			Args:       in.Args,
			Cwd:        in.Cwd,
			Env:        in.Env,
			TimeoutMs:  in.TimeoutMs,
		})
		if err != nil {
			writeRPCOpError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"stdout":    res.Stdout,
			"stderr":    res.Stderr,
			"exit_code": res.ExitCode,
			"error":     res.Error,
		})
	}
}

// truncateForAudit clips a string for an activity row.
func truncateForAudit(s string, n int) string { return operations.TruncateForAudit(s, n) }
