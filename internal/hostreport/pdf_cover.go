package hostreport

import (
	"fmt"
	"math"

	"codeberg.org/go-pdf/fpdf"
	"rsc.io/qr"
)

// website is what the QR code on the cover leads to: never the server, whose
// address a file that is passed on should not tell. website/site.config.ts
// has the same.
const website = "https://platypus.execve.workers.dev"

// waveColour is that of the lines behind the title, which run out into white.
var waveColour = colour{120, 152, 190}

func (p *paper) cover(b *book) error {
	p.pdf.AddPage()
	p.waves()

	p.y = 400
	p.lines(styled(b.Kind, strong), 42, 1, 1.35)
	p.gap(4)
	p.lines(styled(b.Title, plain), 20, 2, 1.4)
	p.y = max(p.y+26, 540)
	const names, size = 104.0, 10.0
	for _, f := range b.Cover {
		p.set(marginX, p.y, p.glyphs(f[0], size), size)
		for _, gs := range p.short(f[1], size, textWidth-names, 1) {
			p.set(marginX+names, p.y, gs, size)
		}
		p.gap(18)
	}
	p.cutNote = p.y

	const square, foot = 44.0, pageHeight - 96
	p.logo(marginX, foot+12, 20)
	p.set(marginX+29, foot+12, p.glyphs(styled("Platypus", strong), 12), 12)
	p.setRight(foot+8, styled(b.About, soft), 8, square+14)
	p.setRight(foot+23, styled(website, softCode), 7.5, square+14)
	return p.qrCode(pageWidth-marginX-square, foot, square)
}

// lines writes at most n lines.
func (p *paper) lines(l line, size float64, n int, height float64) {
	for _, gs := range p.short(l, size, textWidth, n) {
		p.set(marginX, p.y, gs, size)
		p.gap(size * height)
	}
}

// waves draws the background, the same on every cover: fine lines like those
// of water on a chart, which run out towards the title.
func (p *paper) waves() {
	const count, step, shades = 58, 9.0, 12
	p.pdf.SetLineWidth(.55)
	for i := range count {
		k := float64(i) / count
		at := func(x float64) (y, strength float64) {
			u := x / pageWidth
			y = -70 + 480*k + 62*math.Sin(2.6*u+3.4*k+.4) + 34*math.Sin(5.3*u-4.2*k+1.1)*(1-.5*k) + 13*math.Sin(10.5*u+6*k)
			down := 1 - max(0, y-60)/330
			return y, max(0, min(1, down)) * (.35 + .65*u)
		}
		for x := 0.0; x < pageWidth; {
			shade := func(x float64) float64 {
				_, s := at(x + step)
				return math.Ceil(s * shades)
			}
			now := shade(x)
			if now == 0 {
				x += step
				continue
			}
			c := fade(waveColour, .8*now/shades)
			p.pdf.SetDrawColor(c[0], c[1], c[2])
			y, _ := at(x)
			p.pdf.MoveTo(x, y)
			for ; x < pageWidth && shade(x) == now; x += step { // a piece in one shade
				y, _ = at(x + step)
				p.pdf.LineTo(x+step, y)
			}
			p.pdf.DrawPath("D")
		}
	}
}

// fade mixes the share of a colour with white.
func fade(c colour, share float64) colour {
	for i := range c {
		c[i] = 255 - int(math.Round(share*float64(255-c[i])))
	}
	return c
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
