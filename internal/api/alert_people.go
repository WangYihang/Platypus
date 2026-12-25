package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

func registerAlertPeopleRoutes(g *gin.RouterGroup, ops *operations.Service) {
	g.POST("/alerts/take", takeAlerts(ops))
	g.POST("/alerts/release", releaseAlerts(ops))
	g.POST("/alerts/:id/comments", commentAlert(ops))
	g.DELETE("/alerts/:id/comments/:cid", deleteAlertComment(ops))
}

// takeAlerts gives alerts to the caller.
//
// @Summary     Take alerts
// @Description Needs alerts:ack. The caller works on these alerts now, and channels that were
// @Description told of them hear so. All or none: an id that names no alert of the project, or
// @Description one of a kind the caller may not read, is a 404. Alerts that are not open or that
// @Description the caller has already are not counted. One that somebody else has stays theirs
// @Description and is in others, unless take_over is set.
// @ID          take_alerts
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                       true "Project ID"
// @Param       body body operations.TakeAlertsRequest true "1 to 200 alert ids"
// @Success     200 {object} operations.TakenAlerts
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such alert"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts/take [post]
func takeAlerts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req operations.TakeAlertsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		req.Project = c.Param("pid")
		res, err := ops.TakeAlerts.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// releaseAlerts gives alerts of the caller back.
//
// @Summary     Give alerts back
// @Description Needs alerts:ack. Nobody works on these alerts any more, and channels that
// @Description were told of them hear so, with the urgency of the alert. Only open alerts that
// @Description the caller has are changed and counted. An id that names no alert is a 404, as
// @Description when taking them.
// @ID          release_alerts
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                          true "Project ID"
// @Param       body body operations.ReleaseAlertsRequest true "1 to 200 alert ids"
// @Success     200 {object} operations.ReleasedAlerts
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such alert"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts/release [post]
func releaseAlerts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req operations.ReleaseAlertsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		req.Project = c.Param("pid")
		res, err := ops.ReleaseAlerts.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// commentAlert writes about an alert.
//
// @Summary     Comment on an alert
// @Description Needs alerts:ack. Whoever may read the alert reads the comment. It is plain
// @Description text and cannot be changed, only deleted. An alert may have 100.
// @ID          comment_alert
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                         true "Project ID"
// @Param       id   path string                         true "Alert ID"
// @Param       body body operations.CommentAlertRequest true "The comment"
// @Success     201 {object} operations.AlertCommentView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such alert"
// @Failure     409 {object} errorJSON "the alert has as many comments as it may have"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts/{id}/comments [post]
func commentAlert(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req operations.CommentAlertRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		req.Project, req.ID = c.Param("pid"), c.Param("id")
		res, err := ops.CommentAlert.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// deleteAlertComment deletes a comment.
//
// @Summary     Delete a comment on an alert
// @Description Needs alerts:ack for the caller's own, alerts:manage for that of somebody else.
// @ID          delete_alert_comment
// @Tags        alerts
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Alert ID"
// @Param       cid path string true "Comment ID"
// @Success     204
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such comment"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts/{id}/comments/{cid} [delete]
func deleteAlertComment(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, err := ops.DeleteAlertComment.Do(c.Request.Context(), restCaller(c), &operations.DeleteAlertCommentRequest{
			Project: c.Param("pid"), ID: c.Param("id"), CommentID: c.Param("cid"),
		}); err != nil {
			writeError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}
