package alerts

import (
	"fmt"
	"strings"
)

// aboutText is m.hostsAbout as lines without markup, with a title each when
// there are two.
func (m message) aboutText(limit int, clean func(string) string) string {
	if m.brief {
		return fitText(m.hostsAbout, limit, func(hosts []hostMessage) string { return aboutBrief(hosts, clean) })
	}
	return fitText(m.hostsAbout, limit, func(hosts []hostMessage) string {
		var parts []string
		for _, h := range hosts {
			if len(hosts) > 1 {
				parts = append(parts, clean(h.title)+"\n"+clean(h.top))
			} else {
				parts = append(parts, clean(h.top))
			}
			if h.own != nil {
				parts = append(parts, writeOwn(h.own, clean, plain))
			}
			parts = append(parts, h.sections(clean, func(g factGroup) string {
				lines := []string{clean(g.title)}
				for _, r := range g.rows {
					lines = append(lines, clean(r.label+colon.In(m.language)+r.plain()))
				}
				return strings.Join(lines, "\n")
			})...)
		}
		return strings.Join(parts, "\n\n")
	})
}

// sections are the parts of h below its first line, with what is bad on
// lines of its own.
func (h hostMessage) sections(clean func(string) string, group func(factGroup) string) []string {
	var out []string
	if h.lead != "" {
		out = append(out, clean(h.lead))
	}
	if len(h.bad) > 0 {
		out = append(out, "• "+strings.Join(cleanAll(h.bad, clean), "\n• "))
	}
	for _, g := range h.groups {
		out = append(out, group(g))
	}
	return out
}

func cleanAll(texts []string, clean func(string) string) []string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = clean(t)
	}
	return out
}

// plain is the fact without its bar.
func (r factRow) plain() string {
	if !r.usage {
		return r.text
	}
	if r.text == "" {
		return fmt.Sprintf("%d%%", r.percent)
	}
	return fmt.Sprintf("%d%%", r.percent) + dot + r.text
}

// aboutBrief has two lines a host for a phone: what is bad or changed, and
// since when. A tap shows the rest.
func aboutBrief(hosts []hostMessage, clean func(string) string) string {
	var lines []string
	for _, h := range hosts {
		if len(hosts) > 1 {
			lines = append(lines, clean(h.title))
		}
		if h.own != nil {
			lines = append(lines, writeOwn(h.own, clean, plain))
		}
		if len(h.brief) > 0 {
			lines = append(lines, clean(strings.Join(h.brief, dot)))
		}
		lines = append(lines, clean(h.top))
	}
	return strings.Join(lines, "\n")
}
