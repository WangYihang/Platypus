package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// GetHostMetrics handles GET /projects/:pid/hosts/:hid/metrics.
//
// @Summary     Get what a host used over time
// @Description Needs hosts:read. Processor, memory, swap, load, network and file systems as average and
// @Description maximum per step, oldest first. A longer time has longer steps. A value the
// @Description host did not report is absent. Points further apart than step_seconds have a
// @Description gap between them: nothing was recorded.
// @ID          host_metrics
// @Tags        hosts
// @Produce     json
// @Param       pid   path  string true  "Project ID"
// @Param       hid   path  string true  "Host ID"
// @Param       since query int    false "Unix time the series begins at (default: an hour before until)"
// @Param       until query int    false "Unix time the series ends at (default: now)"
// @Param       max   query int    false "Points at most (default 500, max 2000)"
// @Success     200 {object} operations.HostMetrics
// @Failure     400 {object} errorJSON "since is not before until"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/metrics [get]
func (h *HostsHandler) GetHostMetrics(c *gin.Context) {
	var values [3]int64
	for i, name := range []string{"since", "until", "max"} {
		n, ok := queryInt(c, name)
		if !ok {
			return
		}
		values[i] = n
	}
	res, err := h.ops.HostMetrics.Do(c.Request.Context(), restCaller(c), &operations.HostMetricsRequest{
		HostTarget: restHostTarget(c), Since: values[0], Until: values[1], Max: int(values[2]),
	})
	writeInventoryResult(c, res, err)
}
