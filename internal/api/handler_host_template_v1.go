package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	_ "github.com/WangYihang/Platypus/internal/alerts" // its types are in the API description
	"github.com/WangYihang/Platypus/internal/operations"
)

// previewHostMessage is what a channel would say of a host.
//
// @Summary     Preview a message about a host
// @Description Needs alerts:manage, and with host_id also hosts:read, inventory:read and, for people,
// @Description activity:read. Sends and stores nothing. A template that cannot be used is no error of
// @Description the request: the answer has the problem with its line. fields are those that a template
// @Description may have with these settings.
// @ID          preview_host_message
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string true "Project ID"
// @Param       body body operations.PreviewHostMessageFields true "The channel as it is edited"
// @Success     200 {object} alerts.HostPreview
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such host in the project"
// @Security    BearerAuth
// @x-example   {"language": "en-US", "time_zone": "UTC", "online": false, "host_template": {"title": "{{.Host}} is gone", "text": "Last seen: {{.LastSeenText}}"}}
// @Router      /api/v1/projects/{pid}/alert_channels/preview [post]
func previewHostMessage(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if req := boundPreview(c); req != nil {
			res, err := ops.PreviewHostMessage.Do(c.Request.Context(), restCaller(c), req)
			writeOpResult(c, http.StatusOK, res, err)
		}
	}
}

// previewServerHostMessage is for a channel of the whole server.
//
// @Summary     Preview a message about a host for a channel of the server
// @Description Needs admin:settings, and with host_id the permissions of the preview of a project's
// @Description channel in all projects.
// @ID          preview_server_host_message
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       body body operations.PreviewHostMessageFields true "The channel as it is edited"
// @Success     200 {object} alerts.HostPreview
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such host"
// @Security    BearerAuth
// @x-example   {"language": "zh-CN", "time_zone": "Asia/Shanghai", "online": true}
// @Router      /api/v1/admin/alert_channels/preview [post]
func previewServerHostMessage(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if req := boundPreview(c); req != nil {
			res, err := ops.PreviewServerHostMessage.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.PreviewHostMessageRequest]{Of: *req})
			writeOpResult(c, http.StatusOK, res, err)
		}
	}
}

// boundPreview is nil after a bad request.
func boundPreview(c *gin.Context) *operations.PreviewHostMessageRequest {
	req := &operations.PreviewHostMessageRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req.PreviewHostMessageFields); err != nil {
		badRequest(c, "invalid body: %s", err)
		return nil
	}
	return req
}
