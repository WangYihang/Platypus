package pdfbook

import "math"

const cellGap = 12.0

// columns has short texts in columns, read from left to right.
func (p *paper) columns(b *Block) {
	n := 3
	if b.Caption == "" { // the places of a problem
		n = 2
		defer func(size float64) { p.size = size }(p.size)
		p.size = smallSize
	}
	n = max(1, min(n, len(b.Items)))
	rows := make([][]Cell, 0, len(b.Items)/n+1)
	for i := 0; i < len(b.Items); i += n {
		row := make([]Cell, n)
		for j := range min(n, len(b.Items)-i) {
			row[j] = Cell{Lines: []Line{b.Items[i+j]}}
		}
		rows = append(rows, row)
	}
	p.table(b.Caption, make([]Column, n), rows)
}

// facts are names with their values.
func (p *paper) facts(b *Block) {
	rows := make([][]Cell, len(b.Rows))
	for i, pair := range b.Rows {
		rows[i] = []Cell{{Lines: []Line{Styled(pair[0].Lines[0][0].Text, Soft)}}, pair[1]}
	}
	p.table(b.Caption, []Column{{Share: 1}, {Share: 2.6}}, rows)
}

// grid is a table being drawn, with lines as in papers: above, below its head
// and at the end. One without a caption, inside a finding, has none.
type grid struct {
	*paper
	cols   []Column
	widths []float64
	head   []wrapped
	ruled  bool
}

// table repeats its head on each page. A row that does not fit goes to the
// next one, a tall one is split.
func (p *paper) table(caption string, cols []Column, rows [][]Cell) {
	g := &grid{paper: p, cols: cols, widths: make([]float64, len(cols)), ruled: caption != ""}
	sum, names := 0.0, make([]Cell, len(cols))
	hasHead := false
	for i, c := range cols {
		g.widths[i] = c.Share
		if c.Share == 0 {
			g.widths[i] = 1
		}
		sum += g.widths[i]
		names[i] = Cell{Lines: []Line{Styled(c.Name, Strong)}}
		hasHead = hasHead || c.Name != ""
	}
	for i := range g.widths {
		g.widths[i] *= textWidth / sum
	}
	if hasHead {
		g.head = g.wrapRow(names)
	}
	if g.ruled {
		p.gap(10)
	}
	p.need(g.kept(rows))
	if g.ruled {
		p.caption(caption)
	}
	g.top()
	for _, r := range rows {
		if p.full() {
			break
		}
		cells := g.wrapRow(r)
		if tall := g.height(cells); p.y+tall > pageEnd && tall < (pageEnd-marginTop)/3 {
			g.next()
		}
		g.row(cells)
	}
	g.rule(.8)
	p.gap(18)
}

// kept is how much of the table should be on the page where it starts: all of
// it if it is small.
func (g *grid) kept(rows [][]Cell) float64 {
	const caption = 50
	if !g.ruled {
		return 3 * g.size * leading
	}
	if len(rows) > fewRows {
		return caption + someRows
	}
	h := 0.0
	for _, r := range rows {
		h += g.height(g.wrapRow(r))
	}
	if h > mostKept {
		return caption + someRows
	}
	return caption + h
}

func (p *paper) caption(s string) {
	p.tables++
	p.numbered(tableNumber.In(p.language, p.tables), s)
}

// numbered is a caption, in the middle.
func (p *paper) numbered(number, s string) {
	const size = 9.5
	for _, gs := range p.wrap(Line{{Text: number + "  ", Style: Strong}, {Text: s}}, size, textWidth, false) {
		p.set(marginX+(textWidth-widthOf(gs))/2, p.y, gs, size)
		p.gap(size * leading)
	}
	p.gap(5)
}

func (g *grid) rule(h float64) {
	if g.ruled {
		g.fill(marginX, g.y, textWidth, h, ink)
	}
}

func (g *grid) top() {
	g.rule(.8)
	if g.head != nil {
		g.gap(1)
		g.row(g.head)
		g.rule(.4)
	}
	g.gap(1)
}

func (g *grid) next() {
	g.rule(.4)
	g.newPage()
	g.top()
}

type wrapped [][]glyph

func (g *grid) wrapRow(r []Cell) []wrapped {
	out := make([]wrapped, len(r))
	for i, c := range r {
		for _, l := range c.Lines {
			if c.Link != "" {
				l = LeadsTo(l, c.Link)
			}
			out[i] = append(out[i], g.wrap(l, g.size, g.widths[i]-cellGap, false)...)
		}
	}
	return out
}

// pad is above and below a row.
func (g *grid) pad() float64 {
	switch {
	case g.size > smallSize:
		return 3.5
	case g.head == nil:
		return 1
	}
	return 1.8
}

func (g *grid) height(r []wrapped) float64 {
	n := 1
	for _, c := range r {
		n = max(n, len(c))
	}
	return float64(n)*g.size*leading + 2*g.pad()
}

func (g *grid) row(cells []wrapped) {
	h := g.size * leading
	g.gap(g.pad())
	for at := 0; ; {
		n := max(1, int(math.Floor((pageEnd-g.y-g.pad())/h)))
		x, more, drawn := marginX, false, 1
		for i, c := range cells {
			part := c[min(at, len(c)):min(at+n, len(c))]
			g.cell(part, x, g.widths[i]-cellGap, g.cols[i].Number)
			drawn, more = max(drawn, len(part)), more || len(c) > at+n
			x += g.widths[i]
		}
		g.gap(float64(drawn) * h)
		if at += n; !more || g.full() {
			break
		}
		g.next()
		g.gap(g.pad())
	}
	g.gap(g.pad())
}

// cell draws lines, at the right if it has a number.
func (g *grid) cell(lines [][]glyph, x, width float64, number bool) {
	for i, gs := range lines {
		left := x
		if number {
			left += width - widthOf(gs)
		}
		y := g.y + float64(i)*g.size*leading
		if len(gs) > 0 && gs[0].of.Meter > 0 {
			g.meter(x, y+g.size*leading/2, width-meterText, gs[0].of.Meter)
		}
		g.set(left, y, gs, g.size)
	}
}

// LeadsTo makes a line a link to a place.
func LeadsTo(l Line, id string) Line {
	out := make(Line, len(l))
	for i, s := range l {
		out[i] = s
		out[i].Link = id
	}
	return out
}

func widthOf(gs []glyph) float64 {
	w := 0.0
	for _, g := range gs {
		w += float64(g.w)
	}
	return w
}
