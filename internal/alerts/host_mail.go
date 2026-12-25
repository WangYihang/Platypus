package alerts

// mailHost is a host of a mail that is about one or two.
type mailHost struct {
	Title, Top, Lead string // Title and Top only when there are two
	Bad              []string
	Groups           []mailGroup
}

type mailGroup struct {
	Title string
	Rows  []mailFact
}

// mailFact has a bar of 100 pixels when it is Usage.
type mailFact struct {
	Label, Text string
	Usage, Full bool
	Fill, Rest  int
}

func (m message) hostsPage(p *mailPage) {
	p.Heading = m.news()
	for _, h := range m.hostsAbout {
		v := mailHost{Title: h.title, Top: h.top, Lead: h.lead, Bad: h.bad}
		if len(m.hostsAbout) == 1 {
			p.Heading, p.Project, v.Title, v.Top = h.title, h.top, "", ""
		}
		for _, g := range h.groups {
			group := mailGroup{Title: g.title}
			for _, r := range g.rows {
				group.Rows = append(group.Rows, mailFact{Label: r.label, Text: r.plain(), Usage: r.usage, Full: r.bad(), Fill: r.percent, Rest: 100 - r.percent})
			}
			v.Groups = append(v.Groups, group)
		}
		p.Hosts = append(p.Hosts, v)
	}
}
