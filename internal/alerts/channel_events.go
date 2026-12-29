package alerts

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func (m message) countedEvents(parts []string) []string {
	n := map[string]int{}
	for _, e := range m.events {
		if e.Account == nil {
			n[e.Event]++
		}
	}
	parts = m.counted(parts, m.accounts(), accountEvents)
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
	label, about := eventWords[e.Event].label.In(m.language), []string(nil)
	if e.Account != nil {
		label, about = m.accountLine(e)
	} else {
		about = m.eventWords(e)
	}
	about = append(slices.DeleteFunc(about, func(s string) bool { return s == "" }), m.clock.at(time.UnixMilli(e.At)))
	return "[" + label + "] " + strings.Join(about, comma.In(m.language))
}

// eventWords is what e is about and who did it.
func (m message) eventWords(e storage.ChannelEvent) (about []string) {
	l := m.language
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
	if d := e.Disk; d != nil {
		about = append(about, diskRoom.In(l, d.Path, size(d.FreeBytes), size(d.TotalBytes)))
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
	return about
}

func (m message) inspectionWords(words []string, i *storage.EventInspection) []string {
	words = append(words, hostsFailed.In(m.language, i.Name, i.HostsFailed, i.Hosts))
	if i.Result == "failed" {
		words = append(words, givenUp.In(m.language))
	}
	return m.counted(m.counted(words, i.NewlyFailed, newlyFailed), i.Fixed, fixedChecks)
}

// size is such as "1.2 GB".
func size(bytes uint64) string {
	if bytes < 1<<30 {
		return fmt.Sprintf("%d MB", bytes>>20)
	}
	return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30))
}

// eventURL is the page of the web UI that shows more.
func (m message) eventURL(e storage.ChannelEvent) string {
	if e.Account != nil {
		return m.entryURL(e.Account)
	}
	if e.Disk != nil {
		return strings.TrimSuffix(m.root, "/projects") + "/admin/server"
	}
	return m.webOf(e.ProjectID) + eventPath(e)
}

// eventPath is that page in the project.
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
