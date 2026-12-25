package cli

import (
	"cmp"
	"fmt"
	"strconv"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type alertCmd struct {
	List alertListCmd `cmd:"" help:"List alerts, the last seen first."`
	Show alertShowCmd `cmd:"" help:"Show one alert."`
	Ack  alertAckCmd  `cmd:"" help:"Acknowledge alerts."`
	Take alertTakeCmd `cmd:"" help:"Say that you work on alerts, or no longer do."`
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
			state := a.State
			if a.State == "open" && a.TakenBy != "" {
				state = "taken by " + cmp.Or(a.TakenByName, a.TakenBy)
			}
			return []string{a.Severity, state, a.Hostname, a.Title, when(time.UnixMilli(a.LastSeenAtMs)), a.ID}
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
	fields := [][]string{
		{"Title", a.Title}, {"Severity", a.Severity}, {"State", a.State}, {"Host", a.Hostname}, {"Detail", a.Detail},
		{"Rule", a.RuleName}, {"Count", strconv.FormatInt(a.Count, 10)},
		{"Opened", when(time.UnixMilli(a.OpenedAtMs))}, {"Last seen", when(time.UnixMilli(a.LastSeenAtMs))},
		{"Taken", when(time.UnixMilli(a.TakenAtMs))}, {"Taken by", cmp.Or(a.TakenByName, a.TakenBy)},
		{"Acknowledged", when(time.UnixMilli(a.AcknowledgedAtMs))}, {"By", cmp.Or(a.AcknowledgedByName, a.AcknowledgedBy)},
		{"Resolved", when(time.UnixMilli(a.ResolvedAtMs))}, {"Reason", a.ResolvedReason}, {"ID", a.ID},
	}
	if a.LastTime != nil {
		fields = append(fields, commentFields("Last time", a.LastTime.Comments)...)
	}
	return showFields(rc, a, append(fields, commentFields("Comment", a.Comments)...))
}

func commentFields(label string, comments []api.AlertCommentView) [][]string {
	out := make([][]string, len(comments))
	for i, c := range comments {
		out[i] = []string{label, fmt.Sprintf("%s, %s: %s", cmp.Or(c.UserName, c.UserID), when(time.UnixMilli(c.CreatedAtMs)), c.Body)}
	}
	return out
}

type alertTakeCmd struct {
	IDs      []string `arg:"" name:"id" help:"IDs of the alerts."`
	Release  bool     `xor:"how" help:"Give them back."`
	TakeOver bool     `xor:"how" help:"Take also those that somebody else has."`
	jsonFlag
	connection
}

func (c *alertTakeCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	if c.Release {
		res, err := client.API().ReleaseAlerts(rc, project, &api.ReleaseAlertsRequest{IDs: c.IDs})
		if err != nil {
			return err
		}
		return showFields(rc, res, [][]string{{"Given back", strconv.Itoa(int(res.Released))}})
	}
	res, err := client.API().TakeAlerts(rc, project, &api.TakeAlertsRequest{IDs: c.IDs, TakeOver: &c.TakeOver})
	if err != nil {
		return err
	}
	fields := [][]string{{"Taken", strconv.Itoa(int(res.Taken))}}
	for _, o := range res.Others {
		fields = append(fields, []string{"Not taken", fmt.Sprintf("%s: %s has it", o.ID, cmp.Or(o.TakenByName, o.TakenBy))})
	}
	return showFields(rc, res, fields)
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
