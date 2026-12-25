package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// AlertAcknowledgeRequest is the body of an acknowledgement.
type AlertAcknowledgeRequest struct {
	// IDs are 1 to 200 alert ids.
	IDs []string `json:"ids"`
}

// AlertRuleCreateRequest is the body of POST .../alert_rules.
type AlertRuleCreateRequest struct {
	Kind string `json:"kind" enums:"ssh_key_added,login_after_failures,finding_new,login_failures,host_offline,host_indirect,usage_high,disk_filling,host_health,service_failed,backup_problem,vulnerability_new,oom_kill,item_new,file_changed,machine_changed,script_failed"`
	operations.AlertRuleFields
}

// AlertRulePreviewRequest is the body of POST .../alert_rules/preview.
type AlertRulePreviewRequest struct {
	Kind   string              `json:"kind" enums:"ssh_key_added,login_after_failures,finding_new,login_failures,host_offline,host_indirect,usage_high,disk_filling,host_health,service_failed,backup_problem,vulnerability_new,oom_kill,item_new,file_changed,machine_changed,script_failed"`
	Params *alerts.Params      `json:"params,omitempty"`
	Scope  *storage.AlertScope `json:"scope,omitempty"`
}

// AlertsNotifyEvent is the /notify event type pushed when a project's
// alerts or alert rules changed. It names the project only, because
// which alerts a user may see depends on more than hosts:read.
const AlertsNotifyEvent = "alerts_changed"

// AlertsNotifier publishes AlertsNotifyEvent (alerts.Engine.OnChange and
// operations.Hooks.AlertsChanged).
func AlertsNotifier(hub NotifyPublisher) func(projectID string) {
	return func(projectID string) {
		hub.Publish(ProjectScope(projectID), AlertsNotifyEvent, map[string]string{"project_id": projectID})
	}
}

// RegisterV1AlertRoutes mounts the alerts and alert rules. The
// routes only authenticate; the operations authorize.
func RegisterV1AlertRoutes(engine *gin.Engine, rbac *RBAC, changed func(projectID string), channels *alerts.Channels) {
	deps := rbac.deps(nil)
	deps.Channels, deps.Hooks.AlertsChanged = channels, changed
	ops := operations.New(deps)
	registerServerChannels(engine, rbac, ops)
	g := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	g.GET("/alerts", listAlerts(ops))
	g.GET("/alerts/summary", alertsSummary(ops))
	g.POST("/alerts/acknowledge", acknowledgeAlerts(ops))
	g.GET("/alerts/:id", getAlert(ops))
	g.GET("/alert_rules", listAlertRules(ops))
	g.POST("/alert_rules", createAlertRule(ops))
	g.POST("/alert_rules/preview", previewAlertRule(ops))
	g.PATCH("/alert_rules/:id", updateAlertRule(ops))
	g.DELETE("/alert_rules/:id", deleteAlertRule(ops))
	g.GET("/alert_channels", listAlertChannels(ops))
	g.POST("/alert_channels", createAlertChannel(ops))
	g.PATCH("/alert_channels/:id", updateAlertChannel(ops))
	g.DELETE("/alert_channels/:id", deleteAlertChannel(ops))
	g.GET("/alert_channels/:id/deliveries", listAlertChannelDeliveries(ops))
	g.POST("/alert_channels/preview", previewHostMessage(ops))
	g.POST("/alert_channels/:id/test", testAlertChannel(ops))
	g.POST("/alert_deliveries/:id/retry", retryAlertDelivery(ops))
	registerAlertMuteRoutes(g, ops)
	registerAlertPeopleRoutes(g, ops)
}

// queryMs reads an optional time in Unix milliseconds.
func queryMs(c *gin.Context, name string) (int64, error) {
	s := c.Query(name)
	if s == "" {
		return 0, nil
	}
	ms, err := strconv.ParseInt(s, 10, 64)
	if err != nil || ms < 0 {
		return 0, operations.Errorf(apierror.CodeInvalidArgument, "%s must be a time in Unix milliseconds", name)
	}
	return ms, nil
}

