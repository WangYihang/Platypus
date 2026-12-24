package hostreport

// A host can send texts that take 20,000 pages and 3 GB of memory. So a
// section has room for so many pages and so much drawing; the PDF says what
// was cut, and the other formats have all of it.
const (
	sectionPages = 150
	sectionBytes = 3 << 20
	runBytes     = 150 // what the library writes for a piece of text
)

type budget struct {
	drawn, fromPage, fromDrawn int
	// cuts refer to the sections that were cut, for the cover, whose free
	// space starts at cutNote.
	cuts    []line
	cutNote float64
}

// full reports whether the section has used its room.
func (p *paper) full() bool {
	return p.pdf.PageNo()-p.fromPage >= sectionPages || p.drawn-p.fromDrawn >= sectionBytes
}

// limited draws a section and says where it was cut.
func (p *paper) limited(h *part) {
	p.fromPage, p.fromDrawn = p.pdf.PageNo(), p.drawn
	p.blocks(h.Blocks)
	if !p.full() {
		return
	}
	p.fromPage, p.fromDrawn = p.pdf.PageNo(), p.drawn
	id := "cut-" + h.ID
	p.gap(6)
	p.need(40)
	p.mark(id)
	p.boxed(styled(p.language.t("Cut here: the section is too long for the PDF. The HTML and JSON files have all of it."), strong), white, &ink)
	p.cuts = append(p.cuts, line{{Text: p.language.t("%s, page ", h.heading()), Link: id}, {PageOf: id, Link: id}})
}

// listCuts says on the cover which sections were cut.
func (p *paper) listCuts() {
	if len(p.cuts) == 0 {
		return
	}
	const size = 9.0
	p.goTo(1)
	p.y = p.cutNote
	p.centred(p.language.t("Too long for the PDF, and cut:"), strong, size, 1)
	for _, l := range p.cuts {
		gs := p.glyphs(l, size)
		p.set((pageWidth-widthOf(gs))/2, p.y, gs, size)
		p.gap(size * leading)
	}
}
