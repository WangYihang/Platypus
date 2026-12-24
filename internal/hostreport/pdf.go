package hostreport

import (
	"io"
	"strings"
	"sync"

	"github.com/WangYihang/Platypus/internal/operations"
)

// A4 in points, its margins (27 mm at the sides, so that a line has 40 Chinese
// characters) and the sizes of the type.
const (
	pageWidth, pageHeight = 595.28, 841.89
	marginX               = 78.0
	marginTop             = 96.0
	pageEnd               = pageHeight - 88
	textWidth             = pageWidth - 2*marginX

	bodySize  = 11.0
	codeSize  = 9.0
	tableSize = 9.5
	smallSize = 7.5 // of tables in the appendix
	leading   = 1.6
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

// colourOf is another one on a dark cover.
func (p *paper) colourOf(s style) colour {
	switch c := colourOf(s); {
	case p.look == nil:
		return c
	case c == grey:
		return p.look.names
	default:
		return p.look.text
	}
}

func isBold(s style) bool { return s == strong || strings.HasPrefix(string(s), "sev ") }

// drawing: one PDF at a time, since it takes a processor and up to some 200 MB
// when a host filled every text (pdf_budget.go).
var drawing sync.Mutex

// WritePDF writes the report as a PDF for A4 paper.
func WritePDF(w io.Writer, r *operations.HostReport, l Language) error {
	return writeBook(w, newBook(r, l), lightCover)
}

func writeBook(w io.Writer, b *book, look coverLook) error {
	drawing.Lock()
	defer drawing.Unlock()
	p, err := newPaper(b)
	if err != nil {
		return err
	}
	if err := p.cover(b, look); err != nil {
		return err
	}
	p.contents(b)
	for i := range b.Chapters {
		p.chapter(&b.Chapters[i])
	}
	return p.finish(w, b.Footer)
}

func (p *paper) chapter(c *chapter) {
	p.running = c.heading()
	if c.Appendix {
		p.size = smallSize
	}
	// A short list in the appendix does not take a page of its own.
	if c.NewPage || p.y > pageHeight/2 {
		p.newPage()
		p.gap(26)
	} else {
		p.gap(40)
	}
	p.title(&c.part, 0, 24)
	p.gap(20)
	p.limited(&c.part)
	for i := range c.Parts {
		h := &c.Parts[i]
		if len(c.Blocks) > 0 || i > 0 {
			p.gap(26)
		}
		p.need(50 + p.opening(h.Blocks, 120))
		p.title(h, 1, 15.5)
		p.gap(9)
		p.limited(h)
	}
}

// title is that of a chapter or a section.
func (p *paper) title(h *part, level int, size float64) {
	if p.y == marginTop {
		p.runs[p.pdf.PageNo()] = p.running
	}
	p.mark(h.ID)
	p.pdf.Bookmark(h.heading(), level, p.y)
	for _, gs := range p.wrap(styled(h.heading(), strong), size, textWidth, false) {
		p.set(marginX, p.y, gs, size)
		p.gap(size * 1.4)
	}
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
		p.gap(7)
	case heading:
		p.gap(12)
		p.need(80)
		p.write(emphasised(b.Line), bodySize)
		p.gap(5)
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

func emphasised(l line) line {
	out := make(line, len(l))
	for i, s := range l {
		if out[i] = s; s.Style == plain {
			out[i].Style = strong
		}
	}
	return out
}

const findingSize = 12.5

// finding has its number and title in a line, and the name of its check below.
func (p *paper) finding(b *block) {
	head := b.Blocks[0].Line
	name := head[len(head)-1]
	p.gap(8)
	p.need(60 + p.opening(b.Blocks[1:], mostKept))
	p.mark(b.ID)
	p.write(append(line{{Text: b.Number + "  ", Style: strong}}, emphasised(head[:len(head)-1])...), findingSize)
	p.write(line{name}, codeSize)
	p.gap(6)
	p.blocks(b.Blocks[1:])
	p.gap(16)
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

const boxPad = 10.0

// boxed writes text on a ground, with a bar at the left.
func (p *paper) boxed(l line, ground colour, bar *colour) {
	const size, h, edge = codeSize, codeSize * leading, 6.0
	p.gap(3)
	back := func(height float64) {
		p.fill(marginX, p.y, textWidth, height+.2, ground)
		if bar != nil {
			p.fill(marginX, p.y, 2, height+.2, *bar)
		}
	}
	p.need(h + 2*edge)
	back(edge)
	p.gap(edge)
	for _, gs := range p.wrap(l, size, textWidth-2*boxPad, true) {
		if p.full() {
			break
		}
		p.need(h)
		back(h)
		p.set(marginX+boxPad, p.y, gs, size)
		p.gap(h)
	}
	back(edge)
	p.gap(edge + 10)
}
