package alerts

import (
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// Tester is who has a test sent.
type Tester struct {
	// Name is "" when it is not to be told.
	Name string
	// Kinds are those of the rules they may read. Of others the test says only
	// how many there are.
	Kinds []string
}

// channelTest is what a test message tells: who sent it, and what the channel
// receives.
type channelTest struct {
	by      Tester
	channel *storage.AlertChannel
	rules   []*storage.AlertRule // that are on and name the channel
}

const (
	// namedInTest is how many rules, and how many events, a test names.
	namedInTest = 3
	// ruleInTest is how many characters a test has of the name of a rule, so
	// that all of it fits into the shortest message, that of WeCom.
	ruleInTest = 40
)

func (m message) testTitle() string {
	if !m.test.channel.Enabled {
		return titleTestOff.In(m.language, value(m.channel))
	}
	return titleTest.In(m.language, value(m.channel))
}

// testLink is the page that has the channel.
func (m message) testLink() (href, label string) {
	if m.server {
		return strings.TrimSuffix(m.root, "/projects") + "/admin/channels", openChannels.In(m.language)
	}
	return m.web + "/alerts/channels", openChannels.In(m.language)
}

func (m message) testText() string {
	l, by, channel := m.language, "", thisChannel.In(m.language)
	if m.test.by.Name != "" {
		by = testBy.In(l, value(m.test.by.Name))
	}
	if !m.server {
		channel = channelOf.In(l, value(m.project.Name))
	}
	told := m.receives()
	switch {
	case !m.test.channel.Enabled:
		return by + channelOff.In(l)
	case len(told) > 0:
		return by + channelTold.In(l, channel, strings.Join(told, betweens.In(l)))
	case m.server:
		return by + serverChannelIdle.In(l, channel)
	}
	return by + channelIdle.In(l, channel)
}

// receives names what the channel is told of.
func (m message) receives() []string {
	l, ch := m.language, m.test.channel
	var out []string
	if ch.HostEvents {
		out = append(out, hostsOnOff.In(l))
	}
	var events []string
	if m.server && slices.ContainsFunc(storage.AccountEvents, func(e string) bool { return slices.Contains(ch.Events, e) }) {
		out = append(out, accountsWord.In(l))
	}
	for _, e := range storage.ChannelEvents {
		if slices.Contains(ch.Events, e) && !slices.Contains(storage.AccountEvents, e) && (m.server || !storage.ServerEvent(e)) {
			events = append(events, eventWords[e].label.In(l))
		}
	}
	if n := len(events); n > namedInTest {
		events = []string{otherEvents.In(l, n, strings.Join(events[:namedInTest], betweens.In(l)))}
	}
	out = append(out, events...)
	if ch.Summary.Every != "" {
		out = append(out, theSummary.In(l))
	}
	alerts := testRules(l, m.test)
	if m.server {
		alerts = testSeverity(l, ch.LeastSeverity)
	}
	if alerts != "" {
		out = append(out, alerts)
	}
	return out
}

func testSeverity(l translate.Language, least string) string {
	switch least {
	case "":
		return ""
	case storage.SeverityCritical:
		return alertsOnly.In(l, severityWord(l, least))
	case storage.SeverityInfo:
		return alertsAll.In(l)
	}
	return alertsFrom.In(l, severityWord(l, least))
}

func testRules(l translate.Language, t *channelTest) string {
	var names []string
	for _, r := range t.rules {
		if len(names) < namedInTest && slices.Contains(t.by.Kinds, r.Kind) {
			names = append(names, quoted.In(l, oneLine(ruleWord(l, r.Kind, r.Name), ruleInTest)))
		}
	}
	all := strings.Join(names, betweenQuoted.In(l))
	switch n := len(t.rules); {
	case n == 0:
		return ""
	case len(names) == 0:
		return alertsOfSome.in(l, n)
	case n > len(names):
		return alertsOfMore.In(l, all, n-len(names), n)
	case n == 1:
		return alertsOfRule.In(l, all)
	}
	return alertsOfRules.In(l, all)
}
