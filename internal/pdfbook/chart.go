package pdfbook

import (
	"slices"
	"strconv"
)

// Figure is a number that counts, what it is, and a note such as its change.
type Figure struct{ Value, Label, Note string }

// Chart has a column for each group. Its parts, the first at the bottom, are
// ordered: the first is the darkest, also when it is printed in grey.
type Chart struct {
	Parts  []string
	Groups []Group
}

// Group is a column: its name, a line below, and the value of each part.
type Group struct {
	Name, Below string
	Values      []int
}

const (
	figuresHeight = 92.0
	chartHeight   = 118.0
	meterText     = 34.0 // the room of the text beside a meter
)

var (
	shades = []colour{{122, 18, 44}, {207, 92, 46}, {238, 184, 98}, {178, 194, 214}}
	track  = colour{232, 232, 237}
)

func (p *paper) figures(all []Figure) {
	const between = 14.0
	p.gap(6)
	p.need(figuresHeight)
	width := (textWidth - between*float64(len(all)-1)) / float64(len(all))
	for i, f := range all {
		x, y := marginX+float64(i)*(width+between), p.y
		p.fill(x, y, width, .8, ink)
		p.set(x, y+9, p.short(Styled(f.Value, Strong), 26, width, 1)[0], 26)
		y += 50
		for _, gs := range p.short(Text(f.Label), 9, width, 1) {
			p.set(x, y, gs, 9)
		}
		if f.Note != "" {
			for i, gs := range p.short(Styled(f.Note, Soft), 7.5, width, 2) {
				p.set(x, y+15+float64(i)*11, gs, 7.5)
			}
		}
	}
	p.gap(figuresHeight)
}

// meter is a bar on its track, whose middle is at y.
func (p *paper) meter(x, y, width, share float64) {
	const h = 5.0
	c := shades[1]
	if share >= .95 {
		c = shades[0]
	}
	p.fill(x, y-h/2, width, h, track)
	p.fill(x, y-h/2, width*min(1, share), h, c)
}

func (p *paper) stacks(b *Block) {
	const size, axis, thick, part = 8.5, 22.0, 22.0, 1.4
	c := &b.Chart
	p.gap(10)
	p.need(chartHeight + 84)
	p.legend(c.Parts, size)
	most := 0
	for _, g := range c.Groups {
		most = max(most, sum(g.Values))
	}
	top, step := scale(most)
	base := p.y + 24 + chartHeight
	for v := 0; v <= top; v += step {
		y := base - chartHeight*float64(v)/float64(top)
		p.fill(marginX+axis, y, textWidth-axis, .5, track)
		gs := p.glyphs(Styled(strconv.Itoa(v), Soft), size)
		p.set(marginX+axis-7-widthOf(gs), y-size*.75, gs, size)
	}
	slot := (textWidth - axis) / float64(max(1, len(c.Groups)))
	for i, g := range c.Groups {
		middle := marginX + axis + slot*(float64(i)+.5)
		y := base
		for k, v := range g.Values {
			if v == 0 {
				continue
			}
			h := chartHeight * float64(v) / float64(top)
			p.fill(middle-thick/2, y-h, thick, h-part/2, shades[min(k, len(shades)-1)])
			y -= h
		}
		centred := func(l Line, at float64) {
			gs := p.short(l, size, slot, 1)[0]
			p.set(middle-widthOf(gs)/2, at, gs, size)
		}
		if n := sum(g.Values); n > 0 {
			centred(Text(strconv.Itoa(n)), y-size*1.6)
		}
		centred(Text(g.Name), base+4)
		centred(Styled(g.Below, Soft), base+16)
	}
	p.fill(marginX+axis, base, textWidth-axis, .8, ink)
	p.y = base + 34
	p.charts++
	p.numbered(chartNumber.In(p.language, p.charts), b.Caption)
	p.gap(12)
}

func (p *paper) legend(parts []string, size float64) {
	x := pageWidth - marginX
	for i, part := range slices.Backward(parts) {
		gs := p.glyphs(Text(part), size)
		x -= widthOf(gs)
		p.set(x, p.y, gs, size)
		x -= 11
		p.fill(x, p.y+size*.45, 7, 7, shades[min(i, len(shades)-1)])
		x -= 14
	}
	p.gap(size * leading)
}

func sum(values []int) (n int) {
	for _, v := range values {
		n += v
	}
	return n
}

// scale is the end of an axis for values up to most, and the step of its
// lines: at most five round ones.
func scale(most int) (top, step int) {
	step = 1
	for unit := 1; step*4 < most; unit *= 10 {
		for _, n := range []int{2, 5, 10} {
			if step*4 < most {
				step = n * unit
			}
		}
	}
	return max(step, (most+step-1)/step*step), step
}
