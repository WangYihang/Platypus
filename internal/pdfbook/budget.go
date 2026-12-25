package pdfbook

// A host can send texts that take 20,000 pages and 3 GB of memory. So a
// section has room for so many pages and so much drawing; the PDF says what
// was cut, and the other formats have all of it.
const (
	sectionPages = 300
	sectionBytes = 3 << 20
	runBytes     = 150 // what the library writes for a piece of text
)

type budget struct {
	drawn, fromPage, fromDrawn int
	// cuts are the pages where sections were cut, by their ID.
	cuts map[string]int
	// cutNote is where the cover says that there are some.
	cutNote float64
}

// full reports whether the section has used its room.
func (p *paper) full() bool {
	return p.pdf.PageNo()-p.fromPage >= sectionPages || p.drawn-p.fromDrawn >= sectionBytes
}

// limited draws a section and says where it was cut.
func (p *paper) limited(h *Part) {
	p.fromPage, p.fromDrawn = p.pdf.PageNo(), p.drawn
	p.blocks(h.Blocks)
	if !p.full() {
		return
	}
	p.fromPage, p.fromDrawn = p.pdf.PageNo(), p.drawn
	p.gap(6)
	p.need(40)
	p.cuts[h.ID] = p.pdf.PageNo()
	p.boxed(Styled(p.cutHere, Strong), white, &ink)
}
