package rdp

var errRuns = broken("the desktop sent a picture that cannot be read")

// The orders of a picture of 16 bits in runs ([MS-RDPBCGR] 2.2.9.1.1.3.1.2.4),
// without the length that most of them carry.
const (
	runBackground = iota
	runForeground
	runMask // a bit for each pixel: foreground or background
	runColor
	runPixels
	runSetForeground
	runSetMask
	runTwoColors
	runBits3  = 0xf9
	runBits5  = 0xfa
	runWhite  = 0xfd
	runBlack  = 0xfe
	runLonger = 0xf0 // and above: the length has 16 bits
)

// runOrder reads the first bytes of an order: what it is, and for how many pixels.
func runOrder(r *reader) (kind, n int) {
	b := r.u8()
	switch {
	case b >= runBits3:
		return b, 0
	case b >= runLonger:
		kind = [...]int{runBackground, runForeground, runMask, runColor, runPixels, -1, runSetForeground, runSetMask, runTwoColors}[b-runLonger]
		return kind, r.u16()
	case b >= 0xc0:
		kind, n = runSetForeground+(b>>4-0xc), b&0x0f
		if n == 0 {
			return kind, moreRun(r, kind, 16)
		}
	default:
		kind, n = b>>5, b&0x1f
		if n == 0 {
			return kind, moreRun(r, kind, 32)
		}
	}
	if kind == runMask || kind == runSetMask {
		n *= 8
	}
	return kind, n
}

func moreRun(r *reader, kind, least int) int {
	if kind == runMask || kind == runSetMask {
		least = 1
	}
	return r.u8() + least
}

// runSize is how many pixels an order fills.
func runSize(kind, n int) int {
	switch kind {
	case runTwoColors:
		return 2 * n
	case runBits3, runBits5:
		return 8
	case runWhite, runBlack:
		return 1
	}
	return n
}

// picture is one that is being filled from runs.
type picture struct {
	reader
	out        []uint16
	at, width  int
	foreground uint16
	// An order that begins in the first row has nothing above it, also where it
	// goes on into the second.
	firstRow        bool
	afterBackground bool
}

// unrun fills out, rows of width pixels, from the runs in data.
func unrun(data []byte, out []uint16, width int) error {
	p := picture{reader: reader{p: data}, out: out, width: width, foreground: 0xffff, firstRow: true}
	for len(p.p) > 0 {
		if p.firstRow && p.at >= width {
			p.firstRow, p.afterBackground = false, false
		}
		kind, n := runOrder(&p.reader)
		size := runSize(kind, n)
		if size > len(out)-p.at {
			return errRuns
		}
		if !p.fill(kind, size) || p.short {
			return errRuns
		}
		p.afterBackground = kind == runBackground
	}
	clear(out[p.at:])
	return nil
}

// fill carries out an order for size pixels, and says whether it knows it.
func (p *picture) fill(kind, size int) bool {
	if kind == runSetForeground || kind == runSetMask {
		p.foreground = p.color()
	}
	switch kind {
	case runBackground:
		inverted := p.afterBackground // the first pixel after another background
		p.put(size, func(i int) uint16 { return p.above(inverted && i == 0) })
	case runForeground, runSetForeground:
		p.put(size, func(int) uint16 { return p.above(true) })
	case runMask, runSetMask:
		for left := size; left > 0; left -= 8 {
			p.mask(p.u8(), min(left, 8))
		}
	case runBits3:
		p.mask(3, size)
	case runBits5:
		p.mask(5, size)
	case runPixels:
		p.put(size, func(int) uint16 { return p.color() })
	case runColor:
		c := p.color()
		p.put(size, func(int) uint16 { return c })
	case runTwoColors:
		c := [2]uint16{p.color(), p.color()}
		p.put(size, func(i int) uint16 { return c[i&1] })
	case runWhite:
		p.put(size, func(int) uint16 { return 0xffff })
	case runBlack:
		p.put(size, func(int) uint16 { return 0 })
	default:
		return false
	}
	return true
}

func (p *picture) color() uint16 {
	return uint16(p.u16()) //nolint:gosec // G115: 16 bits
}

func (p *picture) put(n int, pixel func(i int) uint16) {
	for i := range n {
		p.out[p.at] = pixel(i)
		p.at++
	}
}

// mask fills n pixels: foreground where a bit is set.
func (p *picture) mask(bits, n int) {
	p.put(n, func(i int) uint16 { return p.above(bits>>i&1 == 1) })
}

// above is the pixel over the next one, with the foreground or without.
func (p *picture) above(foreground bool) uint16 {
	var c uint16
	if !p.firstRow {
		c = p.out[p.at-p.width]
	}
	if foreground {
		c ^= p.foreground
	}
	return c
}
