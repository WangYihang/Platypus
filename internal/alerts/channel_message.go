package alerts

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// message is what one delivery tells, before a channel kind formats it.
type message struct {
	delivery string // "" for a test
	test     bool
	project  *storage.Project
	web      string // the alerts of the project in the web UI
	listed   []storage.NoticedAlert
	total    map[string]int
	now      time.Time
}

func (m message) count() int {
	n := 0
	for _, c := range m.total {
		n += c
	}
	return n
}

// title counts every alert of the message, listed or not.
func (m message) title() string {
	if m.test {
		return "Test message for " + m.project.Name
	}
	var parts []string
	if n := m.total[storage.AlertEventOpened]; n == 1 {
		parts = append(parts, "1 new alert")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d new alerts", n))
	}
	if n := m.total[storage.AlertEventResolved]; n == 1 {
		parts = append(parts, "1 alert is over")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d alerts are over", n))
	}
	if len(parts) == 0 {
		return "Alerts in " + m.project.Name + " that have been deleted since"
	}
	return strings.Join(parts, ", ") + " in " + m.project.Name
}

// text lists the alerts as lines, as many as limit has room for, and says
// how many it leaves out. clean makes a line safe for the format.
func (m message) text(limit int, clean func(string) string) string {
	if m.test {
		return "Alerts of the rules that use this channel arrive here."
	}
	var b strings.Builder
	listed := 0
	for _, a := range m.listed {
		line := clean(alertLine(a, m.count() <= 5))
		if b.Len()+len(line) > limit {
			break
		}
		b.WriteString(line + "\n")
		listed++
	}
	if rest := m.count() - listed; rest > 0 {
		fmt.Fprintf(&b, "and %d more, %d in all\n", rest, m.count())
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func alertLine(a storage.NoticedAlert, detail bool) string {
	label := a.Severity
	if a.Event == storage.AlertEventResolved {
		label = "over"
	}
	line := fmt.Sprintf("[%s] %s: %s", label, a.Hostname, a.Title)
	switch {
	case a.Event == storage.AlertEventResolved && a.ResolvedReason != "":
		line += ". " + a.ResolvedReason
	case detail && a.Detail != "":
		line += ". " + a.Detail
	}
	// Told late, after an outage of the receiver.
	if a.Event == storage.AlertEventOpened && a.State == storage.AlertResolved {
		line += ". It is over since " + time.UnixMilli(a.FinishedAt).UTC().Format("2006-01-02 15:04 UTC") + "."
	}
	return line
}

// jsonAlert is an alert in the JSON of a webhook. Times are RFC 3339.
type jsonAlert struct {
	ID       string `json:"id"`
	Event    string `json:"event"`
	Rule     string `json:"rule"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Host     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"host"`
	Count          int64      `json:"count"`
	OpenedAt       time.Time  `json:"opened_at"`
	LastSeenAt     time.Time  `json:"last_seen_at"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
	ResolvedReason string     `json:"resolved_reason,omitempty"`
	URL            string     `json:"url"`
}

type jsonBody struct {
	Event      string    `json:"event"`
	DeliveryID string    `json:"delivery_id,omitempty"`
	SentAt     time.Time `json:"sent_at"`
	Text       string    `json:"text"`
	Project    struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
	URL string `json:"url"`
	// Total counts the alerts of the message, of which Alerts has the
	// first ones.
	Total    int         `json:"total"`
	Opened   int         `json:"opened"`
	Resolved int         `json:"resolved"`
	Alerts   []jsonAlert `json:"alerts"`
}

func (m message) json() jsonBody {
	b := jsonBody{
		Event: "alerts", DeliveryID: m.delivery, SentAt: m.now.UTC().Truncate(time.Second), Text: m.title(), URL: m.web + "/list",
		Total: m.count(), Opened: m.total[storage.AlertEventOpened], Resolved: m.total[storage.AlertEventResolved],
		Alerts: make([]jsonAlert, len(m.listed)),
	}
	if m.test {
		b.Event = "test"
	}
	b.Project.ID, b.Project.Name = m.project.ID, m.project.Name
	for i, a := range m.listed {
		v := &b.Alerts[i]
		*v = jsonAlert{
			ID: a.ID, Event: a.Event, Rule: a.RuleName, Kind: a.Kind, Severity: a.Severity, Title: a.Title, Detail: a.Detail,
			Count: a.Count, OpenedAt: time.UnixMilli(a.OpenedAt).UTC(), LastSeenAt: time.UnixMilli(a.LastSeenAt).UTC(),
			URL: m.web + "/list?host_id=" + url.QueryEscape(a.HostID),
		}
		v.Host.ID, v.Host.Name = a.HostID, a.Hostname
		if a.State == storage.AlertResolved {
			at := time.UnixMilli(a.FinishedAt).UTC()
			v.ResolvedAt, v.ResolvedReason = &at, a.ResolvedReason
		}
	}
	return b
}
