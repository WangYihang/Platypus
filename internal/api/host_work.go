package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// ListHostWork handles GET /projects/:pid/host_work.
//
// @Summary     Who works on the hosts now
// @Description Open terminals, desktops and tunnels, running transfers and tasks, and commands
// @Description that run for more than 2 seconds, the longest first, at most 500. Look before you
// @Description restart something. It never says which command, file or port. Needs activity:read.
// @ID          list_host_work
// @Tags        hosts
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       host_id query string false "Only on this host"
// @Success     200 {object} operations.HostWorkList
// @Failure     403 {object} deniedJSON "missing activity:read"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/host_work [get]
func (h *HostsHandler) ListHostWork(c *gin.Context) {
	res, err := h.ops.ListHostWork.Do(c.Request.Context(), restCaller(c), &operations.HostWorkRequest{
		HostTarget: operations.HostTarget{Project: c.Param("pid"), HostID: c.Query("host_id")},
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// HostActNotifyEvent is the /notify event of something that a colleague does to
// a host where somebody else has a terminal. Its data is an operations.HostAct.
const HostActNotifyEvent = "host.act"

// HostActEndedNotifyEvent is that of how it ended. It has a name of its own,
// as a page from before it would take it for one more that begins.
const HostActEndedNotifyEvent = "host.act_ended"

// HostActNotifier publishes them, to those who may see the host.
func HostActNotifier(hub NotifyPublisher) func(operations.HostAct) {
	return func(a operations.HostAct) {
		event := HostActNotifyEvent
		if a.End != "" {
			event = HostActEndedNotifyEvent
		}
		hub.Publish(HostScope(a.ProjectID, a.HostID), event, a)
	}
}
