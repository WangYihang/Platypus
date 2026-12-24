package hostreport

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
func (p *paper) opening(blocks []block, enough float64) float64 {
	h := 0.0
	for i := range blocks {
		b := &blocks[i]
		h += p.tall(b)
		if h > enough || b.Kind == table || b.Kind == facts || b.Kind == list || b.Kind == finding {
			break
		}
	}
	return min(h, mostKept)
}

func (p *paper) tall(b *block) float64 {
	lines := func(l line, size, width float64, keep bool) float64 {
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
	case paragraph:
		return lines(b.Line, bodySize, textWidth, false) + 7
	case heading:
		return lines(b.Line, bodySize, textWidth, false) + 17
	case preformatted, warning, note:
		return lines(b.Line, codeSize, textWidth-2*boxPad, true) + 25
	case finding:
		return 60 + p.opening(b.Blocks[1:], mostKept)
	case list:
		return min(70, float64(len(b.Items))*20)
	}
	return min(someRows, 60+float64(len(b.Rows))*p.size*2.4)
}
