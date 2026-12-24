package hostreport

import (
	"io"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/WangYihang/Platypus/internal/operations"
)

// A4 in points, and its margins.
const (
	pageWidth, pageHeight = 595.28, 841.89
	marginX               = 42.0
	marginTop             = 42.0
	pageEnd               = pageHeight - 50
	textWidth             = pageWidth - 2*marginX

	bodySize  = 9.0
	tableSize = 8.0
	smallSize = 6.5 // of tables in the appendix
	leading   = 1.4
	cellGap   = 8.0
)

type colour [3]int

var (
	ink      = colour{28, 32, 36}
	grey     = colour{96, 100, 108}
	hairline = colour{217, 217, 224}
	tint     = colour{244, 244, 247}
	amber    = colour{183, 121, 31}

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

// drawing: one PDF at a time, since it takes a processor and 50 MB, or nearly
// 300 MB when a host filled every text.
var drawing sync.Mutex

// WritePDF writes the report as a PDF for A4 paper.
func WritePDF(w io.Writer, r *operations.HostReport, l Language) error {
	drawing.Lock()
	defer drawing.Unlock()
	d := newDocument(r, l)
	p, err := newPaper(d)
	if err != nil {
		return err
	}
	p.write(styled(d.Kind, soft), bodySize)
	p.write(line{{d.Title, strong}}, 18)
	p.gap(4)
	p.blocks(d.Head)
	p.sectionTitle(d.ContentsTitle)
	p.contents(d)
	p.sections(d.Sections)
	if len(d.Appendix) > 0 {
		p.newPage()
		p.size = smallSize
		p.write(line{{d.AppendixTitle, strong}}, 18)
		p.sections(d.Appendix)
	}
	return p.finish(w, d.Footer)
}

func (p *paper) sections(sections []section) {
	for i := range sections {
		p.sectionTitle(sections[i].Title)
		p.mark(sections[i].Title, sections[i].ID)
		p.blocks(sections[i].Blocks)
	}
}

// contents is the table of the sections, with their pages.
func (p *paper) contents(d *document) {
	cols := slices.Insert(slices.Clone(d.Contents.Columns), 1, column{Name: d.Language.t("Page"), Number: true, Share: .7})
	rows := make([][]cell, len(d.Contents.Rows))
	for i, r := range d.Contents.Rows {
		rows[i] = slices.Insert(slices.Clone(r), 1, cell{PageOf: r[0].Link})
	}
	p.table(cols, rows)
}

func (p *paper) gap(h float64) { p.y += h }

// need starts a page unless h is left on this one.
func (p *paper) need(h float64) {
	if p.y+h > pageEnd && p.y > marginTop {
		p.newPage()
	}
}

func (p *paper) sectionTitle(s string) {
	p.gap(16)
	p.need(80)
	p.fill(marginX, p.y, textWidth, 1.2, ink)
	p.gap(7)
	p.write(line{{s, strong}}, 13)
	p.gap(2)
}

func (p *paper) blocks(blocks []block) {
	for i := range blocks {
		p.block(&blocks[i])
	}
}

func (p *paper) block(b *block) {
	switch b.Kind {
	case paragraph:
		p.write(b.Line, bodySize)
		p.gap(3)
	case heading:
		p.gap(7)
		p.need(50)
		bold := make(line, len(b.Line))
		for i, s := range b.Line {
			if bold[i] = s; s.Style == plain {
				bold[i].Style = strong
			}
		}
		p.write(bold, 9.5)
		p.gap(2)
	case preformatted:
		p.boxed([]line{b.Line}, tint, nil)
	case note:
		p.boxed([]line{b.Line}, colour{255, 255, 255}, &hairline)
	case warning:
		p.boxed(append([]line{b.Line}, b.Items...), colour{255, 248, 232}, &amber)
	case finding:
		p.need(70)
		p.blocks(b.Blocks)
		p.gap(3)
		p.fill(marginX, p.y, textWidth, .5, hairline)
	case list:
		p.columns(b.Items)
	case facts:
		p.facts(b.Rows)
	case table:
		p.table(b.Columns, b.Rows)
	}
}

// write writes a line of text, wrapped, over as many pages as it takes.
func (p *paper) write(l line, size float64) {
	for _, gs := range p.wrap(l, size, textWidth, false) {
		p.need(size * leading)
		p.set(marginX, p.y, gs, size)
		p.gap(size * leading)
	}
}

// boxed writes lines on a ground, with a bar at the left.
func (p *paper) boxed(texts []line, ground colour, bar *colour) {
	const pad, h = 7.0, tableSize * leading
	p.gap(2)
	for _, l := range texts {
		for _, gs := range p.wrap(l, tableSize, textWidth-2*pad, true) {
			p.need(h)
			p.fill(marginX, p.y, textWidth, h+.2, ground)
			if bar != nil {
				p.fill(marginX, p.y, 2, h+.2, *bar)
			}
			p.set(marginX+pad, p.y, gs, tableSize)
			p.gap(h)
		}
	}
	p.gap(5)
}

// columns has short texts in columns, read from left to right.
func (p *paper) columns(items []line) {
	n := 3
	if p.size == smallSize {
		n = 4
	}
	n = min(n, len(items))
	rows := make([][]cell, 0, len(items)/n+1)
	for i := 0; i < len(items); i += n {
		row := make([]cell, n)
		for j := range min(n, len(items)-i) {
			row[j] = cell{Lines: []line{items[i+j]}}
		}
		rows = append(rows, row)
	}
	p.tight = true
	p.table(make([]column, n), rows)
	p.tight = false
}

// facts are two names with their values in a row.
func (p *paper) facts(pairs [][]cell) {
	rows := make([][]cell, 0, len(pairs)/2+1)
	for i := 0; i < len(pairs); i += 2 {
		row := make([]cell, 4)
		for j, pair := range pairs[i:min(i+2, len(pairs))] {
			row[2*j], row[2*j+1] = cell{Lines: []line{styled(pair[0].Lines[0][0].Text, soft)}}, pair[1]
		}
		rows = append(rows, row)
	}
	p.table([]column{{Share: 1}, {Share: 2.6}, {Share: 1}, {Share: 2.6}}, rows)
}

// table repeats its head on each page. A row that does not fit goes to the
// next one, a tall one is split.
func (p *paper) table(cols []column, rows [][]cell) {
	h := p.size * leading
	widths, head := make([]float64, len(cols)), make([]cell, len(cols))
	sum, hasHead := 0.0, false
	for i, c := range cols {
		widths[i] = max(c.Share, 0)
		if c.Share == 0 {
			widths[i] = 1
		}
		sum += widths[i]
		head[i] = cell{Lines: []line{styled(c.Name, soft)}}
		hasHead = hasHead || c.Name != ""
	}
	for i := range widths {
		widths[i] *= textWidth / sum
	}
	drawHead := func() {
		if hasHead {
			p.row(cols, widths, p.wrapRow(widths, head), func() {})
		}
	}
	p.gap(2)
	p.need(4 * h)
	drawHead()
	for _, r := range rows {
		cells := p.wrapRow(widths, r)
		if tall := p.rowHeight(cells); p.y+tall > pageEnd && tall < (pageEnd-marginTop)/3 {
			p.newPage()
			drawHead()
		}
		p.row(cols, widths, cells, func() { p.newPage(); drawHead() })
	}
	p.gap(4)
}

type wrapped struct {
	cell
	lines [][]glyph
}

func (p *paper) wrapRow(widths []float64, r []cell) []wrapped {
	out := make([]wrapped, len(r))
	for i, c := range r {
		out[i].cell = c
		for _, l := range c.Lines {
			out[i].lines = append(out[i].lines, p.wrap(l, p.size, widths[i]-cellGap, false)...)
		}
	}
	return out
}

// pad is above and below a row.
func (p *paper) pad() float64 {
	if p.tight {
		return .5
	}
	return 2.5
}

func (p *paper) rowHeight(r []wrapped) float64 {
	n := 1
	for _, c := range r {
		n = max(n, len(c.lines))
	}
	return float64(n)*p.size*leading + 2*p.pad()
}

func (p *paper) row(cols []column, widths []float64, cells []wrapped, next func()) {
	h := p.size * leading
	p.gap(p.pad())
	for at := 0; ; {
		n := max(1, int(math.Floor((pageEnd-p.y-p.pad())/h)))
		x, more, drawn := marginX, false, 1
		for i, c := range cells {
			part := c.lines[min(at, len(c.lines)):min(at+n, len(c.lines))]
			p.cell(&c.cell, part, x, widths[i]-cellGap, cols[i].Number)
			drawn, more = max(drawn, len(part)), more || len(c.lines) > at+n
			x += widths[i]
		}
		p.gap(float64(drawn) * h)
		if at += n; !more {
			break
		}
		next()
		p.gap(p.pad())
	}
	p.gap(p.pad())
	if !p.tight {
		p.fill(marginX, p.y, textWidth, .5, hairline)
	}
}

// cell draws lines of a cell, at the right if it has a number.
func (p *paper) cell(c *cell, lines [][]glyph, x, width float64, number bool) {
	h := p.size * leading
	for i, gs := range lines {
		left, y := x, p.y+float64(i)*h
		if number {
			left += width - widthOf(gs)
		}
		p.set(left, y, gs, p.size)
		if c.Link != "" {
			p.pdf.Link(left, y, widthOf(gs), h, p.links[c.Link])
		}
	}
	if c.PageOf != "" {
		p.pageCells = append(p.pageCells, pageCell{p.pdf.PageNo(), x + width, p.y, c.PageOf})
	}
}

func widthOf(gs []glyph) float64 {
	w := 0.0
	for _, g := range gs {
		w += g.w
	}
	return w
}
