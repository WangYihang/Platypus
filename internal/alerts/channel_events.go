package alerts

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func (m message) countedEvents(parts []string) []string {
	n := map[string]int{}
	for _, e := range m.events {
		n[e.Event]++
	}
	for _, event := range storage.ChannelEvents {
		parts = m.counted(parts, n[event], eventWords[event].number)
	}
	return parts
}

func (m message) has(event string) bool {
	return slices.ContainsFunc(m.events, func(e storage.ChannelEvent) bool { return e.Event == event })
}

// eventLine is such as "[terminal opened] web-1, by alice, 16:40 (UTC+8)".
func (m message) eventLine(e storage.ChannelEvent) string {
	l := m.language
	var about []string
	if t := e.Task; t != nil {
		about = append(about, l.Word("task_kind", t.Kind, t.Kind)+colon.In(l)+taskResult(l, t.Result))
		for _, state := range storage.BulkStates {
			if n := t.Hosts[state]; n > 0 {
				about = append(about, taskHosts(l, n, state))
			}
		}
	}
	if p := e.Plugin; p != nil {
		about = append(about, p.ID+" "+p.Version)
		if p.FromVersion != "" {
			about = append(about, beforeVersion.In(l, p.FromVersion))
		}
	}
	if t := e.Token; t != nil {
		about = append(about, tokenTypes[t.Type].In(l)+" "+t.ID)
	}
	if i := e.Inspection; i != nil {
		about = m.inspectionWords(about, i)
	}
	if e.Host != nil {
		about = append(about, e.Host.Name)
	}
	if e.Conflict {
		about = append(about, likeAnother.In(l))
	}
	switch {
	case e.Automatic:
		about = append(about, byToken.In(l))
	case e.Actor.Type == "user":
		about = append(about, byUser.In(l, cmp.Or(e.Actor.Name, e.Actor.ID)))
	}
	about = append(slices.DeleteFunc(about, func(s string) bool { return s == "" }), m.clock.at(time.UnixMilli(e.At)))
	return "[" + eventWords[e.Event].label.In(l) + "] " + strings.Join(about, comma.In(l))
}

func (m message) inspectionWords(words []string, i *storage.EventInspection) []string {
	words = append(words, hostsFailed.In(m.language, i.Name, i.HostsFailed, i.Hosts))
	if i.Result == "failed" {
		words = append(words, givenUp.In(m.language))
	}
	return m.counted(m.counted(words, i.NewlyFailed, newlyFailed), i.Fixed, fixedChecks)
}

// eventPath is the page of the project that shows more.
func eventPath(e storage.ChannelEvent) string {
	switch {
	case e.Event == storage.EventHostPending:
		return "/hosts/enrollment/approvals"
	case e.Task != nil:
		return "/activity/tasks/" + url.PathEscape(e.Task.ID)
	case e.Inspection != nil:
		return "/security/inspections/runs/" + url.PathEscape(e.Inspection.RunID)
	case e.Token != nil && e.Token.Type == "install_command":
		return "/hosts/enrollment/install"
	case e.Token != nil:
		return "/hosts/enrollment/tokens"
	case e.Host != nil:
		return "/hosts/" + url.PathEscape(e.Host.ID)
	}
	return "/activity"
}

// jsonEvent is one of the other events, with its fields beside these.
type jsonEvent struct {
	ID      string       `json:"id"`
	Event   string       `json:"event"`
	At      time.Time    `json:"at"`
	URL     string       `json:"url"`
	Project *jsonProject `json:"project,omitempty"`
	storage.EventData
	// Host is in place of that of EventData.
	Host *jsonEventHost `json:"host,omitempty"`
}

type jsonEventHost struct {
	storage.EventHost
	Details *HostDetails `json:"details,omitempty"`
}

// aboutNewHost: a channel that wants details gets them with e.
func aboutNewHost(e storage.ChannelEvent) bool {
	return e.Event == storage.EventHostPending || e.Event == storage.EventHostApproved
}
