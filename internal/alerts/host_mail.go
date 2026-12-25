package alerts

// mailHost is a host of a mail that is about one or two.
type mailHost struct {
	Title, Top, Lead string // Title and Top only when there are two
	Bad              []string
	Own              []ownPart
	Groups           []mailGroup
}

type mailGroup struct {
	Title string
	Rows  []mailFact
}

const mailBar = 80 // pixels, as in mail.html

// mailFact has a bar when it is Usage.
type mailFact struct {
	Label, Text string
	Usage, Full bool
	Fill, Rest  int
}

func (m message) hostsPage(p *mailPage) {
	p.Heading = m.news()
	for _, h := range m.hostsAbout {
		v := mailHost{Title: h.title, Top: h.top, Lead: h.lead, Bad: h.bad, Own: h.own}
		if len(m.hostsAbout) == 1 {
			p.Heading, p.Project, v.Title, v.Top = h.title, h.top, "", ""
		}
		for _, g := range h.groups {
			group := mailGroup{Title: g.title}
			for _, r := range g.rows {
				fill := r.percent * mailBar / 100
				group.Rows = append(group.Rows, mailFact{Label: r.label, Text: r.plain(), Usage: r.usage, Full: r.bad(), Fill: fill, Rest: mailBar - fill})
			}
			v.Groups = append(v.Groups, group)
		}
		p.Hosts = append(p.Hosts, v)
	}
}
