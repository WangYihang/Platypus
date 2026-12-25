package alerts

import (
	"fmt"
	"strings"
)

// What WeCom shows of a card, in characters; the rest it cuts off itself.
const (
	wecomTitle = 26
	wecomTop   = 30
	wecomBad   = 112
	wecomValue = 26
	wecomRows  = 6
	// wecomOfGroup leaves room for the system behind the others.
	wecomOfGroup = 2
)

type wecomRow struct {
	Name  string `json:"keyname"`
	Value string `json:"value"`
}

// aboutWeCom is the card about one host: what is bad, then the six facts
// that matter most.
func (m message) aboutWeCom() map[string]any {
	h := m.hostsAbout[0]
	var rows []wecomRow
	add := func(name, value string) {
		if value != "" && len(rows) < wecomRows {
			rows = append(rows, wecomRow{name, noMention(oneLine(value, wecomValue))})
		}
	}
	for _, g := range h.groups {
		if g.kind == groupUsage {
			add(labelUsage.In(m.language), g.usage())
			continue
		}
		for _, r := range g.rows[:min(len(g.rows), wecomOfGroup)] {
			add(r.label, r.text)
		}
	}
	said := h.brief
	if len(said) == 0 && h.lead != "" {
		said = []string{h.lead}
	}
	href, label := m.link()
	jumps := []map[string]any{{"type": 1, "title": label, "url": href}}
	if h.alertsHref != "" {
		jumps = append(jumps, map[string]any{"type": 1, "title": openAlerts.In(m.language), "url": h.alertsHref})
	}
	card := map[string]any{
		"card_type": "text_notice", "source": map[string]string{"desc": dingtalkKeyword},
		"main_title":              map[string]string{"title": noMention(oneLine(h.title, wecomTitle)), "desc": noMention(oneLine(h.top, wecomTop))},
		"horizontal_content_list": rows, "jump_list": jumps, "card_action": map[string]any{"type": 1, "url": href},
	}
	if len(said) > 0 {
		card["sub_title_text"] = noMention(oneLine(strings.Join(said, dot), wecomBad))
	}
	return map[string]any{"msgtype": "template_card", "template_card": card}
}

// usage is the usage on one line, without what stands among the bad.
func (g factGroup) usage() string {
	var parts []string
	for _, r := range g.rows {
		if r.usage && !r.bad() {
			parts = append(parts, fmt.Sprintf("%s %d%%", r.label, r.percent))
		}
	}
	return strings.Join(parts, dot)
}

// dingtalkWord keeps a name from being markup, a mention or a link.
var dingtalkWord = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "#", `\#`, "~", `\~`, "|", `\|`, "<", "&lt;", ">", "&gt;", "@", "@\u200b", "://", ":\u200b//",
).Replace

// aboutDingTalk is m.hostsAbout in DingTalk's markdown, where a line ends
// with two spaces.
func (m message) aboutDingTalk() map[string]any {
	const end = "  \n"
	hosts := fit(m.hostsAbout, dingtalkText, func(hosts []hostMessage) int { return len(m.dingtalk(hosts)) })
	text := strings.ReplaceAll(m.dingtalk(hosts), "\n\n", "\r")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\n", end), "\r", "\n\n")
	return map[string]any{"msgtype": "markdown", "markdown": map[string]string{"title": dingtalkKeyword + ": " + noMention(m.title()), "text": text}}
}

func (m message) dingtalk(hosts []hostMessage) string {
	parts := []string{dingtalkKeyword}
	for _, h := range hosts {
		parts = append(parts, "#### "+dingtalkWord(h.title), dingtalkWord(h.top))
		if h.own != nil {
			parts = append(parts, writeOwn(h.own, dingtalkWord, func(href string) string { return "[" + dingtalkWord(href) + "](" + href + ")" }))
		}
		parts = append(parts, h.sections(dingtalkWord, dingtalkGroup)...)
	}
	href, label := m.link()
	links := "[" + label + "](" + href + ")"
	if len(hosts) == 1 && hosts[0].alertsHref != "" {
		links += dot + "[" + openAlerts.In(m.language) + "](" + hosts[0].alertsHref + ")"
	}
	return strings.Join(append(parts, links), "\n\n")
}

func dingtalkGroup(g factGroup) string {
	lines := []string{"**" + dingtalkWord(g.title) + "**"}
	for _, r := range g.rows {
		if r.usage {
			lines = append(lines, fmt.Sprintf("%s %d%%  %s", r.blocks(), r.percent, dingtalkWord(r.about())))
			continue
		}
		lines = append(lines, dingtalkWord(r.label+"  "+r.text))
	}
	return strings.Join(lines, "\n")
}
