package hostreport

import (
	"fmt"
	"io"
	"slices"

	"codeberg.org/go-pdf/fpdf"
)

// paper is what the layout draws on: pages with a place on the last one.
type paper struct {
	pdf        *fpdf.Fpdf
	sans, mono *face
	y          float64
	// tight is for rows without lines between them.
	tight bool
	// size is that of the text in tables.
	size  float64
	links map[string]int
	// pages are the sections' first pages, pageCells the places in the
	// contents that have them.
	pages     map[string]int
	pageCells []pageCell
}

type pageCell struct {
	page     int
	right, y float64
	section  string
}

func newPaper(d *document) (*paper, error) {
	f := fpdf.New("P", "pt", "A4", "")
	f.SetAutoPageBreak(false, 0)
	f.SetTitle(showInvisible(d.Footer), true)
	f.SetLang(string(d.Language))
	f.SetCreator("Platypus", true)
	// The same report gives the same file.
	f.SetCreationDate(d.Made)
	f.SetModificationDate(d.Made)
	f.SetCatalogSort(true)
	p := &paper{pdf: f, size: tableSize, links: map[string]int{}, pages: map[string]int{}}
	var err error
	if p.sans, err = newFace(f, "sans", sansFont); err != nil {
		return nil, err
	}
	if p.mono, err = newFace(f, "mono", monoFont); err != nil {
		return nil, err
	}
	for _, s := range slices.Concat(d.Sections, d.Appendix) {
		p.links[s.ID] = f.AddLink()
	}
	p.newPage()
	return p, nil
}

func (p *paper) newPage() {
	p.pdf.AddPage()
	p.y = marginTop
}

func (p *paper) fill(x, y, w, h float64, c colour) {
	p.pdf.SetFillColor(c[0], c[1], c[2])
	p.pdf.Rect(x, y, w, h, "F")
}

// set draws a line of text whose top is at y.
func (p *paper) set(x, y float64, gs []glyph, size float64) {
	for len(gs) > 0 {
		g := gs[0]
		n := slices.IndexFunc(gs, func(o glyph) bool { return o.style != g.style || o.face != g.face })
		if n < 0 {
			n = len(gs)
		}
		run := make([]rune, n)
		for i, o := range gs[:n] {
			run[i] = o.r
		}
		c := colourOf(g.style)
		p.pdf.SetFont(g.face.name, "", size)
		p.pdf.SetTextColor(c[0], c[1], c[2])
		if isBold(g.style) {
			// The fonts have no bold: an outline makes it.
			p.pdf.SetDrawColor(c[0], c[1], c[2])
			p.pdf.SetLineWidth(size / 32)
			p.pdf.SetTextRenderingMode(2)
		}
		p.pdf.Text(x, y+size*1.05, string(run))
		if isBold(g.style) {
			p.pdf.SetTextRenderingMode(0)
		}
		x += widthOf(gs[:n])
		gs = gs[n:]
	}
}

// mark makes this the place of a section, for links and the reader's list
// of sections.
func (p *paper) mark(title, id string) {
	p.pdf.Bookmark(title, 0, p.y)
	p.pdf.SetLink(p.links[id], p.y, -1)
	p.pages[id] = p.pdf.PageNo()
}

// finish writes what needs the number of pages, and then the file.
func (p *paper) finish(w io.Writer, footer string) error {
	const size, y = 7.5, pageHeight - 34
	for _, c := range p.pageCells {
		p.pdf.SetPage(c.page)
		p.setRight(c.right, c.y, fmt.Sprint(p.pages[c.section]), plain, tableSize)
	}
	total := p.pdf.PageCount()
	name := p.wrap(styled(footer, soft), size, textWidth-80, false)
	for i := 1; i <= total; i++ {
		p.pdf.SetPage(i)
		p.set(marginX, y, name[0], size)
		p.setRight(pageWidth-marginX, y, fmt.Sprintf("%d / %d", i, total), soft, size)
	}
	return p.pdf.Output(w)
}

func (p *paper) setRight(right, y float64, s string, st style, size float64) {
	gs := p.glyphs(styled(s, st), size)
	p.set(right-widthOf(gs), y, gs, size)
}
