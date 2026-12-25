package alerts

import (
	"fmt"
	"strings"
)

// slackHost takes blocks. Others that take Slack's messages, such as
// Mattermost, show the text alone.
const slackHost = "hooks.slack.com"

// Slack refuses more characters than these.
const (
	slackTitle   = 150
	slackSection = 3_000
)

type slackBlock map[string]any

func slackMarkdown(text string) map[string]any {
	// verbatim: names do not become links or mentions.
	return map[string]any{"type": "mrkdwn", "text": text, "verbatim": true}
}

func slackLabel(text string) map[string]any {
	return map[string]any{"type": "plain_text", "text": noMention(oneLine(text, slackTitle)), "emoji": false}
}

// aboutSlack is m.hostsAbout as blocks.
func (m message) aboutSlack() []slackBlock {
	var out []slackBlock
	section := func(text string) {
		out = append(out, slackBlock{"type": "section", "text": slackMarkdown(shorten(text, slackSection, plain))})
	}
	for _, h := range m.hostsAbout {
		out = append(out, slackBlock{"type": "header", "text": slackLabel(h.title)},
			slackBlock{"type": "context", "elements": []any{slackMarkdown(slackWord(h.top))}})
		if h.own != nil {
			section(fitText([]hostMessage{h}, slackSection, func(hosts []hostMessage) string {
				return writeOwn(hosts[0].own, slackWord, func(href string) string { return "<" + strings.ReplaceAll(href, "&", "&amp;") + ">" })
			}))
		}
		if h.lead != "" {
			section("*" + slackWord(h.lead) + "*")
		}
		if len(h.bad) > 0 {
			section("• " + strings.Join(cleanAll(h.bad, slackWord), "\n• "))
		}
		for _, g := range h.groups {
			section(slackGroup(g))
		}
	}
	href, label := m.link()
	buttons := []any{slackBlock{"type": "button", "text": slackLabel(label), "url": href}}
	if len(m.hostsAbout) == 1 && m.hostsAbout[0].alertsHref != "" {
		buttons = append(buttons, slackBlock{"type": "button", "text": slackLabel(openAlerts.In(m.language)), "url": m.hostsAbout[0].alertsHref})
	}
	return append(out, slackBlock{"type": "actions", "elements": buttons})
}

// slackWord keeps the characters of Slack's markup from having a partner.
func slackWord(s string) string {
	return strings.NewReplacer("*", "*\u200b", "~", "~\u200b", "`", "`\u200b", "_", "_\u200b").Replace(slackClean(s))
}

func slackGroup(g factGroup) string {
	lines := []string{"*" + slackWord(g.title) + "*"}
	for _, r := range g.rows {
		if r.usage {
			lines = append(lines, "`"+r.blocks()+"` "+slackWord(fmt.Sprintf("%d%%  %s", r.percent, r.about())))
			continue
		}
		lines = append(lines, slackWord(r.label+"  "+r.text))
	}
	return strings.Join(lines, "\n")
}
