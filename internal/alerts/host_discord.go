package alerts

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Discord refuses more characters than these: in a field, and in all embeds.
const (
	discordField  = 1_024
	discordEmbeds = 6_000
	discordRed    = 0xe5484d
	discordGreen  = 0x30a46c
)

type discordEmbed struct {
	Title       string              `json:"title"`
	URL         string              `json:"url"`
	Description string              `json:"description"`
	Colour      int                 `json:"color"`
	Fields      []discordEmbedField `json:"fields,omitempty"`
}

type discordEmbedField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func discordWord(s string) string {
	return strings.ReplaceAll(discordTitle(s), "://", ":\u200b//")
}

// aboutDiscord is m.hostsAbout as an embed each.
func (m message) aboutDiscord() []discordEmbed {
	hosts := fit(m.hostsAbout, discordEmbeds, func(hosts []hostMessage) int {
		size := 0
		for _, h := range hosts {
			size += h.discord().size()
		}
		return size
	})
	var out []discordEmbed
	for _, h := range hosts {
		out = append(out, h.discord())
	}
	return out
}

func (h hostMessage) discord() discordEmbed {
	e := discordEmbed{Title: discordWord(h.title), URL: h.href, Colour: discordRed}
	if h.online {
		e.Colour = discordGreen
	}
	parts := append([]string{discordWord(h.top)}, hostMessage{lead: h.lead, bad: h.bad}.sections(discordWord, nil)...)
	if h.own != nil {
		parts = append(parts, writeOwn(h.own, discordWord, plain))
	}
	e.Description = strings.Join(parts, "\n\n")
	for _, g := range h.groups {
		e.Fields = append(e.Fields, discordEmbedField{discordWord(g.title), discordValue(g)})
	}
	return e
}

// discordValue has as many facts as fit.
func discordValue(g factGroup) string {
	out := ""
	for _, r := range g.rows {
		line := discordWord(r.label + "  " + r.text)
		if r.usage {
			line = "`" + r.blocks() + "` " + discordWord(fmt.Sprintf("%d%%  %s", r.percent, r.about()))
		}
		if out != "" {
			line = "\n" + line
		}
		if utf8.RuneCountInString(out+line) > discordField {
			break
		}
		out += line
	}
	return out
}

func (e discordEmbed) size() int {
	n := utf8.RuneCountInString(e.Title + e.Description)
	for _, f := range e.Fields {
		n += utf8.RuneCountInString(f.Name + f.Value)
	}
	return n
}
