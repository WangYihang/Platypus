package alerts

import (
	"net/url"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
	"github.com/WangYihang/Platypus/internal/weeklyreport"
)

// message is what one delivery tells, before a channel kind formats it.
type message struct {
	language translate.Language
	delivery string       // "" for a test
	test     *channelTest // nil for all others
	project  *storage.Project
	channel  string                      // its name
	late     string                      // a mail says so when it is
	web      string                      // the project in the web UI
	root     string                      // the list of projects there
	server   bool                        // it is for a channel of the server
	projects map[string]*storage.Project // those it is about, by id
	listed   []storage.NoticedAlert      // up to maxRead
	total    map[string]int
	hosts    []storage.NoticedHost // up to maxRead
	hostsAll storage.HostCounts
	events   []storage.ChannelEvent  // all of them
	details  map[string]*HostDetails // by host, nil when the channel does not want them
	summary  *storage.WeeklySummary  // the message is this and nothing else, nil for others
	brief    bool                    // a summary has only its counts
	report   []byte                  // the PDF that a mail with a summary has, nil without
	digest   weeklyreport.Digest     // what the mail shows of it
	noReport bool                    // it could not be made
	now      time.Time
	zone     *time.Location
	clock    *clock            // of lines
	badOf    map[string]string // what is bad on the hosts that lines name, by id
	// hostsAbout has the hosts when the message is about one or two of them and nothing
	// else, or is nil.
	hostsAbout []hostMessage
	account    *accountMessage // when the message is about one event of an account and nothing else
	template   *hostTemplate   // of the channel, nil for the built-in words
	// forPrograms: no person reads it, so names stay as they are.
	forPrograms bool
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
	case m.test != nil:
		return m.testLink()
	case m.summary != nil:
		return m.web + "/overview", openOverview.In(m.language)
	case len(m.hostsAbout) == 1:
		return m.hostsAbout[0].href, openHost.In(m.language)
	case m.account != nil:
		return m.account.href, viewActivity.In(m.language)
	case m.onlyAccounts():
		return m.activityURL(), viewActivity.In(m.language)
	case m.count() == 1 && len(m.events) == 1:
		return m.eventURL(m.events[0]), openDetails.In(m.language)
	case m.server && len(m.projects) != 1:
		return m.root, openProjects.In(m.language)
	case m.alerts() > 0:
	case m.onOff() > 0:
		return m.web + "/hosts", openHosts.In(m.language)
	case len(m.events) > 0:
		return m.web + "/activity", openActivity.In(m.language)
	}
	return m.web + "/alerts/list", openAlerts.In(m.language)
}

// counted adds an amount to parts, nothing for 0.
func (m message) counted(parts []string, n int, what amount) []string {
	if n == 0 {
		return parts
	}
	return append(parts, what.in(m.language, n))
}

// title counts everything in the message, listed or not.
func (m message) title() string {
	if m.test != nil {
		return m.testTitle()
	}
	if m.summary != nil {
		return m.summaryTitle()
	}
	if len(m.hostsAbout) == 1 {
		return m.hostsAbout[0].title
	}
	if m.account != nil {
		return m.account.title
	}
	name := shorten(m.project.Name, 200, plain)
	if news := m.news(); news != "" {
		return titleIn.In(m.language, news, name)
	}
	return titleDeleted.In(m.language, name)
}

// news counts everything in the message, "" when all of it has been deleted.
func (m message) news() string {
	var parts []string
	parts = m.counted(parts, m.total[storage.AlertEventOpened], newAlerts)
	parts = m.counted(parts, m.total[storage.AlertEventResolved], alertsOver)
	parts = m.counted(parts, m.total[storage.AlertEventTaken], alertsTaken)
	parts = m.counted(parts, m.total[storage.AlertEventReleased], alertsFreed)
	parts = m.counted(parts, m.hostsAll.Offline, hostsOffline)
	parts = m.counted(parts, m.hostsAll.Online, hostsOnline)
	parts = m.countedEvents(parts)
	return strings.Join(parts, comma.In(m.language))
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
	if m.test != nil {
		return shorten(m.testText(), limit, clean)
	}
	if m.summary != nil {
		return m.summaryText(limit, clean)
	}
	if m.hostsAbout != nil {
		return m.aboutText(limit, clean)
	}
	if m.account != nil {
		return shorten(strings.Join(m.account.lines(), "\n"), limit, clean)
	}
	lines, rest := m.told(limit, clean)
	if rest != "" {
		lines = append(lines, line{text: rest})
	}
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.placed()
	}
	return strings.Join(texts, "\n")
}

// told is text without its last line, which says how much is left out.
func (m message) told(limit int, clean func(string) string) (lines []line, rest string) {
	size, told := 0, 0
	for i, l := range m.lines() {
		text, project := clean(l.text), clean(l.project)
		if i == 0 {
			text = shorten(l.text, limit-len(project), clean)
		}
		if i == maxListed || size+len(text)+len(project) > limit {
			break
		}
		lines = append(lines, line{text, l.tells, l.host, project})
		size += len(text) + len(project) + len(dot) + 1
		told += l.tells
	}
	if n := m.count() - told; n > 0 {
		rest = restText.In(m.language, n, m.count())
	}
	return lines, rest
}

