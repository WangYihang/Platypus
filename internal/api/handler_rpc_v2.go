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
	_ "github.com/WangYihang/Platypus/pkg/proto/v2" // v2pb, in the annotations
)

// RegisterV2AgentRPCRoutes mounts the one-shot RPCs under
// /api/v1/projects/:pid/agents/:agent_id/. Each calls an operation, which
// authorizes the caller, checks that the agent belongs to the project, and
// applies the rate limit to exec and changes of files.
//
// An agent that is not connected gives 404, an error it reports 502, and an
// RPC it does not know 501 "unsupported".
func RegisterV2AgentRPCRoutes(engine *gin.Engine, svc *core.AgentLinkService, rbac *RBAC) {
	ops := newRESTOperations(rbac, svc, nil)
	base := engine.Group("/api/v1/projects/:pid/agents/:agent_id")
	base.Use(rbac.RequireAuth())

	registerV2FileRPCRoutes(base.Group(""), ops)
	base.GET("/sys", logRPCHandler("sys_info", v2RPCSysInfo(ops)))
	base.POST("/exec", logRPCHandler("exec", v2RPCExec(ops)))
}

// logRPCHandler logs the start and end of a request, http.rpc.start and
// .finish; internal/core logs the RPC inside it, so the two tell the time of
// the handler from that of the agent. The key is http_path, as `path` is one
// of the RPCs' own.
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

// v2RPCSysInfo adapts GET /sys to the agent_sysinfo operation.
//
// @Summary     Read system information of an agent
// @Description What the agent reports about its host now: hardware, system, load and
// @Description addresses. Needs hosts:read.
// @ID          agent_sysinfo
// @Tags        agents
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Success     200 {object} v2pb.SysInfoResponse
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     502 {object} errorJSON "the agent failed or lacks the plugin"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/sys [get]
func v2RPCSysInfo(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.AgentSysInfo.Do(c.Request.Context(), restCaller(c), &operations.SysInfoRequest{
			HostTarget: restAgentTarget(c),
		})
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, res.Raw)
	}
}

// v2RPCExecBody is the JSON request shape for POST /exec. Kept
// separate from ExecRequest so the wire layer is JSON rather than
// protobuf for this public endpoint.
type v2RPCExecBody struct {
	Command   string            `json:"command" example:"uname"`
	Args      []string          `json:"args,omitempty" example:"-a"`
	Cwd       string            `json:"cwd,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	TimeoutMs uint32            `json:"timeout_ms,omitempty"`
	// Raw asks for the output byte by byte, in stdout_base64 and stderr_base64.
	Raw bool `json:"raw,omitempty"`
}

type execResponse struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int32  `json:"exit_code"`
	// StdoutBase64 and StderrBase64 take the place of stdout and stderr with raw.
	StdoutBase64 []byte `json:"stdout_base64,omitempty" swaggertype:"string" format:"base64"`
	StderrBase64 []byte `json:"stderr_base64,omitempty" swaggertype:"string" format:"base64"`
	// The end of the output is missing: a host sends at most 900 KiB of stdout and
	// 100 KiB of stderr.
	StdoutTruncated bool `json:"stdout_truncated,omitempty"`
	StderrTruncated bool `json:"stderr_truncated,omitempty"`
}

// v2RPCExec adapts POST /exec to the exec operation.
//
// @Summary     Run a command on a host
// @Description Runs one command and waits for it. Answers 200 when it ran, with its
// @Description exit_code, and the code not_run when the host could not run it. The output is text: a byte that is none is lost, unless raw asks for
// @Description all of them. The host sends at most 900 KiB of stdout and 100 KiB of stderr;
// @Description more is left out, and stdout_truncated or stderr_truncated is true. timeout_ms is
// @Description 30000 by default and at most 300000. Needs hosts:exec.
// @ID          exec
// @Tags        agents
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       body body v2RPCExecBody true "The command"
// @Success     200 {object} execResponse
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     409 {object} errorJSON "the host could not run the command"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     501 {object} errorJSON "raw, and the agent is too old for it"
// @Failure     502 {object} errorJSON "the agent failed or lacks the plugin"
// @Failure     503 {object} errorJSON "the host has just connected and its plugins are still being installed"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/exec [post]
func v2RPCExec(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024))
		if err != nil {
			badRequest(c, "read body: %s", err)
			return
		}
		var in v2RPCExecBody
		if err := json.Unmarshal(body, &in); err != nil {
			badRequest(c, "parse body: %s", err)
			return
		}
		res, err := ops.Exec.Do(c.Request.Context(), restCaller(c), &operations.ExecRequest{
			HostTarget: restAgentTarget(c),
			Command:    in.Command,
			Args:       in.Args,
			Cwd:        in.Cwd,
			Env:        in.Env,
			TimeoutMs:  in.TimeoutMs,
			Raw:        in.Raw,
		})
		if err != nil {
			writeError(c, err)
			return
		}
		out := execResponse{
			ExitCode:        res.ExitCode,
			StdoutTruncated: res.StdoutTruncated, StderrTruncated: res.StderrTruncated,
		}
		if in.Raw {
			out.StdoutBase64, out.StderrBase64 = []byte(res.Stdout), []byte(res.Stderr)
		} else {
			out.Stdout, out.Stderr = res.Stdout, res.Stderr
		}
		c.JSON(http.StatusOK, out)
	}
}
