package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// AlertWebhookCreateRequest is the body of POST .../alert_webhooks.
type AlertWebhookCreateRequest struct {
	Format string `json:"format" enums:"generic,slack,feishu"`
	operations.AlertWebhookFields
}

// listAlertWebhooks lists a project's webhooks.
//
// @Summary     List alert webhooks
// @Description Needs alerts:manage. The oldest first. Only the host of a URL is shown.
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertWebhooksPage
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_webhooks [get]
func listAlertWebhooks(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListAlertWebhooks.Do(c.Request.Context(), restCaller(c), &operations.ListAlertWebhooksRequest{
			Project: c.Param("pid"), ListPage: listPage(c),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// createAlertWebhook adds a webhook.
//
// @Summary     Create an alert webhook
// @Description Needs alerts:manage. Rules send to it once they name it (webhook_ids). name and url are
// @Description required; it starts on. The URL and the signing key are stored encrypted and never
// @Description returned. The URL must be https:// and lead to a public address, or to one that the
// @Description server's operator allowed with --alert-webhook-allow. A project may have 20.
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body AlertWebhookCreateRequest true "The webhook"
// @Success     201 {object} operations.AlertWebhookView
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string
// @Failure     409 {object} map[string]string "the project has as many webhooks as it may have"
// @Failure     503 {object} map[string]string "no key to encrypt with"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_webhooks [post]
func createAlertWebhook(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body AlertWebhookCreateRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
			return
		}
		res, err := ops.CreateAlertWebhook.Do(c.Request.Context(), restCaller(c), &operations.CreateAlertWebhookRequest{
			Project: c.Param("pid"), Format: body.Format, AlertWebhookFields: body.AlertWebhookFields,
		})
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// updateAlertWebhook changes a webhook.
//
// @Summary     Change an alert webhook
// @Description Needs alerts:manage. Absent fields stay; an empty signing_key removes it. Turning a
// @Description webhook off gives up the messages that were not sent yet.
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Webhook ID"
// @Param       body body operations.AlertWebhookFields true "What to change"
// @Success     200 {object} operations.AlertWebhookView
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_webhooks/{id} [patch]
func updateAlertWebhook(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.AlertWebhookFields
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
			return
		}
		res, err := ops.UpdateAlertWebhook.Do(c.Request.Context(), restCaller(c), &operations.UpdateAlertWebhookRequest{
			Project: c.Param("pid"), ID: c.Param("id"), AlertWebhookFields: body,
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// deleteAlertWebhook deletes a webhook.
//
// @Summary     Delete an alert webhook
// @Description Needs alerts:manage. Its messages are deleted too, also those not sent yet.
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Webhook ID"
// @Success     200 {object} operations.DeletedAlertWebhook
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_webhooks/{id} [delete]
func deleteAlertWebhook(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.DeleteAlertWebhook.Do(c.Request.Context(), restCaller(c), &operations.AlertWebhookRequest{
			Project: c.Param("pid"), ID: c.Param("id"),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// testAlertWebhook sends a test message.
//
// @Summary     Test an alert webhook
// @Description Needs alerts:manage. Sends one message without alerts and waits for the answer, at most
// @Description 10 seconds. A message that did not arrive is a 200 with ok false and the reason.
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Webhook ID"
// @Success     200 {object} operations.AlertWebhookTest
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_webhooks/{id}/test [post]
func testAlertWebhook(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.TestAlertWebhook.Do(c.Request.Context(), restCaller(c), &operations.AlertWebhookRequest{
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
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Delivery ID"
// @Success     200 {object} operations.RetriedAlertDelivery
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Failure     409 {object} map[string]string "it has not failed, or its webhook is off"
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
