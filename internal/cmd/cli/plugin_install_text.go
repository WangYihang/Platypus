package cli

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

const (
	// maxListing is how long the list of what a plugin asks for may be: nobody
	// reads a longer one here, and its start would be gone from the screen.
	maxListing = 16 << 10
	// lineWidth is where an entry goes on in the next line.
	lineWidth = 100
)

// asks says what a plugin can do with each capability.
var asks = map[pluginbundle.CapabilityID]string{
	pluginbundle.CapLog:       "Write to its log",
	pluginbundle.CapKV:        "Store values of its own on the host",
	pluginbundle.CapSysInfo:   "Read the name, kernel and start time of the host",
	pluginbundle.CapExec:      "Run these commands, with any arguments",
	pluginbundle.CapCommands:  "Run exactly these commands",
	pluginbundle.CapProcess:   "Run these commands with an open input, as a terminal does",
	pluginbundle.CapFSRead:    "Read files here",
	pluginbundle.CapFSWrite:   "Change, create and delete files here",
	pluginbundle.CapNetHTTP:   "Send HTTP requests to",
	pluginbundle.CapNetDial:   "Open TCP connections to",
	pluginbundle.CapNetListen: "Accept TCP connections at",
}

func asksFor(family string) string {
	if text, ok := asks[pluginbundle.CapabilityID(family)]; ok {
		return text
	}
	return "Something that this version of platypus-cli does not know: " + family
}

// listing is a text of which parts are written by a stranger: each goes through
// line, which lets nothing control the terminal and shows where it goes on.
type listing struct{ strings.Builder }

func (l *listing) line(indent int, format string, args ...any) {
	text := []rune(printable(fmt.Sprintf(format, args...)))
	for {
		n := min(len(text), lineWidth-indent)
		if n < len(text) { // after a space, if there is one near the end
			if i := strings.LastIndexByte(string(text[n-20:n]), ' '); i >= 0 {
				n = n - 20 + len([]rune(string(text[n-20 : n])[:i])) + 1
			}
		}
		l.WriteString(strings.Repeat(" ", indent) + string(text[:n]) + "\n")
		if text = text[n:]; len(text) == 0 {
			return
		}
		if indent%2 == 0 {
			indent += 5 // no other line starts there
		}
	}
}

// scope lists what one capability reaches.
func (l *listing) scope(s api.CapabilityScope) {
	entries := slices.Concat(s.Commands, s.Paths, s.Hosts)
	what := asksFor(s.Family)
	if len(entries) > 0 {
		what += ":"
	}
	l.line(2, "%s", what)
	for _, e := range entries {
		l.line(4, "%s", withoutLimit(e))
	}
}

func withoutLimit(entry string) string {
	if entry == "*" {
		return "* (anything, without limit)"
	}
	return entry
}

// text is what the user approves, or an error if it is too long to be read.
func (p *installPlan) text(where string) (string, error) {
	var l listing
	i := p.info
	l.line(0, "%s %s: %s", i.PluginID, i.Version, cut(i.Name, 100))
	if i.Description != "" {
		l.line(2, "%s", cut(i.Description, 300))
	}
	if p.offer.Source == fromServer {
		l.line(2, "It comes with the server.")
	} else {
		l.line(2, "By %s, signed with key %s", cut(i.Author, 100), i.PublisherKeyID)
	}
	if p.notNewest {
		l.line(2, "The newest version is %s. Not all of the hosts can run it.", cut(p.offer.Version, 100))
	}
	l.line(0, "")
	if len(i.Capabilities) == 0 {
		l.line(0, "It asks for nothing.")
	} else {
		l.line(0, "It asks to:")
	}
	for _, s := range i.Capabilities {
		l.scope(s)
	}
	if len(i.SecretFields) > 0 {
		l.line(0, "It can be given secrets of the project in its settings, and read them: %s", strings.Join(i.SecretFields, ", "))
	}
	p.news(&l)
	if l.Len() > maxListing {
		return "", errors.New("nothing was installed: the list of what the plugin asks for is too long to be read here; look at it and install the plugin in the web UI")
	}
	l.line(0, "")
	p.fates(&l, where)
	return l.String(), nil
}

// news says what updates allow that the installed versions may not do, for each
// different addition.
func (p *installPlan) news(l *listing) {
	hosts := map[string][]plannedHost{}
	for _, h := range p.with(update) {
		if d := h.digest(); d != "" {
			hosts[d] = append(hosts[d], h)
		}
	}
	for _, d := range slices.Sorted(maps.Keys(hosts)) {
		change := hosts[d][0].ScopeChange
		l.line(0, "")
		l.line(0, "New against %s on %s:", change.FromVersion, names(hosts[d]))
		if !change.Known {
			l.line(2, "Maybe all of it: the agent does not say what the installed version may do.")
		}
		if change.PublisherChanged {
			l.line(2, "Another publisher: it was signed with key %s, now with %s", change.FromKeyID, change.ToKeyID)
		}
		for _, s := range change.Scopes {
			if slices.Contains(change.AddedFamilies, s.Family) {
				l.scope(s)
			} else if more := change.Widened[s.Family]; len(more) > 0 {
				l.scope(api.CapabilityScope{Family: s.Family, Paths: more})
			}
		}
	}
}

// fates says what becomes of the hosts.
func (p *installPlan) fates(l *listing, where string) {
	l.line(0, "Hosts of %s:", where)
	say := func(hosts []plannedHost, what string) {
		if len(hosts) > 0 {
			l.line(2, "%d %s: %s", len(hosts), what, names(hosts))
		}
	}
	say(p.with(fresh), "new")
	groups := map[string][]plannedHost{}
	add := func(what string, h plannedHost) { groups[what] = append(groups[what], h) }
	for _, h := range p.hosts {
		switch h.fate {
		case update:
			what := "updated from " + h.FromVersion
			if h.FromVersion == p.info.Version {
				what = "with this version, but without all that it asks for"
			}
			add(what, h)
		case present:
			what := "left alone, with version " + h.FromVersion
			if h.WithdrawnReason != "" {
				what += ", which was withdrawn: " + reasonOf(h.WithdrawnReason)
			}
			add(what, h)
		case leftOut:
			add("left out, "+cut(h.why, 200), h)
		}
	}
	for _, what := range slices.Sorted(maps.Keys(groups)) {
		say(groups[what], what)
	}
	say(p.with(offline), "offline, which will fail and can be tried again")
	if cmd := p.replace(); cmd != "" { // in one line, to copy
		l.line(0, "To replace what was withdrawn with %s:", p.info.Version)
		l.WriteString("  " + cmd + "\n")
	}
}
