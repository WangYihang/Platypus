package alerts

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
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
	host  string // when it is about one
}

// lines tell of everything that was read, in its order, which has the most
// severe first.
func (m message) lines() []line {
	m.clock = m.newClock()
	alertHosts := func(a storage.NoticedAlert) (id, name string) { return a.HostID, a.Hostname }
	out := together(m.listed, alertKind, alertHosts,
		func(same []storage.NoticedAlert, hosts []string) string {
			return m.placed(same[0].ProjectID, m.alertsLine(same, hosts))
		},
		func(a storage.NoticedAlert) string { return m.placed(a.ProjectID, m.alertLine(a, m.count() <= 5)) })
	noticed := func(h storage.NoticedHost) (id, name string) { return h.ID, h.Name }
	state := func(h storage.NoticedHost) string { return fmt.Sprint(h.Online, h.ChangedAt > 0, h.ProjectID) }
	out = append(out, together(m.hosts, state, noticed,
		func(same []storage.NoticedHost, hosts []string) string {
			return m.placed(same[0].ProjectID, m.hostsLine(same, hosts))
		},
		func(h storage.NoticedHost) string { return m.placed(h.ProjectID, m.hostLine(h)) })...)
	for _, e := range m.events {
		out = append(out, line{text: m.placed(e.ProjectID, m.eventLine(e)), tells: 1})
	}
	return out
}

// together makes one line of what is of one kind on enough hosts, where the
// first of them is, and a line each of the rest, as of what is about no host.
func together[T any](all []T, kind func(T) string, host func(T) (id, name string), many func(same []T, hosts []string) string, one func(T) string) []line {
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
			_, name := host(v)
			out = append(out, line{one(v), 1, name})
			continue
		}
		told[k] = true
		out = append(out, line{text: many(byKind[k], names), tells: len(byKind[k])})
	}
	return out
}

// someNames is such as "web-01, web-02, web-03 and 9 more".
func (m message) someNames(names []string) string {
	first := strings.Join(names[:min(len(names), maxNamed)], betweens.In(m.language))
	if len(names) <= maxNamed {
		return first
	}
	return andOthers.In(m.language, first, len(names)-maxNamed)
}

// alertKind is the same for alerts that say the same of their hosts: of one
// project, rule, severity and subject, such as a disk or a service.
func alertKind(a storage.NoticedAlert) string {
	key, _ := json.Marshal([]any{a.ProjectID, a.Event, a.RuleID, a.Severity, unmeasured(a.Texts.Title, a.Title), overSince(a), a.TakenBy, unmeasured(a.Texts.ResolvedReason, a.ResolvedReason)})
	return string(key)
}

