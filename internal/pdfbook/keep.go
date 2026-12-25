package pdfbook

// What belongs together stays on a page: a title with what follows it, a
// finding, a small table.

const (
	mostKept = (pageEnd - marginTop) * .4 // more would leave holes in the pages
	someRows = 150.0                      // the first rows of a long table
	fewRows  = 14
	longText = 1500
)

// opening is the height of the blocks that should not be parted from what is
// before them: the first ones up to a table or until it is enough.
func (p *paper) opening(blocks []Block, enough float64) float64 {
	h := 0.0
	for i := range blocks {
		b := &blocks[i]
		h += p.tall(b)
		if h > enough || b.Kind == Table || b.Kind == Facts || b.Kind == List || b.Kind == Finding {
			break
		}
	}
	return min(h, mostKept)
}

func (p *paper) tall(b *Block) float64 {
	lines := func(l Line, size, width float64, keep bool) float64 {
		n := 0
		for _, s := range l {
			n += len(s.Text)
		}
		if n > longText {
			return mostKept
		}
		return float64(len(p.wrap(l, size, width, keep))) * size * leading
	}
	switch b.Kind {
	case Paragraph:
		return lines(b.Line, bodySize, textWidth, false) + 7
	case Heading:
		return lines(b.Line, bodySize, textWidth, false) + 17
	case Preformatted, Warning, Note:
		return lines(b.Line, codeSize, textWidth-2*boxPad, true) + 25
	case Finding:
		return 60 + p.opening(b.Blocks[1:], mostKept)
	case Figures:
		return figuresHeight
	case Stacks:
		return chartHeight + 84
	case List:
		return min(70, float64(len(b.Items))*20)
	}
	return min(someRows, 60+float64(len(b.Rows))*p.size*2.4)
}
