package cli

import (
	"cmp"
	"strconv"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type alertCmd struct {
	List alertListCmd `cmd:"" help:"List alerts, the last seen first."`
	Show alertShowCmd `cmd:"" help:"Show one alert."`
	Ack  alertAckCmd  `cmd:"" help:"Acknowledge alerts."`
}

const severityHelp = "Only these, separated by commas: critical, high, medium, low, info."

type alertListCmd struct {
	State    string `default:"open" complete:"open,acknowledged,resolved,all" help:"Only these, separated by commas: open, acknowledged, resolved; or all."`
	Severity string `complete:"critical,high,medium,low,info" placeholder:"SEVERITY" help:"${severity}"`
	Host     string `complete:"host" placeholder:"HOST" help:"Only those about this host, by name or ID."`
	jsonFlag
	connection
}

func (c *alertListCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	host, err := hostID(rc, client, c.Host)
	if err != nil {
		return err
	}
	state := c.State
	if state == "all" {
		state = ""
	}
	rows, err := pages(func(cursor string) (*api.AlertsPage, error) {
		return client.API().ListAlerts(rc, project, &api.ListAlertsQuery{
			State: state, Severity: c.Severity, HostID: host, Limit: pageSize, Cursor: cursor,
		})
	}, func(p *api.AlertsPage) []api.AlertView { return p.Alerts })
	if err != nil {
		return err
	}
	return show(rc, rows, "No alerts.", []string{"SEVERITY", "STATE", "HOST", "TITLE", "LAST SEEN", "ID"},
		func(a api.AlertView) []string {
			return []string{a.Severity, a.State, a.Hostname, a.Title, when(time.UnixMilli(a.LastSeenAtMs)), a.ID}
		})
}

type alertShowCmd struct {
	ID string `arg:"" help:"ID of the alert."`
	jsonFlag
	connection
}

func (c *alertShowCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	a, err := client.API().GetAlert(rc, project, c.ID)
	if err != nil {
		return err
	}
	return showFields(rc, a, [][]string{
		{"Title", a.Title}, {"Severity", a.Severity}, {"State", a.State}, {"Host", a.Hostname}, {"Detail", a.Detail},
		{"Rule", a.RuleName}, {"Count", strconv.FormatInt(a.Count, 10)},
		{"Opened", when(time.UnixMilli(a.OpenedAtMs))}, {"Last seen", when(time.UnixMilli(a.LastSeenAtMs))},
		{"Acknowledged", when(time.UnixMilli(a.AcknowledgedAtMs))}, {"By", cmp.Or(a.AcknowledgedByName, a.AcknowledgedBy)},
		{"Resolved", when(time.UnixMilli(a.ResolvedAtMs))}, {"Reason", a.ResolvedReason}, {"ID", a.ID},
	})
}

type alertAckCmd struct {
	IDs []string `arg:"" name:"id" help:"IDs of the alerts."`
	jsonFlag
	connection
}

func (c *alertAckCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	res, err := client.API().AcknowledgeAlerts(rc, project, &api.AlertAcknowledgeRequest{IDs: c.IDs})
	if err != nil {
		return err
	}
	return showFields(rc, res, [][]string{{"Acknowledged", strconv.FormatInt(res.Acknowledged, 10)}})
}
