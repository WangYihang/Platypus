package alerts

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/notify"
)

// aboutFeishu is m.hostsAbout as a card.
func (m message) aboutFeishu() notify.FeishuCard {
	card := notify.FeishuCard{Title: m.title(), Colour: "green"}
	for _, h := range m.hostsAbout {
		if !h.online {
			card.Colour = "red"
		}
	}
	const between = "\n\n" // no text of a host has it
	text := fitText(m.hostsAbout, feishuText, func(hosts []hostMessage) string {
		var parts []string
		for _, h := range hosts {
			if len(hosts) > 1 {
				parts = append(parts, "**"+notify.FeishuEscape(h.title)+"**\n"+feishuGrey(h.top))
			} else {
				parts = append(parts, feishuGrey(h.top))
			}
			parts = append(parts, h.feishu()...)
		}
		return strings.Join(parts, between)
	})
	card.Sections = strings.Split(text, between)
	href, label := m.link()
	card.Buttons = []notify.FeishuLink{{Text: label, URL: href}}
	if len(m.hostsAbout) == 1 && m.hostsAbout[0].alertsHref != "" {
		card.Buttons = append(card.Buttons, notify.FeishuLink{Text: openAlerts.In(m.language), URL: m.hostsAbout[0].alertsHref})
	}
	return card
}

// feishu has the sections of a host below its first one.
func (h hostMessage) feishu() []string {
	var parts []string
	if h.own != nil {
		parts = append(parts, writeOwn(h.own, notify.FeishuEscape, func(href string) string { return "[" + notify.FeishuEscape(href) + "](" + href + ")" }))
	}
	if h.lead != "" {
		parts = append(parts, "**"+notify.FeishuEscape(h.lead)+"**")
	}
	if len(h.bad) > 0 {
		const spot = "<font color='red'>●</font> "
		parts = append(parts, spot+strings.Join(cleanAll(h.bad, notify.FeishuEscape), "\n"+spot))
	}
	for _, g := range h.groups {
		parts = append(parts, feishuGroup(g))
	}
	return parts
}

func feishuGrey(s string) string {
	return "<font color='grey'>" + notify.FeishuEscape(s) + "</font>"
}

func feishuGroup(g factGroup) string {
	lines := []string{"**" + notify.FeishuEscape(g.title) + "**"}
	for _, r := range g.rows {
		line := feishuGrey(r.label) + "  "
		if r.usage {
			n := r.bar()
			filled, percent := strings.Repeat("█", n), fmt.Sprintf("%d%%", r.percent)
			if r.bad() {
				filled, percent = "<font color='red'>"+filled+"</font>", "<font color='red'>"+percent+"</font>"
			}
			line += filled
			if n < barLength {
				line += "<font color='grey'>" + strings.Repeat("░", barLength-n) + "</font>"
			}
			line += " " + percent
			if r.text != "" {
				line += dot
			}
		}
		lines = append(lines, line+notify.FeishuEscape(r.text))
	}
	return strings.Join(lines, "\n")
}
