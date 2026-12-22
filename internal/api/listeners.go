package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// ListHostListeners handles GET /projects/:pid/hosts/:hid/listeners.
//
// @Summary     What the host listens on
// @Description Asks the host's agent for its listening TCP and UDP sockets, by port, each
// @Description with the processes that have it, their user, systemd service and container.
// @Description Nothing is stored. exposure says whether an address is loopback; the firewall is
// @Description not considered. Command lines are masked under the host's policy, and names of
// @Description containers need inventory:read. owners_supported is false when the host's plugin
// @Description cannot tell the process: before sys-net-linux 1.1.0, on macOS and on Windows.
// @Tags        inventory
// @Produce     json
// @Param       pid      path  string true  "Project ID"
// @Param       hid      path  string true  "Host ID"
// @Param       port     query int    false "Only this port"
// @Param       exposure query string false "loopback | any | address"
// @Success     200 {object} operations.HostListeners
// @Failure     400 {object} map[string]string "invalid port or exposure"
// @Failure     403 {object} map[string]string "missing rpc:invoke"
// @Failure     404 {object} map[string]string
// @Failure     409 {object} map[string]string "plugin missing or disabled"
// @Failure     429 {object} map[string]string "rate limited"
// @Failure     502 {object} map[string]string "the agent answered with an error"
// @Failure     503 {object} map[string]string "agent not connected"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/listeners [get]
func (h *HostsHandler) ListHostListeners(c *gin.Context) {
	port := 0
	if raw := c.Query("port"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || n == 0 {
			writeInventoryError(c, operations.Errorf(operations.KindInvalidArgument, "port must be 1 to 65535"))
			return
		}
		port = int(n)
	}
	res, err := h.ops.ListHostListeners.Do(c.Request.Context(), restCaller(c), &operations.HostListenersRequest{
		HostTarget: restHostTarget(c), Port: port, Exposure: c.Query("exposure"),
	})
	writeInventoryResult(c, res, err)
}
