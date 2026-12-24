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
	channel  string // its name
	late     string // a mail says so when it is
	web      string // the project in the web UI
	listed   []storage.NoticedAlert
	total    map[string]int
	hosts    []storage.NoticedHost
	hostsAll storage.HostCounts
	events   []storage.ChannelEvent  // all of them
	details  map[string]*HostDetails // by host, nil when the channel does not want them
	now      time.Time
}

// alerts counts the alerts of the message, listed or not.
func (m message) alerts() int {
	n := 0
	for _, c := range m.total {
		n += c
	}
	return n
}

// onOff counts the hosts that went online or offline.
func (m message) onOff() int { return m.hostsAll.Online + m.hostsAll.Offline }

// count is alerts, and the hosts and other events beside them.
func (m message) count() int { return m.alerts() + m.onOff() + len(m.events) }

// link is the page of the web UI that shows more, and its label.
func (m message) link() (href, label string) {
	switch {
	case m.alerts() > 0:
	case m.onOff() > 0:
		return m.web + "/hosts", "Open hosts"
	case len(m.events) == 1:
		return m.web + eventPath(m.events[0]), "Open details"
	case len(m.events) > 0:
		return m.web + "/activity", "Open activity"
	}
	return m.web + "/alerts/list", "Open alerts"
}

// counted is "1 one", "2 many" or, for 0, nothing.
func counted(parts []string, n int, one, many string) []string {
	switch n {
	case 0:
		return parts
	case 1:
		return append(parts, "1 "+one)
	}
	return append(parts, fmt.Sprintf("%d %s", n, many))
}

// title counts everything in the message, listed or not.
func (m message) title() string {
	name := shorten(m.project.Name, 200, plain)
	if m.test {
		return "Test message for " + name
	}
	var parts []string
	parts = counted(parts, m.total[storage.AlertEventOpened], "new alert", "new alerts")
	parts = counted(parts, m.total[storage.AlertEventResolved], "alert is over", "alerts are over")
	parts = counted(parts, m.hostsAll.Offline, "host went offline", "hosts went offline")
	parts = counted(parts, m.hostsAll.Online, "host came online", "hosts came online")
	parts = countedEvents(parts, m.events)
	if len(parts) == 0 {
		return "Alerts in " + name + " that have been deleted since"
	}
	return strings.Join(parts, ", ") + " in " + name
}

func plain(s string) string { return s }

// shorten returns clean(s), which it cuts to at most limit bytes and ends
// with "…" when it is longer.
func shorten(s string, limit int, clean func(string) string) string {
	out := clean(s)
	for runes := []rune(s); len(out) > limit && len(runes) > 0; {
		runes = runes[:len(runes)*9/10]
		out = clean(string(runes)) + "…"
	}
	return out
}