// listAlerts lists a project's alerts.
//
// @Summary     List alerts
// @Description The last seen first. Alerts on SSH keys are listed for callers with
// @Description inventory:read, those on logins for callers with inventory:history; others
// @Description are left out.
// @ID          list_alerts
// @Tags        alerts
// @Produce     json
// @Param       pid            path  string true  "Project ID"
// @Param       state          query string false "only these states, separated by commas: open, acknowledged, resolved"
// @Param       severity       query string false "only these severities, separated by commas: critical, high, medium, low, info"
// @Param       kind           query string false "only these kinds, separated by commas: ssh_key_added, login_after_failures, finding_new, login_failures, host_offline, host_indirect, usage_high, disk_filling, host_health, service_failed, backup_problem, vulnerability_new, oom_kill, item_new, file_changed, machine_changed, script_failed"
// @Param       host_id        query string false "only alerts about this host"
// @Param       rule_id        query string false "only alerts of this rule"
// @Param       seen_from_ms   query int    false "last seen at this time or later, Unix milliseconds"
// @Param       seen_before_ms query int    false "last seen before this time, Unix milliseconds"
// @Param       limit          query int    false "page size (default 50, max 200)"
// @Param       cursor         query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertsPage
// @Failure     400 {object} errorJSON "bad filter, limit or cursor"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts [get]
func listAlerts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		from, err := queryMs(c, "seen_from_ms")
		if err != nil {
			writeError(c, err)
			return
		}
		before, err := queryMs(c, "seen_before_ms")
		if err != nil {
			writeError(c, err)
			return
		}
		res, err := ops.ListAlerts.Do(c.Request.Context(), restCaller(c), &operations.ListAlertsRequest{
			Project: c.Param("pid"), State: c.Query("state"), Severity: c.Query("severity"), Kind: c.Query("kind"),
			HostID: c.Query("host_id"), RuleID: c.Query("rule_id"), SeenFromMs: from, SeenBeforeMs: before, ListPage: listPage(c),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// getAlert returns one alert.
//
// @Summary     Get an alert
// @ID          get_alert
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Alert ID"
// @Success     200 {object} operations.AlertView
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such alert, or one of a kind the caller may not read"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts/{id} [get]
func getAlert(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.GetAlert.Do(c.Request.Context(), restCaller(c), &operations.AlertRequest{Project: c.Param("pid"), ID: c.Param("id")})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// alertsSummary counts a project's open alerts.
//
// @Summary     Count open alerts
// @Description By severity, over the kinds the caller may read.
// @ID          alerts_summary
// @x-web-ui    true
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.AlertsSummary
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts/summary [get]
func alertsSummary(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.AlertsSummary.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// acknowledgeAlerts acknowledges alerts.
//
// @Summary     Acknowledge alerts
// @Description Needs alerts:ack. All or none: an id that names no alert of the project, or
// @Description one of a kind the caller may not read, is a 404. Alerts that are not open
// @Description stay as they are and are not counted. Acknowledging finishes an alert about
// @Description something that happened (an SSH key, a login); one about a finding or an
// @Description offline host stays acknowledged until that ends.
// @ID          acknowledge_alerts
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                  true "Project ID"
// @Param       body body AlertAcknowledgeRequest true "1 to 200 alert ids"
// @Success     200 {object} operations.AcknowledgedAlerts
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such alert"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alerts/acknowledge [post]
func acknowledgeAlerts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body AlertAcknowledgeRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.AcknowledgeAlerts.Do(c.Request.Context(), restCaller(c), &operations.AcknowledgeAlertsRequest{
			Project: c.Param("pid"), IDs: body.IDs,
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// listAlertRules lists a project's alert rules.
//
// @Summary     List alert rules
// @Description The built-in rules first, one per kind, then the others by age. Rules on
// @Description SSH keys are listed for callers with inventory:read, those on logins for
// @Description callers with inventory:history.
// @ID          list_alert_rules
// @Tags        alerts
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AlertRulesPage
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_rules [get]
func listAlertRules(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListAlertRules.Do(c.Request.Context(), restCaller(c), &operations.ListAlertRulesRequest{
			Project: c.Param("pid"), ListPage: listPage(c),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// updateAlertRule changes a rule.
//
// @Summary     Change an alert rule
// @Description Needs alerts:manage. Absent fields stay; params and scope are replaced as a
// @Description whole. Turning a rule on never reports what happened before; turning it off
// @Description resolves its active alerts. Other changes leave them as they are.
// @ID          update_alert_rule
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                 true "Project ID"
// @Param       id   path string                 true "Alert rule ID"
// @Param       body body operations.AlertRuleFields true "What to change"
// @Success     200 {object} operations.AlertRuleView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such rule"
// @Security    BearerAuth
// @x-example   {"severity": "high", "params": {"offline_min": 30}}
// @Router      /api/v1/projects/{pid}/alert_rules/{id} [patch]
func updateAlertRule(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.AlertRuleFields
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.UpdateAlertRule.Do(c.Request.Context(), restCaller(c), &operations.UpdateAlertRuleRequest{
			Project: c.Param("pid"), ID: c.Param("id"), AlertRuleFields: body,
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// createAlertRule adds a rule.
//
// @Summary     Create an alert rule
// @Description Needs alerts:manage and the permission to read what the kind watches. What is
// @Description absent is as in the built-in rule of the kind, so a kind whose built-in rule is
// @Description off starts off. A project may have 50 rules.
// @ID          create_alert_rule
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                 true "Project ID"
// @Param       body body AlertRuleCreateRequest true "The rule"
// @Success     201 {object} operations.AlertRuleView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "the project has as many rules as it may have"
// @Security    BearerAuth
// @x-example   {"kind": "host_offline", "name": "Host offline", "severity": "high", "params": {"offline_min": 10}, "scope": {"tag": "env=prod"}}
// @Router      /api/v1/projects/{pid}/alert_rules [post]
func createAlertRule(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body AlertRuleCreateRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.CreateAlertRule.Do(c.Request.Context(), restCaller(c), &operations.CreateAlertRuleRequest{
			Project: c.Param("pid"), Kind: body.Kind, AlertRuleFields: body.AlertRuleFields,
		})
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// previewAlertRule runs a rule on stored data.
//
// @Summary     Preview an alert rule
// @Description Needs alerts:manage and the permission to read what the kind watches. Stores
// @Description nothing. Login rules are run on the last 7 days, over at most 200,000 login
// @Description records (truncated says that there were more). For findings and SSH keys it
// @Description counts what is there now, which is the baseline and opens no alerts.
// @ID          preview_alert_rule
// @x-web-ui    true
// @Tags        alerts
// @Accept      json
// @Produce     json
// @Param       pid  path string                  true "Project ID"
// @Param       body body AlertRulePreviewRequest true "The rule"
// @Success     200 {object} alerts.Preview
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_rules/preview [post]
func previewAlertRule(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body AlertRulePreviewRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.PreviewAlertRule.Do(c.Request.Context(), restCaller(c), &operations.PreviewAlertRuleRequest{
			Project: c.Param("pid"), Kind: body.Kind, Params: body.Params, Scope: body.Scope,
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// deleteAlertRule deletes a rule.
//
// @Summary     Delete an alert rule
// @Description Needs alerts:manage. Its active alerts are resolved; its alerts stay in the
// @Description list. A built-in rule cannot be deleted, only turned off.
// @ID          delete_alert_rule
// @Tags        alerts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Alert rule ID"
// @Success     200 {object} operations.DeletedAlertRule
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such rule"
// @Failure     409 {object} errorJSON "a built-in rule"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/alert_rules/{id} [delete]
func deleteAlertRule(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.DeleteAlertRule.Do(c.Request.Context(), restCaller(c), &operations.AlertRuleRequest{
			Project: c.Param("pid"), ID: c.Param("id"),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}
