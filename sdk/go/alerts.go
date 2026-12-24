package platypus

import (
	"context"
	"iter"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// AlertFilter chooses alerts. An alert must match all that is set. State and
// Severity may be several with commas.
type AlertFilter struct {
	State    string // open, acknowledged or resolved
	Severity string // critical, high, medium, low or info
	Host     string // by name or ID
}

// Alert is something that a rule of the project noticed on a host.
type Alert struct {
	ID       string
	Kind     string
	Severity string
	State    string
	// Host is the name it had when the alert opened.
	Host, HostID     string
	Title, Detail    string
	Count            int // how often it happened
	Opened, LastSeen time.Time
}

func newAlert(a *api.AlertView) *Alert {
	return &Alert{
		ID: a.ID, Kind: a.Kind, Severity: a.Severity, State: a.State, Host: a.Hostname, HostID: a.HostID,
		Title: a.Title, Detail: a.Detail, Count: int(a.Count),
		Opened: time.UnixMilli(a.OpenedAtMs), LastSeen: time.UnixMilli(a.LastSeenAtMs),
	}
}

// Alerts are the alerts that match f, the last seen first. After an error
// there is no more.
func (c *Client) Alerts(ctx context.Context, f AlertFilter) iter.Seq2[*Alert, error] {
	return func(yield func(*Alert, error) bool) {
		host, err := c.hostID(ctx, f.Host)
		if err != nil {
			yield(nil, err)
			return
		}
		rows := list(ctx, c, func(project, cursor string) (*api.AlertsPage, error) {
			return c.api.ListAlerts(ctx, project, &api.ListAlertsQuery{
				State: f.State, Severity: f.Severity, HostID: host, Limit: pageSize, Cursor: cursor,
			})
		}, func(p *api.AlertsPage) []api.AlertView { return p.Alerts })
		convert(rows, newAlert)(yield)
	}
}

// Acknowledge marks open alerts as seen. Without any it does nothing.
func (c *Client) Acknowledge(ctx context.Context, alerts ...*Alert) error {
	if len(alerts) == 0 {
		return nil
	}
	project, err := c.ProjectID(ctx)
	if err != nil {
		return err
	}
	for some := range slices.Chunk(alerts, pageSize) {
		ids := make([]string, len(some))
		for i, a := range some {
			ids[i] = a.ID
		}
		if _, err := c.api.AcknowledgeAlerts(ctx, project, &api.AlertAcknowledgeRequest{IDs: ids}); err != nil {
			return err
		}
	}
	return nil
}
