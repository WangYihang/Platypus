package hostreport

import (
	"fmt"

	"codeberg.org/go-pdf/fpdf"
	"rsc.io/qr"
)

// website is what the QR code on the cover leads to: never the server, whose
// address a file that is passed on should not tell. website/site.config.ts
// has the same.
const website = "https://platypus.execve.workers.dev"

func (p *paper) cover(b *book) error {
	p.pdf.AddPage()
	const mark = 40.0
	p.logo((pageWidth-mark)/2, 120, mark)
	p.y = 168
	p.centred("Platypus", soft, 11, 1)
	p.y = 232
	p.centred(b.Kind, strong, 26, 1)
	p.gap(10)
	p.centred(b.Title, plain, 17, 3)
	p.y = max(p.y+34, 350)

	const left, names, size = 128.0, 92.0, 10.0
	const width = pageWidth - 2*left
	p.fill(left, p.y, width, .8, ink)
	p.gap(7)
	for _, f := range b.Cover {
		p.set(left, p.y, p.glyphs(f[0], size), size)
		for _, gs := range p.short(f[1], size, width-names, 2) {
			p.set(left+names, p.y, gs, size)
			p.gap(size * leading)
		}
		p.gap(3)
	}
	p.gap(4)
	p.fill(left, p.y, width, .8, ink)
	p.gap(16)
	p.cutNote = p.y

	const square, foot = 58.0, pageHeight - 128
	if err := p.qrCode(marginX, foot, square); err != nil {
		return err
	}
	p.set(marginX+square+12, foot+16, p.glyphs(styled(b.About, plain), 9), 9)
	p.set(marginX+square+12, foot+31, p.glyphs(styled(website, softCode), 8), 8)
	return nil
}

// short is text in at most n lines. A host can send names of any length.
func (p *paper) short(l line, size, width float64, n int) [][]glyph {
	lines := p.wrap(l, size, width, false)
	if len(lines) > n {
		lines = lines[:n]
		last := lines[n-1]
		lines[n-1] = append(last[:max(0, len(last)-2):max(0, len(last)-2)], p.glyphs(styled("…", last[0].of.Style), size)...)
	}
	return lines
}

func (p *paper) centred(s string, st style, size float64, n int) {
	for _, gs := range p.short(styled(s, st), size, textWidth, n) {
		p.set((pageWidth-widthOf(gs))/2, p.y, gs, size)
		p.gap(size * leading)
	}
}

// logo is website/public/favicon.svg.
func (p *paper) logo(x, y, size float64) {
	unit := size / 20
	p.pdf.SetFillColor(10, 10, 10)
	p.pdf.RoundedRect(x, y, size, size, 4*unit, "1234", "F")
	p.pdf.SetDrawColor(255, 255, 255)
	p.pdf.SetLineWidth(2 * unit)
	p.pdf.SetLineJoinStyle("round")
	at := func(px, py float64) fpdf.PointType { return fpdf.PointType{X: x + px*unit, Y: y + py*unit} }
	// The library does not close the line: going on along it rounds the first corner.
	p.pdf.Polygon([]fpdf.PointType{at(10, 4), at(16, 10), at(10, 16), at(4, 10), at(10, 4), at(16, 10)}, "D")
}

func (p *paper) qrCode(x, y, size float64) error {
	c, err := qr.Encode(website, qr.M)
	if err != nil {
		return fmt.Errorf("QR code: %w", err)
	}
	unit := size / float64(c.Size)
	for row := range c.Size {
		for from := 0; from < c.Size; from++ {
			to := from
			for c.Black(to, row) {
				to++
			}
			if to > from {
				p.fill(x+float64(from)*unit, y+float64(row)*unit, float64(to-from)*unit, unit, ink)
				from = to
			}
		}
	}
	return nil
}

// contents has the chapters and sections with their pages.
func (p *paper) contents(b *book) {
	p.running = b.ContentsTitle
	p.newPage()
	p.write(line{{Text: b.ContentsTitle, Style: strong}}, 16)
	p.gap(8)
	for i := range b.Chapters {
		c := &b.Chapters[i]
		p.gap(5)
		p.contentsLine(&c.part, 0, strong)
		for j := range c.Parts {
			p.contentsLine(&c.Parts[j], 18, plain)
		}
	}
}

func (p *paper) contentsLine(h *part, indent float64, st style) {
	const size, right = 10.5, pageWidth - marginX
	p.need(size * leading)
	name := p.glyphs(line{{Text: h.heading(), Style: st}}, size)
	p.draw(marginX+indent, p.y, name, size)
	dot := p.glyphs(styled(" .", soft), size)
	from := marginX + indent + widthOf(name)
	step := widthOf(dot)
	for x := right - 30 - step; x > from; x -= step {
		p.draw(x, p.y, dot, size)
	}
	p.pdf.Link(marginX, p.y, textWidth, size*leading, p.link(h.ID))
	page := p.glyphs(line{{PageOf: h.ID, Style: st}}, size)
	p.later = append(p.later, laterLine{page: p.pdf.PageNo(), x: right, y: p.y, size: size, right: true, glyphs: page})
	p.gap(size * 1.6)
}
