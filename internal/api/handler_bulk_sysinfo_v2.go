package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
)

// BulkSysInfoRequest fans the SysInfo RPC across N agents. The
// request itself is intentionally minimal — sys_info has no fields,
// fan-out is the only knob the operator tunes.
type BulkSysInfoRequest struct {
	AgentIDs       []string `json:"agent_ids"`
	TimeoutMS      uint32   `json:"timeout_ms,omitempty"`
	MaxConcurrency int      `json:"max_concurrency,omitempty"`
}

// BulkSysInfoResult projects the SysInfoResponse fields the fleet
// rollup UI cares about. We deliberately don't dump all 100+
// SysInfoResponse fields per row — bulk callers asking for "show
// me hostnames + memory + load across the fleet" get a 5x smaller
// wire payload than embedding the full struct.
//
// The single-agent /sys endpoint stays the right entry point for
// the rich detail view; this is the rollup-summary shape.
type BulkSysInfoResult struct {
	AgentID       string  `json:"agent_id"`
	Ok            bool    `json:"ok"`
	Hostname      string  `json:"hostname,omitempty"`
	Os            string  `json:"os,omitempty"`
	Arch          string  `json:"arch,omitempty"`
	KernelVersion string  `json:"kernel_version,omitempty"`
	NumCpu        uint32  `json:"num_cpu,omitempty"`
	MemTotal      uint64  `json:"mem_total,omitempty"`
	MemUsed       uint64  `json:"mem_used,omitempty"`
	UptimeSeconds uint64  `json:"uptime_seconds,omitempty"`
	Load1         float64 `json:"load1,omitempty"`
	ProcessCount  uint32  `json:"process_count,omitempty"`
	Error         string  `json:"error,omitempty"`
}

type BulkSysInfoResponse struct {
	Results []BulkSysInfoResult `json:"results"`
}

// v2BulkSysInfo adapts POST /agents/bulk/sys_info to the bulk_sysinfo
// operation and emits the rollup-summary projection. The full SysInfoResponse is available
// via the singleton GET /sys endpoint per-agent.
//
// @Summary     Bulk sysinfo snapshot across N agents
// @Description Returns hostname / os / arch / kernel / cpu / memory / load /
// @Description process_count / uptime per agent. Slim projection of the per-agent
// @Description sys_info RPC; ~5x smaller wire payload than embedding the full
// @Description SysInfoResponse per row.
// @ID          bulk_sysinfo
// @Tags        bulk-rpc
// @Accept      json
// @Produce     json
// @Param       pid  path string              true "Project ID"
// @Param       body body BulkSysInfoRequest  true "Bulk sysinfo request"
// @Success     200 {object} BulkSysInfoResponse
// @Failure     400 {object} errorJSON "invalid body / agent_ids"
// @Failure     403 {object} deniedJSON "agent not in project"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/sys_info [post]
func v2BulkSysInfo(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req BulkSysInfoRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.BulkSysInfo.Do(c.Request.Context(), restCaller(c), &operations.BulkSysInfoRequest{
			BulkRequest: bulkTargets(c, req.AgentIDs, req.MaxConcurrency, ""),
		})
		if err != nil {
			writeError(c, err)
			return
		}
		out := BulkSysInfoResponse{Results: make([]BulkSysInfoResult, len(res.Replies))}
		for i, r := range res.Replies {
			out.Results[i] = bulkSysInfoRow(r)
		}
		log.L.Info("http.rpc.bulk.sys_info",
			"project_id", c.Param("pid"),
			"agents", len(req.AgentIDs),
		)
		c.JSON(http.StatusOK, out)
	}
}

// bulkSysInfoRow projects one agent's reply onto its rollup row.
func bulkSysInfoRow(r operations.BulkReply) BulkSysInfoResult {
	row := BulkSysInfoResult{AgentID: r.AgentID, Error: r.Err}
	if r.Err != "" {
		return row
	}
	si := r.Resp.GetSysInfo()
	switch {
	case si == nil:
		row.Error = "unexpected_response_type"
	case si.GetError() != "":
		row.Error = si.GetError()
	default:
		row.Ok = true
		row.Hostname = si.GetHostname()
		row.Os = si.GetOs()
		row.Arch = si.GetArch()
		row.KernelVersion = si.GetKernelVersion()
		row.NumCpu = si.GetNumCpu()
		row.MemTotal = si.GetMemTotal()
		row.MemUsed = si.GetMemUsed()
		row.UptimeSeconds = si.GetUptimeSeconds()
		row.Load1 = si.GetLoad1()
		row.ProcessCount = si.GetProcessCount()
	}
	return row
}
