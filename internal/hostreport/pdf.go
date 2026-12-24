package hostreport

import (
	"io"
	"strings"
	"sync"

	"github.com/WangYihang/Platypus/internal/operations"
)

// A4 in points, its margins and the sizes of the type.
const (
	pageWidth, pageHeight = 595.28, 841.89
	marginX               = 56.0
	marginTop             = 68.0
	pageEnd               = pageHeight - 62
	textWidth             = pageWidth - 2*marginX

	bodySize  = 10.0
	tableSize = 8.5
	smallSize = 6.5 // of tables in the appendix, and of long lists
	leading   = 1.45
)

type colour [3]int

var (
	white    = colour{255, 255, 255}
	ink      = colour{28, 32, 36}
	grey     = colour{96, 100, 108}
	hairline = colour{190, 190, 198}
	tint     = colour{246, 246, 248}
	linked   = colour{26, 62, 122}

	severityColours = map[style]colour{
		"sev critical": {155, 28, 49}, "sev high": {180, 56, 14}, "sev medium": {138, 90, 0}, "sev low": {31, 95, 168},
	}
)

func colourOf(s style) colour {
	if c, ok := severityColours[s]; ok {
		return c
	}
	if s == soft || s == softCode || s == "sev info" {
		return grey
	}
	return ink
}

func isBold(s style) bool { return s == strong || strings.HasPrefix(string(s), "sev ") }

// drawing: one PDF at a time, since it takes a processor and up to some 200 MB
// when a host filled every text (pdf_budget.go).
var drawing sync.Mutex

// WritePDF writes the report as a PDF for A4 paper.
func WritePDF(w io.Writer, r *operations.HostReport, l Language) error {
	drawing.Lock()
	defer drawing.Unlock()
	b := newBook(r, l)
	p, err := newPaper(b)
	if err != nil {
		return err
	}
	if err := p.cover(b); err != nil {
		return err
	}
	p.contents(b)
	for i := range b.Chapters {
		p.chapter(&b.Chapters[i])
	}
	return p.finish(w, b.Footer)
}

func (p *paper) chapter(c *chapter) {
	if c.Appendix {
		p.size = smallSize
	}
	p.heading(&c.part, 0, 16, c.NewPage)
	p.limited(&c.part)
	for i := range c.Parts {
		p.heading(&c.Parts[i], 1, 12.5, false)
		p.limited(&c.Parts[i])
	}
}

// heading starts a chapter or a section.
func (p *paper) heading(h *part, level int, size float64, newPage bool) {
	if level == 0 {
		p.running = h.heading()
	}
	switch {
	case newPage:
		p.newPage()
	case p.y > marginTop:
		p.gap(1.5 * size)
		p.need(110)
	}
	if p.y == marginTop {
		p.runs[p.pdf.PageNo()] = p.running
	}
	p.mark(h.ID)
	p.pdf.Bookmark(h.heading(), level, p.y)
	p.write(line{{Text: h.heading(), Style: strong}}, size)
	p.gap(.3 * size)
}

func (p *paper) gap(h float64) { p.y += h }

// need starts a page unless h is left on this one.
func (p *paper) need(h float64) {
	if p.y+h > pageEnd && p.y > marginTop {
		p.newPage()
	}
}

func (p *paper) blocks(blocks []block) {
	for i := range blocks {
		p.block(&blocks[i])
	}
}

func (p *paper) block(b *block) {
	if p.full() {
		if b.ID != "" {
			p.mark(b.ID) // what refers to it leads to where the section was cut
		}
		return
	}
	switch b.Kind {
	case paragraph:
		p.write(b.Line, bodySize)
		p.gap(4)
	case heading:
		p.gap(6)
		p.need(50)
		bold := make(line, len(b.Line))
		for i, s := range b.Line {
			if bold[i] = s; s.Style == plain {
				bold[i].Style = strong
			}
		}
		p.write(bold, bodySize)
		p.gap(2)
	case preformatted, warning:
		p.boxed(b.Line, tint, nil)
	case note:
		p.boxed(b.Line, white, &hairline)
	case finding:
		p.finding(b)
	case list:
		p.columns(b)
	case facts:
		p.facts(b)
	case table:
		p.table(b.Caption, b.Columns, b.Rows)
	}
}

func (p *paper) finding(b *block) {
	p.gap(3)
	p.need(80)
	p.mark(b.ID)
	head := b.Blocks[0]
	head.Line = append(line{{Text: b.Number + "  ", Style: strong}}, head.Line...)
	p.block(&head)
	p.blocks(b.Blocks[1:])
	p.gap(3)
}

// write writes a line of text, wrapped, over as many pages as it takes.
func (p *paper) write(l line, size float64) {
	for _, gs := range p.wrap(l, size, textWidth, false) {
		if p.full() {
			break
		}
		p.need(size * leading)
		p.set(marginX, p.y, gs, size)
		p.gap(size * leading)
	}
}

// boxed writes text on a ground, with a bar at the left.
func (p *paper) boxed(l line, ground colour, bar *colour) {
	const pad, size, h = 7.0, 8.0, 8 * leading
	p.gap(1)
	for _, gs := range p.wrap(l, size, textWidth-2*pad, true) {
		if p.full() {
			break
		}
		p.need(h)
		p.fill(marginX, p.y, textWidth, h+.2, ground)
		if bar != nil {
			p.fill(marginX, p.y, 2, h+.2, *bar)
		}
		p.set(marginX+pad, p.y, gs, size)
		p.gap(h)
	}
	p.gap(5)
}
