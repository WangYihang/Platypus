package pdfbook

import (
	"fmt"
	"io"
	"slices"

	"codeberg.org/go-pdf/fpdf"

	"github.com/WangYihang/Platypus/internal/translate"
)

// paper is what the layout draws on: pages with a place on the last one.
type paper struct {
	pdf               *fpdf.Fpdf
	language          translate.Language
	cutHere           string
	serif, sans, mono *face
	y                 float64
	// size is that of the text in tables, tables and charts how many there are.
	size           float64
	tables, charts int
	// running is the chapter, runs what the head of each page has.
	running string
	runs    map[int]string
	// links and pages are of the places with an ID; later are the lines
	// with a page number, which is known at the end.
	links map[string]int
	pages map[string]int
	later []laterLine
	// entries are the lines of the contents.
	entries []entry
	budget
}

type laterLine struct {
	page       int
	x, y, size float64
	glyphs     []glyph
}

func newPaper(b *Book) (*paper, error) {
	f := fpdf.New("P", "pt", "A4", "")
	f.SetAutoPageBreak(false, 0)
	f.SetTitle(ShowInvisible(b.Footer), true)
	f.SetLang(string(b.Language))
	f.SetCreator("Platypus", true)
	// The same report gives the same file.
	f.SetCreationDate(b.Made)
	f.SetModificationDate(b.Made)
	f.SetCatalogSort(true)
	p := &paper{pdf: f, language: b.Language, cutHere: b.CutHere, size: tableSize, runs: map[int]string{}, links: map[string]int{}, pages: map[string]int{}, budget: budget{cuts: map[string]int{}}}
	for _, font := range []struct {
		face   **face
		name   string
		packed []byte
	}{{&p.serif, "serif", serifFont}, {&p.sans, "sans", sansFont}, {&p.mono, "mono", monoFont}} {
		var err error
		if *font.face, err = newFace(f, font.name, font.packed); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (p *paper) newPage() {
	p.pdf.AddPage()
	p.y = marginTop
	p.runs[p.pdf.PageNo()] = p.running
}

func (p *paper) fill(x, y, w, h float64, c colour) {
	p.pdf.SetFillColor(c[0], c[1], c[2])
	p.pdf.Rect(x, y, w, h, "F")
}

// set puts a line of text whose top is at y.
func (p *paper) set(x, y float64, gs []glyph, size float64) {
	if slices.ContainsFunc(gs, func(g glyph) bool { return g.of.PageOf != "" }) {
		p.later = append(p.later, laterLine{page: p.pdf.PageNo(), x: x, y: y, size: size, glyphs: gs})
		return
	}
	p.draw(x, y, gs, size)
}

// draw draws the glyphs in runs that look the same.
func (p *paper) draw(x, y float64, gs []glyph, size float64) {
	for len(gs) > 0 {
		g := gs[0]
		n := slices.IndexFunc(gs, func(o glyph) bool {
			return o.face != g.face || (o.of != g.of && (o.of.Style != g.of.Style || o.of.Link != g.of.Link))
		})
		if n < 0 {
			n = len(gs)
		}
		p.drawn += runBytes + 2*n
		run := make([]rune, n)
		for i, o := range gs[:n] {
			run[i] = o.r
		}
		c, width := colourOf(g.of.Style), widthOf(gs[:n])
		if g.of.Link != "" {
			c = linked
			p.pdf.Link(x, y, width, size*leading, p.link(g.of.Link))
		}
		p.pdf.SetFont(g.face.name, "", size)
		p.pdf.SetTextColor(c[0], c[1], c[2])
		if isBold(g.of.Style) {
			// The fonts have no bold: an outline makes it.
			p.pdf.SetDrawColor(c[0], c[1], c[2])
			p.pdf.SetLineWidth(size / 32)
			p.pdf.SetTextRenderingMode(2)
		}
		p.pdf.Text(x, y+size*1.05, string(run))
		if isBold(g.of.Style) {
			p.pdf.SetTextRenderingMode(0)
		}
		x += width
		gs = gs[n:]
	}
}

func (p *paper) link(id string) int {
	if _, ok := p.links[id]; !ok {
		p.links[id] = p.pdf.AddLink()
	}
	return p.links[id]
}

// mark makes this the place with the ID.
func (p *paper) mark(id string) {
	p.pdf.SetLink(p.link(id), p.y, -1)
	p.pages[id] = p.pdf.PageNo()
}

// finish writes what needs the number of pages, and then the file.
func (p *paper) finish(w io.Writer, footer string) error {
	p.writeContents()
	for _, l := range p.later {
		p.goTo(l.page)
		gs := p.withPages(l.glyphs, l.size)
		p.draw(l.x, l.y, gs, l.size)
	}
	const size, top, bottom = 8.5, 44.0, pageHeight - 52
	total := p.pdf.PageCount()
	name := p.wrap(Styled(footer, Soft), size, textWidth-80, false)[0]
	for i := 2; i <= total; i++ { // not on the cover
		p.goTo(i)
		p.logo(marginX, top, 12)
		p.set(marginX+18, top, p.glyphs(Line{{Text: "Platypus", Style: Strong}}, size), size)
		p.setRight(top, Styled(p.runs[i], Soft), size, 0)
		p.fill(marginX, top+19, textWidth, .4, ink)
		p.set(marginX, bottom, name, size)
		p.setRight(bottom, Styled(fmt.Sprintf("%d / %d", i, total), Soft), size, 0)
	}
	return p.pdf.Output(w)
}

// goTo goes back to a page. The library leaves out a colour that it set last,
// even if that was on another page.
func (p *paper) goTo(page int) {
	p.pdf.SetPage(page)
	p.pdf.SetFillColor(255, 255, 255)
}

// withPages has the page numbers in place of the room left for them.
func (p *paper) withPages(gs []glyph, size float64) []glyph {
	var out []glyph
	for i, g := range gs {
		switch {
		case g.of.PageOf == "":
			out = append(out, g)
		case i == 0 || gs[i-1].of != g.of:
			out = append(out, p.glyphs(Line{{Text: fmt.Sprint(p.pages[g.of.PageOf]), Style: g.of.Style, Link: g.of.Link}}, size)...)
		}
	}
	return out
}

func (p *paper) setRight(y float64, l Line, size, room float64) {
	gs := p.glyphs(l, size)
	p.set(pageWidth-marginX-room-widthOf(gs), y, gs, size)
}
