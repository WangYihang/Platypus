package pdfbook

import "fmt"

// entry is a line of the contents. It is written at the end, when the pages
// are known.
type entry struct {
	page   int
	y      float64
	part   *Part
	indent float64
	style  Style
}

// contents makes room for the chapters and sections.
func (p *paper) contents(b *Book) {
	p.running = b.ContentsTitle
	p.newPage()
	p.gap(26)
	p.write(Styled(b.ContentsTitle, Strong), 24)
	p.gap(24)
	add := func(h *Part, indent, before float64, st Style) {
		p.gap(before)
		p.need(20)
		p.entries = append(p.entries, entry{p.pdf.PageNo(), p.y, h, indent, st})
		p.gap(20)
	}
	for i := range b.Chapters {
		c := &b.Chapters[i]
		add(&c.Part, 0, 7, Strong)
		for j := range c.Parts {
			add(&c.Parts[j], 20, 0, Plain)
		}
	}
}

func (p *paper) writeContents() {
	const size, right = bodySize, pageWidth - marginX
	for _, e := range p.entries {
		p.goTo(e.page)
		name := Line{{Text: e.part.Heading(), Style: e.style}}
		if at := p.cuts[e.part.ID]; at > 0 {
			name = append(name, Span{Text: "  " + cutOnPage.In(p.language, at), Style: Soft})
		}
		gs := p.short(name, size, textWidth-60, 1)[0]
		p.draw(marginX+e.indent, e.y, gs, size)
		number := p.glyphs(Styled(fmt.Sprint(p.pages[e.part.ID]), e.style), size)
		p.draw(right-widthOf(number), e.y, number, size)
		dot := p.glyphs(Styled(" .", Soft), size)
		step, from := widthOf(dot), marginX+e.indent+widthOf(gs)+4
		for x := right - 30 - step; x > from; x -= step {
			p.draw(x, e.y, dot, size)
		}
		p.pdf.Link(marginX, e.y, textWidth, size*leading, p.link(e.part.ID))
	}
	if n := len(p.cuts); n > 0 {
		p.goTo(1)
		p.y = p.cutNote
		p.write(Styled(cutSections.In(p.language, n), Strong), 10)
	}
}
