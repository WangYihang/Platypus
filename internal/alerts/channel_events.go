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

// eventWords say what happened, for one and for many.
var eventWords = map[string][2]string{
	storage.EventHostPending:            {"host waits for approval", "hosts wait for approval"},
	storage.EventHostApproved:           {"host approved", "hosts approved"},
	storage.EventBulkTaskEnded:          {"bulk task ended", "bulk tasks ended"},
	storage.EventTerminalOpened:         {"terminal opened", "terminals opened"},
	storage.EventPluginInstalled:        {"plugin installed", "plugins installed"},
	storage.EventPluginUpgraded:         {"plugin upgraded", "plugins upgraded"},
	storage.EventEnrollmentTokenCreated: {"enrollment token created", "enrollment tokens created"},
	storage.EventInspectionEnded:        {"inspection ended", "inspections ended"},
}

func countedEvents(parts []string, events []storage.ChannelEvent) []string {
	n := map[string]int{}
	for _, e := range events {
		n[e.Event]++
	}
	for _, event := range storage.ChannelEvents {
		parts = counted(parts, n[event], eventWords[event][0], eventWords[event][1])
	}
	return parts
}

func (m message) has(event string) bool {
	return slices.ContainsFunc(m.events, func(e storage.ChannelEvent) bool { return e.Event == event })
}

// eventLine is such as "[terminal opened] web-1, by alice, 2026-12-22 16:40 UTC".
func eventLine(e storage.ChannelEvent) string {
	var about []string
	if t := e.Task; t != nil {
		counts := make([]string, 0, len(t.Hosts))
		for _, state := range storage.BulkStates {
			if n := t.Hosts[state]; n > 0 {
				counts = append(counts, fmt.Sprintf("%d %s", n, state))
			}
		}
		about = append(about, t.Kind+": "+t.Result, strings.Join(counts, ", "))
	}
	if p := e.Plugin; p != nil {
		about = append(about, p.ID+" "+p.Version)
		if p.FromVersion != "" {
			about = append(about, "before "+p.FromVersion)
		}
	}
	if e.Token != nil {
		about = append(about, strings.ReplaceAll(e.Token.Type, "_", " ")+" "+e.Token.ID)
	}
	if i := e.Inspection; i != nil {
		about = append(about, inspectionWords(i)...)
	}
	if e.Host != nil {
		about = append(about, e.Host.Name)
	}
	if e.Conflict {
		about = append(about, "looks like a host that exists")
	}
	switch {
	case e.Automatic:
		about = append(about, "by its token")
	case e.Actor.Type == "user":
		about = append(about, "by "+cmp.Or(e.Actor.Name, e.Actor.ID))
	}
	about = append(slices.DeleteFunc(about, func(s string) bool { return s == "" }), utc(time.UnixMilli(e.At)))
	return "[" + eventWords[e.Event][0] + "] " + strings.Join(about, ", ")
}

func inspectionWords(i *storage.EventInspection) []string {
	words := []string{fmt.Sprintf("%s: %d of %d hosts failed", i.Name, i.HostsFailed, i.Hosts)}
	if i.Result == "failed" {
		words = append(words, "given up before the last host")
	}
	words = counted(words, i.NewlyFailed, "check newly failed", "checks newly failed")
	return counted(words, i.Fixed, "fixed", "fixed")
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
	ID    string    `json:"id"`
	Event string    `json:"event"`
	At    time.Time `json:"at"`
	URL   string    `json:"url"`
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