// text lists the alerts, hosts and events as lines, as many as limit has room for, and says
// how many it leaves out. A line that is too long on its own is cut. clean makes a line safe for the format.
func (m message) text(limit int, clean func(string) string) string {
	if m.test {
		return "What this channel is told arrives here."
	}
	var b strings.Builder
	lines := make([]string, 0, len(m.listed)+len(m.hosts)+len(m.events))
	for _, a := range m.listed {
		lines = append(lines, alertLine(a, m.count() <= 5))
	}
	for _, h := range m.hosts {
		lines = append(lines, hostLine(h))
	}
	for _, e := range m.events {
		lines = append(lines, eventLine(e))
	}
	listed := 0
	for _, line := range lines {
		line = clean(line)
		if listed == 0 {
			line = shorten(lines[0], limit, clean)
		}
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

// alertPath is the page about an alert: the alerts of its host, or for one
// about no host the script.
func alertPath(a *storage.Alert) string {
	if a.HostID == "" {
		return "/activity/scripts/" + url.PathEscape(a.Subject)
	}
	return "/alerts/list?host_id=" + url.QueryEscape(a.HostID)
}

func alertLine(a storage.NoticedAlert, detail bool) string {
	label := a.Severity
	if a.Event == storage.AlertEventResolved {
		label = "over"
	}
	line := fmt.Sprintf("[%s] ", label)
	if a.HostID != "" {
		line += a.Hostname + ": "
	}
	line += a.Title
	switch {
	case a.Event == storage.AlertEventResolved && a.ResolvedReason != "":
		line += ". " + a.ResolvedReason
	case detail && a.Detail != "":
		line += ". " + a.Detail
	}
	// Told late, after an outage of the receiver.
	if a.Event == storage.AlertEventOpened && a.State == storage.AlertResolved {
		line += ". It is over since " + utc(time.UnixMilli(a.FinishedAt)) + "."
	}
	return line
}

func hostLine(h storage.NoticedHost) string {
	line := fmt.Sprintf("[%s] %s", hostEvent(h), h.Name)
	since, now := "since ", "offline"
	if !h.Online {
		since, now = "last seen ", "online"
	}
	line += ": " + since + utc(time.UnixMilli(h.At))
	if h.ChangedAt > 0 { // told late
		line += ". It is " + now + " since " + utc(time.UnixMilli(h.ChangedAt)) + "."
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
	// Host is empty for an alert about no host.
	Host struct {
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

// jsonHost is a host that went online or offline.
type jsonHost struct {
	Event string `json:"event"` // "online" or "offline"
	ID    string `json:"id"`
	Name  string `json:"name"`
	// Since is the last contact of a host that is offline.
	Since time.Time `json:"since"`
	// ChangedAt is set when its state is another one by now.
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	URL       string     `json:"url"`
	// Details are absent unless the channel wants them.
	Details *HostDetails `json:"details,omitempty"`
}

// jsonVersion is raised when a field goes away or means something else,
// not when one is added.
const jsonVersion = 1

type jsonBody struct {
	Version    int       `json:"version"`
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
	// The same for hosts; absent without any.
	HostsOnline  int        `json:"hosts_online,omitempty"`
	HostsOffline int        `json:"hosts_offline,omitempty"`
	Hosts        []jsonHost `json:"hosts,omitempty"`
	// Events are all of the other events in the message.
	Events []jsonEvent `json:"events,omitempty"`
}

func (m message) json() jsonBody {
	href, _ := m.link()
	b := jsonBody{
		Version: jsonVersion, Event: "alerts", DeliveryID: m.delivery, SentAt: m.now.UTC().Truncate(time.Second), Text: m.title(), URL: href,
		Total: m.alerts(), Opened: m.total[storage.AlertEventOpened], Resolved: m.total[storage.AlertEventResolved],
		Alerts:      make([]jsonAlert, len(m.listed)),
		HostsOnline: m.hostsAll.Online, HostsOffline: m.hostsAll.Offline,
	}
	switch {
	case m.test:
		b.Event = "test"
	case m.alerts() > 0:
	case m.onOff() > 0:
		b.Event = "hosts"
	case len(m.events) > 0:
		b.Event = "events"
	}
	for _, e := range m.events {
		v := jsonEvent{ID: e.ID, Event: e.Event, At: time.UnixMilli(e.At).UTC(), URL: m.web + eventPath(e), EventData: e.EventData}
		if e.Host != nil {
			v.Host = &jsonEventHost{EventHost: *e.Host}
			if aboutNewHost(e) {
				v.Host.Details = m.details[e.Host.ID]
			}
		}
		b.Events = append(b.Events, v)
	}
	for _, h := range m.hosts {
		v := jsonHost{Event: hostEvent(h), ID: h.ID, Name: h.Name, Since: time.UnixMilli(h.At).UTC(), URL: m.web + "/hosts/" + url.PathEscape(h.ID), Details: m.details[h.ID]}
		if h.ChangedAt > 0 {
			at := time.UnixMilli(h.ChangedAt).UTC()
			v.ChangedAt = &at
		}
		b.Hosts = append(b.Hosts, v)
	}
	b.Project.ID, b.Project.Name = m.project.ID, m.project.Name
	for i, a := range m.listed {
		v := &b.Alerts[i]
		*v = jsonAlert{
			ID: a.ID, Event: a.Event, Rule: a.RuleName, Kind: a.Kind, Severity: a.Severity, Title: a.Title, Detail: a.Detail,
			Count: a.Count, OpenedAt: time.UnixMilli(a.OpenedAt).UTC(), LastSeenAt: time.UnixMilli(a.LastSeenAt).UTC(),
			URL: m.web + alertPath(a.Alert),
		}
		v.Host.ID, v.Host.Name = a.HostID, a.Hostname
		if a.State == storage.AlertResolved {
			at := time.UnixMilli(a.FinishedAt).UTC()
			v.ResolvedAt, v.ResolvedReason = &at, a.ResolvedReason
		}
	}
	return b
}
