package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// registerServerChannels mounts the channels of the whole server beside those
// of the projects.
func registerServerChannels(engine *gin.Engine, rbac *RBAC, ops *operations.Service) {
	g := engine.Group("/api/v1/admin", rbac.RequireAuth())
	g.GET("/alert_channels", listServerChannels(ops))
	g.POST("/alert_channels", createServerChannel(ops))
	g.PATCH("/alert_channels/:id", updateServerChannel(ops))
	g.DELETE("/alert_channels/:id", deleteServerChannel(ops))
	g.GET("/alert_channels/:id/deliveries", listServerChannelDeliveries(ops))
	g.POST("/alert_channels/account_events", answerAccountEvents(ops))
	g.POST("/alert_channels/preview", previewServerHostMessage(ops))
	g.POST("/alert_channels/:id/test", testServerChannel(ops))
	g.POST("/alert_deliveries/:id/retry", retryServerDelivery(ops))
}

// listServerChannels is for a channel of the whole server.
//
// @Summary     List the alert channels of the server
// @Description Needs admin:settings. These channels are told of all projects. The oldest first, without the values
// @Description of the settings.
// @ID          list_server_channels
// @Tags        alerts
// @Produce     json
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertChannelsPage
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Security    BearerAuth
// @Router      /api/v1/admin/alert_channels [get]
func listServerChannels(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListServerChannels.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.ListAlertChannelsRequest]{Of: operations.ListAlertChannelsRequest{ListPage: listPage(c)}})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// createServerChannel is for a channel of the whole server.
//
// @Summary     Create an alert channel of the server
// @Description Needs admin:settings. It is told of all projects, also of those made later. It is as a channel of a project, but
// @Description rules cannot name it: least_severity says which alerts it gets. Without it, host_events and with events: [] it is told nothing.
// @Description What it tells needs the permission in all projects. It has no weekly summary. There may be 20. Without events
// @Description it is told of full disks of the server and, if the caller has activity:read, of accounts and rights.
// @ID          create_server_channel
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       body body AlertChannelCreateRequest true "The channel"
// @Success     201 {object} operations.AlertChannelView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     409 {object} errorJSON "there are as many channels as there may be"
// @Failure     503 {object} errorJSON "no key to encrypt with"
// @Security    BearerAuth
// @x-example   {"kind": "json", "name": "On call", "least_severity": "high", "host_events": true, "settings": {"url": "https://hooks.example.com/platypus"}}
// @Router      /api/v1/admin/alert_channels [post]
func createServerChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body AlertChannelCreateRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.CreateServerChannel.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.CreateAlertChannelRequest]{Of: operations.CreateAlertChannelRequest{Kind: body.Kind, AlertChannelFields: body.AlertChannelFields}})
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// updateServerChannel is for a channel of the whole server.
//
// @Summary     Change an alert channel of the server
// @Description Needs admin:settings. Absent fields stay.
// @Description One that tells of accounts and rights takes a confirmation (see confirm_identity) in the
// @Description header X-Platypus-Confirmation to be turned off, to lose one of these events or to get another address. An access token
// @Description cannot do it. A last message goes to where the channel sent until now.
// @ID          update_server_channel
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       id  path string true "Channel ID"
// @Param       body body operations.AlertChannelFields true "What to change"
// @Success     200 {object} operations.AlertChannelView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing admin:settings, confirmation_required, or an access token (session_required)"
// @Failure     404 {object} errorJSON "no such channel"
// @Failure     409 {object} errorJSON "the stored settings cannot be read: send all of them"
// @Failure     503 {object} errorJSON "no key to encrypt with"
// @Security    BearerAuth
// @x-example   {"least_severity": "critical"}
// @Router      /api/v1/admin/alert_channels/{id} [patch]
func updateServerChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.AlertChannelFields
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.UpdateServerChannel.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.UpdateAlertChannelRequest]{Of: operations.UpdateAlertChannelRequest{ID: c.Param("id"), AlertChannelFields: body}})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// deleteServerChannel is for a channel of the whole server.
//
// @Summary     Delete an alert channel of the server
// @Description Needs admin:settings. Its messages are deleted too, also those not sent yet.
// @Description One that tells of accounts and rights takes a confirmation (see confirm_identity) in the
// @Description header X-Platypus-Confirmation to be deleted. An access token
// @Description cannot do it. A last message goes to where the channel sent until now.
// @ID          delete_server_channel
// @Tags        alerts
// @Produce     json
// @Param       id  path string true "Channel ID"
// @Success     200 {object} operations.DeletedAlertChannel
// @Failure     403 {object} deniedJSON "missing admin:settings, confirmation_required, or an access token (session_required)"
// @Failure     404 {object} errorJSON "no such channel"
// @Security    BearerAuth
// @Router      /api/v1/admin/alert_channels/{id} [delete]
func deleteServerChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.DeleteServerChannel.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.AlertChannelRequest]{Of: operations.AlertChannelRequest{ID: c.Param("id")}})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// listServerChannelDeliveries is for a channel of the whole server.
//
// @Summary     List the messages to an alert channel of the server
// @Description Needs admin:settings. The latest first.
// @ID          list_server_channel_deliveries
// @Tags        alerts
// @Produce     json
// @Param       id  path string true "Channel ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertChannelDeliveriesPage
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     404 {object} errorJSON "no such channel"
// @Security    BearerAuth
// @Router      /api/v1/admin/alert_channels/{id}/deliveries [get]
func listServerChannelDeliveries(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListServerChannelDeliveries.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.ListAlertChannelDeliveriesRequest]{Of: operations.ListAlertChannelDeliveriesRequest{ID: c.Param("id"), ListPage: listPage(c)}})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// testServerChannel is for a channel of the whole server.
//
// @Summary     Send a test message to an alert channel of the server
// @Description Needs admin:settings. It waits for the answer of the receiver.
// @ID          test_server_channel
// @Tags        alerts
// @Produce     json
// @Param       id  path string true "Channel ID"
// @Success     200 {object} operations.AlertChannelTest
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     404 {object} errorJSON "no such channel"
// @Security    BearerAuth
// @Router      /api/v1/admin/alert_channels/{id}/test [post]
func testServerChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.TestServerChannel.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.AlertChannelRequest]{Of: operations.AlertChannelRequest{ID: c.Param("id")}})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// retryServerDelivery is for a channel of the whole server.
//
// @Summary     Send a failed message of the server again
// @Description Needs admin:settings. The message goes out within seconds, with all its attempts.
// @ID          retry_server_delivery
// @Tags        alerts
// @Produce     json
// @Param       id  path string true "Delivery ID"
// @Success     200 {object} operations.RetriedAlertDelivery
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     404 {object} errorJSON "no such delivery"
// @Failure     409 {object} errorJSON "it has not failed, or its channel is off"
// @Security    BearerAuth
// @Router      /api/v1/admin/alert_deliveries/{id}/retry [post]
func retryServerDelivery(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.RetryServerDelivery.Do(c.Request.Context(), restCaller(c), &operations.ServerWide[operations.RetryAlertDeliveryRequest]{Of: operations.RetryAlertDeliveryRequest{ID: c.Param("id")}})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// answerAccountEvents is for all channels of the whole server.
//
// @Summary     Choose whether the server's channels are told of accounts and rights
// @Description Needs admin:settings, and activity:read to turn it on. It answers ask_account_events of the list of the channels, once
// @Description for the server. With on, every channel of the server is told of a new administrator, of a second factor or passkeys that
// @Description somebody else removed, of access tokens with wide rights, of administrators who sign in from a new network and of many
// @Description failed sign-ins. A channel can leave out any of them afterwards.
// @ID          answer_account_events
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       body body operations.AnswerAccountEventsRequest true "The answer"
// @Success     200 {object} operations.AnsweredAccountEvents
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing admin:settings or activity:read"
// @Security    BearerAuth
// @x-example   {"on": true}
// @Router      /api/v1/admin/alert_channels/account_events [post]
func answerAccountEvents(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.AnswerAccountEventsRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			writeUnparsed(c, ops.AnswerAccountEvents.Check(c.Request.Context(), restCaller(c), nil), "invalid body: %s", err)
			return
		}
		res, err := ops.AnswerAccountEvents.Do(c.Request.Context(), restCaller(c), &body)
		writeOpResult(c, http.StatusOK, res, err)
	}
}
