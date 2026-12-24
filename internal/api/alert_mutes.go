package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

func registerAlertMuteRoutes(g *gin.RouterGroup, ops *operations.Service) {
	g.GET("/alert_mutes", listAlertMutes(ops))
	g.POST("/alert_mutes", createAlertMute(ops))
	g.PATCH("/alert_mutes/:id", moveAlertMuteEnd(ops))
	g.DELETE("/alert_mutes/:id", endAlertMute(ops))
}

// listAlertMutes lists a project's mutes.
//
// @Summary     List mutes
// @Description What holds back messages about alerts now or will, and what did in the last 90
// @Description days: the running, the planned, then those that are over. Mutes of a rule whose kind the caller may not read
// @Description are left out.
// @ID          list_alert_mutes
// @Tags        alerts
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       current query bool   false "leave out those that are over"
// @Param       host_id query string false "only those for this host, also by a tag or for all hosts"
// @Param       limit   query int    false "page size (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertMutesPage
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_mutes [get]
func listAlertMutes(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListAlertMutes.Do(c.Request.Context(), restCaller(c), &operations.ListAlertMutesRequest{
			Project: c.Param("pid"), Current: c.Query("current") == "true", HostID: c.Query("host_id"), ListPage: listPage(c),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// createAlertMute mutes alerts for a while.
//
// @Summary     Mute alerts for a while
// @Description Needs alerts:ack. Alerts open and end as always, but channels are not told until
// @Description the mute ends; then they hear of what is still open. host_id or tag says which
// @Description hosts, rule_id which rule; what is absent means all. A login after failed attempts
// @Description is told all the same unless its rule is named. A mute lasts 30 days at most, and
// @Description begins now or at most 30 days ahead. Without a rule it also holds back that hosts
// @Description go online or offline.
// @ID          create_alert_mute
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                            true "Project ID"
// @Param       body body operations.CreateAlertMuteRequest true "What to mute and until when"
// @Success     201 {object} operations.AlertMuteView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project, host or rule"
// @Failure     409 {object} errorJSON "the project has as many mutes as it may have"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_mutes [post]
func createAlertMute(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req operations.CreateAlertMuteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		req.Project = c.Param("pid")
		res, err := ops.CreateAlertMute.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// moveAlertMuteEnd changes when a mute ends.
//
// @Summary     Change when a mute ends
// @Description Needs alerts:ack. It must not be over.
// @ID          move_alert_mute_end
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                             true "Project ID"
// @Param       id   path string                             true "Mute ID"
// @Param       body body operations.MoveAlertMuteEndRequest true "The new end"
// @Success     200 {object} operations.AlertMuteView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such mute"
// @Failure     409 {object} errorJSON "the mute is over"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_mutes/{id} [patch]
func moveAlertMuteEnd(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req operations.MoveAlertMuteEndRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		req.Project, req.ID = c.Param("pid"), c.Param("id")
		res, err := ops.MoveAlertMuteEnd.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// endAlertMute ends a mute.
//
// @Summary     End a mute now
// @Description Needs alerts:ack. What is still open is told with the next message. A mute that
// @Description has not begun is deleted.
// @ID          end_alert_mute
// @Tags        alerts
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Mute ID"
// @Success     204
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such mute"
// @Failure     409 {object} errorJSON "the mute is over"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_mutes/{id} [delete]
func endAlertMute(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, err := ops.EndAlertMute.Do(c.Request.Context(), restCaller(c), &operations.AlertMuteRequest{
			Project: c.Param("pid"), ID: c.Param("id"),
		}); err != nil {
			writeError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}