// overSince: news of an alert that is told so late that it is over.
func overSince(a storage.NoticedAlert) bool {
	return a.Event != storage.AlertEventResolved && a.State == storage.AlertResolved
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
func (m message) alertsLine(same []storage.NoticedAlert, hosts []string) string {
	l, a, n, names := m.language, same[0], len(hosts), m.someNames(hosts)
	ended := a.Event == storage.AlertEventResolved
	wasOffline := len(a.Texts.Title) == 1 && a.Texts.Title[0].Code == "offline"
	back := len(a.Texts.ResolvedReason) == 1 && a.Texts.ResolvedReason[0].Code == "back_online"
	var out string
	switch {
	case wasOffline && ended && back:
		return manyBack.In(l, m.label(a), n, names)
	case wasOffline && !ended:
		out = manyOffline.In(l, m.label(a), n, names)
	default:
		out = manyAlerts.In(l, m.label(a), n, names, m.sameTitle(same))
	}
	out = m.then(out, m.holder(a))
	switch {
	case overSince(a):
		return m.then(out, isOver.In(l))
	case ended && allSame(same, func(a storage.NoticedAlert) string { return a.ResolvedReason }):
		return m.then(out, m.reason(a))
	}
	return out
}

// holder says who works on an alert, "" when that is no news.
func (m message) holder(a storage.NoticedAlert) string {
	on := a.Event == storage.AlertEventTaken || a.Event == storage.AlertEventOpened && a.State == storage.AlertOpen && a.TakenBy != ""
	switch {
	case a.Event == storage.AlertEventReleased:
		return nobodyHas.In(m.language)
	case on && a.TakenByName != "":
		return takenBy.In(m.language, a.TakenByName)
	case on:
		return takenByOne.In(m.language)
	}
	return ""
}

// label is the severity of an alert, or what became of it.
func (m message) label(a storage.NoticedAlert) string {
	switch a.Event {
	case storage.AlertEventResolved:
		return over.In(m.language)
	case storage.AlertEventTaken:
		return taken.In(m.language)
	}
	return severityWord(m.language, a.Severity)
}

func (m message) alertTitle(a storage.NoticedAlert) string {
	return m.clock.local(m.language.Sentences(a.Title, a.Texts.Title))
}

func (m message) reason(a storage.NoticedAlert) string {
	return m.clock.local(m.language.Sentences(a.ResolvedReason, a.Texts.ResolvedReason))
}

// then is line and another sentence, if there is one.
func (m message) then(line, next string) string {
	if next == "" {
		return line
	}
	return strings.TrimRight(line, ".。") + stop.In(m.language) + next
}

// sameTitle has the first title as an example when they differ in a number.
func (m message) sameTitle(same []storage.NoticedAlert) string {
	if allSame(same, func(a storage.NoticedAlert) string { return a.Title }) {
		return m.alertTitle(same[0])
	}
	return suchAs.In(m.language, ruleName(m.language, same[0]), m.alertTitle(same[0]))
}

func allSame(all []storage.NoticedAlert, of func(storage.NoticedAlert) string) bool {
	for _, a := range all {
		if of(a) != of(all[0]) {
			return false
		}
	}
	return true
}

func (m message) onOffWord(isOnline bool) string {
	if isOnline {
		return online.In(m.language)
	}
	return offline.In(m.language)
}

// hostsLine is such as "[offline] 12 hosts: a, b, c and 9 more".
func (m message) hostsLine(same []storage.NoticedHost, hosts []string) string {
	h := same[0]
	named := slices.Clone(hosts)
	for i := range named[:min(len(named), maxNamed)] {
		if bad := m.badOf[same[i].ID]; bad != "" {
			named[i] = inZone.In(m.language, named[i], bad)
		}
	}
	out := manyHosts.In(m.language, m.onOffWord(h.Online), len(hosts), m.someNames(named))
	if h.ChangedAt > 0 { // told late
		out = m.then(out, theyAre.In(m.language, m.onOffWord(!h.Online)))
	}
	return out
}

func (m message) alertLine(a storage.NoticedAlert, detail bool) string {
	line := "[" + m.label(a) + "] "
	if a.HostID != "" {
		line += a.Hostname + colon.In(m.language)
	}
	line += m.alertTitle(a)
	switch {
	case a.Event == storage.AlertEventResolved:
		line = m.then(line, m.reason(a))
	case detail && a.Event == storage.AlertEventOpened:
		line = m.then(line, m.clock.local(m.language.Sentences(a.Detail, a.Texts.Detail)))
	}
	line = m.then(line, m.holder(a))
	if overSince(a) { // told late, after an outage of the receiver
		line = m.then(line, isOverSince.In(m.language, m.clock.at(time.UnixMilli(a.FinishedAt))))
	}
	return line
}

func (m message) hostLine(h storage.NoticedHost) string {
	since := offlineSince
	if h.Online {
		since = onlineSince
	}
	line := since.In(m.language, m.onOffWord(h.Online), h.Name, m.clock.at(time.UnixMilli(h.At)))
	if bad := m.badOf[h.ID]; bad != "" {
		line += comma.In(m.language) + bad
	}
	if h.ChangedAt > 0 { // told late
		line = m.then(line, itIsSince.In(m.language, m.onOffWord(!h.Online), m.clock.at(time.UnixMilli(h.ChangedAt))))
	}
	return line
}