// alertPath is the page about an alert: the alerts of its host, or for one
// about no host the script.
func alertPath(a *storage.Alert) string {
	if a.HostID == "" {
		return "/activity/scripts/" + url.PathEscape(ScriptOf(a.Subject))
	}
	return "/alerts/list?host_id=" + url.QueryEscape(a.HostID)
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
	// TakenBy is the name of whoever works on it.
	TakenBy string       `json:"taken_by,omitempty"`
	URL     string       `json:"url"`
	Project *jsonProject `json:"project,omitempty"`
}

// jsonHost is a host that went online or offline.
type jsonHost struct {
	Event string `json:"event"` // "online" or "offline"
	ID    string `json:"id"`
	Name  string `json:"name"`
	// Since is the last contact of a host that is offline.
	Since time.Time `json:"since"`
	// ChangedAt is set when its state is another one by now.
	ChangedAt *time.Time   `json:"changed_at,omitempty"`
	URL       string       `json:"url"`
	Project   *jsonProject `json:"project,omitempty"`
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
	// Project is absent in a channel of the server.
	Project *jsonProject `json:"project,omitempty"`
	URL     string       `json:"url"`
	// Total counts the alerts of the message, of which Alerts has the
	// first ones.
	Total    int         `json:"total"`
	Opened   int         `json:"opened"`
	Resolved int         `json:"resolved"`
	Taken    int         `json:"taken,omitempty"`
	Released int         `json:"released,omitempty"`
	Alerts   []jsonAlert `json:"alerts"`
	// The same for hosts; absent without any.
	HostsOnline  int        `json:"hosts_online,omitempty"`
	HostsOffline int        `json:"hosts_offline,omitempty"`
	Hosts        []jsonHost `json:"hosts,omitempty"`
	// Events are all of the other events in the message.
	Events []jsonEvent `json:"events,omitempty"`

	WeeklySummary *storage.WeeklySummary `json:"weekly_summary,omitempty"`
}

func (m message) json() jsonBody {
	href, _ := m.link()
	b := jsonBody{
		Version: jsonVersion, Event: "alerts", DeliveryID: m.delivery, SentAt: m.now.UTC().Truncate(time.Second), Text: m.title(), URL: href,
		Total: m.alerts(), Opened: m.total[storage.AlertEventOpened], Resolved: m.total[storage.AlertEventResolved],
		Taken: m.total[storage.AlertEventTaken], Released: m.total[storage.AlertEventReleased],
		Alerts:      make([]jsonAlert, len(m.listed)),
		HostsOnline: m.hostsAll.Online, HostsOffline: m.hostsAll.Offline, WeeklySummary: m.summary,
	}
	switch {
	case m.test != nil:
		b.Event = "test"
	case m.summary != nil:
		b.Event = "weekly_summary"
	case m.alerts() > 0:
	case m.onOff() > 0:
		b.Event = "hosts"
	case len(m.events) > 0:
		b.Event = "events"
	}
	for _, e := range m.events {
		v := jsonEvent{ID: e.ID, Event: e.Event, At: time.UnixMilli(e.At).UTC(), URL: m.eventURL(e), Project: m.jsonProjectOf(e.ProjectID), EventData: e.EventData}
		if e.Host != nil {
			v.Host = &jsonEventHost{EventHost: *e.Host}
			if aboutNewHost(e) {
				v.Host.Details = m.details[e.Host.ID]
			}
		}
		b.Events = append(b.Events, v)
	}
	for _, h := range m.hosts {
		v := jsonHost{Event: hostEvent(h), ID: h.ID, Name: h.Name, Since: time.UnixMilli(h.At).UTC(), URL: m.webOf(h.ProjectID) + "/hosts/" + url.PathEscape(h.ID), Project: m.jsonProjectOf(h.ProjectID), Details: m.details[h.ID]}
		if h.ChangedAt > 0 {
			at := time.UnixMilli(h.ChangedAt).UTC()
			v.ChangedAt = &at
		}
		b.Hosts = append(b.Hosts, v)
	}
	if !m.server {
		b.Project = &jsonProject{m.project.ID, m.project.Name}
	}
	for i, a := range m.listed {
		v := &b.Alerts[i]
		*v = jsonAlert{
			ID: a.ID, Event: a.Event, Rule: a.RuleName, Kind: a.Kind, Severity: a.Severity, Title: a.Title, Detail: a.Detail,
			Count: a.Count, OpenedAt: time.UnixMilli(a.OpenedAt).UTC(), LastSeenAt: time.UnixMilli(a.LastSeenAt).UTC(),
			TakenBy: a.TakenByName, URL: m.webOf(a.ProjectID) + alertPath(a.Alert), Project: m.jsonProjectOf(a.ProjectID),
		}
		v.Host.ID, v.Host.Name = a.HostID, a.Hostname
		if a.State == storage.AlertResolved {
			at := time.UnixMilli(a.FinishedAt).UTC()
			v.ResolvedAt, v.ResolvedReason = &at, a.ResolvedReason
		}
	}
	return b
}
