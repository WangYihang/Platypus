package hostreport

import "fmt"

// entry is a line of the contents. It is written at the end, when the pages
// are known.
type entry struct {
	page   int
	y      float64
	part   *part
	indent float64
	style  style
}

// contents makes room for the chapters and sections.
func (p *paper) contents(b *book) {
	p.running = b.ContentsTitle
	p.newPage()
	p.gap(26)
	p.write(styled(b.ContentsTitle, strong), 24)
	p.gap(24)
	add := func(h *part, indent, before float64, st style) {
		p.gap(before)
		p.need(20)
		p.entries = append(p.entries, entry{p.pdf.PageNo(), p.y, h, indent, st})
		p.gap(20)
	}
	for i := range b.Chapters {
		c := &b.Chapters[i]
		add(&c.part, 0, 7, strong)
		for j := range c.Parts {
			add(&c.Parts[j], 20, 0, plain)
		}
	}
}

func (p *paper) writeContents() {
	const size, right = bodySize, pageWidth - marginX
	for _, e := range p.entries {
		p.goTo(e.page)
		name := line{{Text: e.part.heading(), Style: e.style}}
		if at := p.cuts[e.part.ID]; at > 0 {
			name = append(name, span{Text: "  " + p.language.t("cut on page %d", at), Style: soft})
		}
		gs := p.short(name, size, textWidth-60, 1)[0]
		p.draw(marginX+e.indent, e.y, gs, size)
		number := p.glyphs(styled(fmt.Sprint(p.pages[e.part.ID]), e.style), size)
		p.draw(right-widthOf(number), e.y, number, size)
		dot := p.glyphs(styled(" .", soft), size)
		step, from := widthOf(dot), marginX+e.indent+widthOf(gs)+4
		for x := right - 30 - step; x > from; x -= step {
			p.draw(x, e.y, dot, size)
		}
		p.pdf.Link(marginX, e.y, textWidth, size*leading, p.link(e.part.ID))
	}
	if n := len(p.cuts); n > 0 {
		p.goTo(1)
		p.y = p.cutNote
		p.write(styled(p.language.t("Sections that were cut in this PDF: %d. See the table of contents.", n), strong), 10)
	}
}
