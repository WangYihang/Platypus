package alerts

import (
	"fmt"
	"html"
	"regexp"
	"strings"
)

// linkStarts are the places where an app, Telegram above all, would begin to see
// a link, a mention, a command or a hashtag in a name.
var linkStarts = regexp.MustCompile(`[@#/]|:/|\.\pL`)

// unlinked has a character that nobody sees at these places.
func unlinked(s string) string {
	return linkStarts.ReplaceAllStringFunc(s, func(at string) string { return at[:1] + "\u2060" + at[1:] })
}

// telegramClean writes a text of a host as itself: it is no markup and no link.
func telegramClean(s string) string { return html.EscapeString(unlinked(s)) }

func telegramBold(s string) string { return "<b>" + telegramClean(s) + "</b>" }

// aboutTelegram is m.hostsAbout in Telegram's HTML, with bars of fixed width.
func (m message) aboutTelegram() string {
	return fitText(m.hostsAbout, telegramText, func(hosts []hostMessage) string {
		var parts []string
		for _, h := range hosts {
			parts = append(parts, telegramSpot(h)+" "+telegramBold(h.title)+"\n"+telegramClean(h.top))
			if h.own != nil {
				parts = append(parts, writeOwn(h.own, telegramClean, html.EscapeString))
			}
			parts = append(parts, h.sections(telegramClean, telegramGroup)...)
		}
		return strings.Join(parts, "\n\n")
	})
}

func telegramSpot(h hostMessage) string {
	if h.online {
		return "🟢"
	}
	return "🔴"
}

func telegramGroup(g factGroup) string {
	var bars, lines []string
	for _, r := range g.rows {
		if r.usage {
			bars = append(bars, fmt.Sprintf("%s %3d%%  %s", r.blocks(), r.percent, html.EscapeString(r.about())))
			continue
		}
		lines = append(lines, "\n"+telegramClean(r.label+"  "+r.text))
	}
	out := telegramBold(g.title)
	if len(bars) > 0 {
		out += "\n<pre>" + strings.Join(bars, "\n") + "</pre>"
	}
	return out + strings.Join(lines, "")
}

// telegramButton opens a page.
type telegramButton struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

type telegramKeyboard struct {
	Rows [][]telegramButton `json:"inline_keyboard"`
}

func (m message) telegramButtons() *telegramKeyboard {
	href, label := m.link()
	row := []telegramButton{{label, href}}
	if len(m.hostsAbout) == 1 && m.hostsAbout[0].alertsHref != "" {
		row = append(row, telegramButton{openAlerts.In(m.language), m.hostsAbout[0].alertsHref})
	}
	return &telegramKeyboard{[][]telegramButton{row}}
}
