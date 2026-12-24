package alerts

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// togetherFrom is from how many hosts on the same thing is one line.
	togetherFrom = 3
	// maxNamed is how many of those hosts the line names.
	maxNamed = 3
)

// line is a line of a message, and how much of what it counts it tells.
type line struct {
	text  string
	tells int
}

// lines tell of everything that was read, in its order, which has the most
// severe first.
func (m message) lines() []line {
	alertHosts := func(a storage.NoticedAlert) (id, name string) { return a.HostID, a.Hostname }
	out := together(m.listed, alertKind, alertHosts, alertsLine, func(a storage.NoticedAlert) string { return alertLine(a, m.count() <= 5) })
	noticed := func(h storage.NoticedHost) (id, name string) { return h.ID, h.Name }
	state := func(h storage.NoticedHost) string { return fmt.Sprint(h.Online, h.ChangedAt > 0) }
	out = append(out, together(m.hosts, state, noticed, hostsLine, hostLine)...)
	for _, e := range m.events {
		out = append(out, line{eventLine(e), 1})
	}
	return out
}

// together makes one line of what is of one kind on enough hosts, where the
// first of them is, and a line each of the rest, as of what is about no host.
func together[T any](all []T, kind func(T) string, host func(T) (id, name string), many func(same []T, hosts int, names string) string, one func(T) string) []line {
	byKind := map[string][]T{}
	for _, v := range all {
		byKind[kind(v)] = append(byKind[kind(v)], v)
	}
	var out []line
	told := map[string]bool{}
	for _, v := range all {
		k := kind(v)
		if told[k] {
			continue
		}
		seen := map[string]bool{}
		var names []string
		for _, s := range byKind[k] {
			if id, name := host(s); id != "" && !seen[id] {
				seen[id] = true
				names = append(names, name)
			}
		}
		if len(names) < togetherFrom {
			out = append(out, line{one(v), 1})
			continue
		}
		told[k] = true
		out = append(out, line{many(byKind[k], len(names), someNames(names)), len(byKind[k])})
	}
	return out
}

// someNames is such as "web-01, web-02, web-03 and 9 more".
func someNames(names []string) string {
	if len(names) <= maxNamed {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:maxNamed], ", "), len(names)-maxNamed)
}

// alertKind is the same for alerts that say the same of their hosts: of one
// rule, severity and subject, such as a disk or a service.
func alertKind(a storage.NoticedAlert) string {
	key, _ := json.Marshal([]any{a.Event, a.RuleID, a.Severity, unmeasured(a.Texts.Title, a.Title), overSince(a), unmeasured(a.Texts.ResolvedReason, a.ResolvedReason)})
	return string(key)
}

// overSince: a new alert that is told so late that it is over.
func overSince(a storage.NoticedAlert) bool {
	return a.Event == storage.AlertEventOpened && a.State == storage.AlertResolved
}

// unmeasured is t without what differs from host to host, or its English
// when an older server stored no t.
func unmeasured(t sentence.Text, english string) any {
	if len(t) == 0 {
		return english
	}
	out := make(sentence.Text, len(t))
	for i, s := range t {
		values := maps.Clone(s.Values)
		delete(values, "percent")
		delete(values, "count")
		out[i] = sentence.Sentence{Code: s.Code, Values: values}
	}
	return out
}

// alertsLine is such as "[high] 5 hosts (a, b, c and 2 more): Disk / fails".
func alertsLine(same []storage.NoticedAlert, hosts int, names string) string {
	a, over := same[0], same[0].Event == storage.AlertEventResolved
	label := a.Severity
	if over {
		label = "over"
	}
	offline := len(a.Texts.Title) == 1 && a.Texts.Title[0].Code == "offline"
	back := len(a.Texts.ResolvedReason) == 1 && a.Texts.ResolvedReason[0].Code == "back_online"
	var out string
	switch {
	case offline && over && back:
		return fmt.Sprintf("[%s] %d hosts back online: %s", label, hosts, names)
	case offline && !over:
		out = fmt.Sprintf("[%s] %d hosts offline: %s", label, hosts, names)
	default:
		out = fmt.Sprintf("[%s] %d hosts (%s): %s", label, hosts, names, sameTitle(same))
	}
	switch {
	case overSince(a):
		out += ". It is over by now."
	case over && a.ResolvedReason != "" && allSame(same, func(a storage.NoticedAlert) string { return a.ResolvedReason }):
		out += ". " + a.ResolvedReason
	}
	return out
}

// sameTitle has the first title as an example when they differ in a number.
func sameTitle(same []storage.NoticedAlert) string {
	if allSame(same, func(a storage.NoticedAlert) string { return a.Title }) {
		return same[0].Title
	}
	return same[0].RuleName + ", such as: " + same[0].Title
}

func allSame(all []storage.NoticedAlert, of func(storage.NoticedAlert) string) bool {
	for _, a := range all {
		if of(a) != of(all[0]) {
			return false
		}
	}
	return true
}

// hostsLine is such as "[offline] 12 hosts: a, b, c and 9 more".
func hostsLine(same []storage.NoticedHost, hosts int, names string) string {
	h := same[0]
	out := fmt.Sprintf("[%s] %d hosts: %s", hostEvent(h), hosts, names)
	if h.ChangedAt > 0 { // told late
		h.Online = !h.Online
		out += ". They are " + hostEvent(h) + " by now."
	}
	return out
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
