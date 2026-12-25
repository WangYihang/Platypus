package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// AlertChannelCreateRequest is the body of POST .../alert_channels.
type AlertChannelCreateRequest struct {
	Kind string `json:"kind" enums:"json,slack,feishu,telegram,wecom,dingtalk,email,ntfy,gotify,bark,discord"`
	operations.AlertChannelFields
}

// listAlertChannels lists a project's channels.
//
// @Summary     List alert channels
// @Description Needs alerts:manage. The oldest first, without the values of the settings.
// @ID          list_alert_channels
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertChannelsPage
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing alerts:manage"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_channels [get]
func listAlertChannels(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListAlertChannels.Do(c.Request.Context(), restCaller(c), &operations.ListAlertChannelsRequest{
			Project: c.Param("pid"), ListPage: listPage(c),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// createAlertChannel adds a channel.
//
// @Summary     Create an alert channel
// @Description Needs alerts:manage. Rules send to it once they name it (channel_ids). kind, name and the
// @Description settings of the kind are required; it starts on. The settings are stored encrypted and never
// @Description returned. A URL must be https:// and lead to a public address, or to one that the
// @Description server's operator allowed with --allow-internal-address. A project may have 20.
// @ID          create_alert_channel
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body AlertChannelCreateRequest true "The channel"
// @Success     201 {object} operations.AlertChannelView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing alerts:manage"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "the project has as many channels as it may have"
// @Failure     503 {object} errorJSON "no key to encrypt with"
// @Security    BearerAuth
// @x-example   {"kind": "json", "name": "On call", "settings": {"url": "https://hooks.example.com/platypus"}}
// @Router      /api/v1/projects/{pid}/alert_channels [post]
func createAlertChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body AlertChannelCreateRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.CreateAlertChannel.Do(c.Request.Context(), restCaller(c), &operations.CreateAlertChannelRequest{
			Project: c.Param("pid"), Kind: body.Kind, AlertChannelFields: body.AlertChannelFields,
		})
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// updateAlertChannel changes a channel.
//
// @Summary     Change an alert channel
// @Description Needs alerts:manage. Absent fields and settings stay; an empty setting is removed. Turning a
// @Description channel off gives up the messages that were not sent yet.
// @ID          update_alert_channel
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Channel ID"
// @Param       body body operations.AlertChannelFields true "What to change"
// @Success     200 {object} operations.AlertChannelView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing alerts:manage"
// @Failure     404 {object} errorJSON "no such channel"
// @Failure     409 {object} errorJSON "the stored settings cannot be read: send all of them"
// @Failure     503 {object} errorJSON "no key to encrypt with"
// @Security    BearerAuth
// @x-example   {"name": "On call", "enabled": false}
// @Router      /api/v1/projects/{pid}/alert_channels/{id} [patch]
func updateAlertChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.AlertChannelFields
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.UpdateAlertChannel.Do(c.Request.Context(), restCaller(c), &operations.UpdateAlertChannelRequest{
			Project: c.Param("pid"), ID: c.Param("id"), AlertChannelFields: body,
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// deleteAlertChannel deletes a channel.
//
// @Summary     Delete an alert channel
// @Description Needs alerts:manage. Its messages are deleted too, also those not sent yet.
// @ID          delete_alert_channel
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Channel ID"
// @Success     200 {object} operations.DeletedAlertChannel
// @Failure     403 {object} deniedJSON "missing alerts:manage"
// @Failure     404 {object} errorJSON "no such channel"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_channels/{id} [delete]
func deleteAlertChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.DeleteAlertChannel.Do(c.Request.Context(), restCaller(c), &operations.AlertChannelRequest{
			Project: c.Param("pid"), ID: c.Param("id"),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// listAlertChannelDeliveries lists the messages to a channel.
//
// @Summary     List the messages of an alert channel
// @Description Needs alerts:manage. The latest first, with how many alerts and hosts each told of and
// @Description whether it arrived. What waits to join a message is not in the list.
// @ID          list_alert_channel_deliveries
// @Tags        alerts
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       id     path  string true  "Channel ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertChannelDeliveriesPage
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing alerts:manage"
// @Failure     404 {object} errorJSON "no such channel"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_channels/{id}/deliveries [get]
func listAlertChannelDeliveries(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListAlertChannelDeliveries.Do(c.Request.Context(), restCaller(c), &operations.ListAlertChannelDeliveriesRequest{
			Project: c.Param("pid"), ID: c.Param("id"), ListPage: listPage(c),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// testAlertChannel sends a test message.
//
// @Summary     Test an alert channel
// @Description Needs alerts:manage. Sends one message without alerts and waits for the answer, at most
// @Description 10 seconds. A message that did not arrive is a 200 with ok false and the reason.
// @ID          test_alert_channel
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Channel ID"
// @Success     200 {object} operations.AlertChannelTest
// @Failure     403 {object} deniedJSON "missing alerts:manage"
// @Failure     404 {object} errorJSON "no such channel"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_channels/{id}/test [post]
func testAlertChannel(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.TestAlertChannel.Do(c.Request.Context(), restCaller(c), &operations.AlertChannelRequest{
			Project: c.Param("pid"), ID: c.Param("id"),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// retryAlertDelivery has a failed message sent again.
//
// @Summary     Send a failed alert message again
// @Description Needs alerts:manage. The ids are in the deliveries of an alert. The message goes out
// @Description within seconds, with all its attempts.
// @ID          retry_alert_delivery
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Delivery ID"
// @Success     200 {object} operations.RetriedAlertDelivery
// @Failure     403 {object} deniedJSON "missing alerts:manage"
// @Failure     404 {object} errorJSON "no such delivery"
// @Failure     409 {object} errorJSON "it has not failed, or its channel is off"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_deliveries/{id}/retry [post]
func retryAlertDelivery(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.RetryAlertDelivery.Do(c.Request.Context(), restCaller(c), &operations.RetryAlertDeliveryRequest{
			Project: c.Param("pid"), ID: c.Param("id"),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}
