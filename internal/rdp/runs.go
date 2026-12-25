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

// unrun fills out, rows of width pixels, from the runs in data.
func unrun(data []byte, out []uint16, width int) error {
	r := reader{p: data}
	at := 0
	foreground := uint16(0xffff)
	// An order that begins in the first row has nothing above it, also where it
	// goes on into the second.
	firstRow := true
	above := func(i int) uint16 {
		if firstRow {
			return 0
		}
		return out[i-width]
	}
	mask := func(bits, n int) {
		for i := range n {
			c := above(at)
			if bits>>i&1 == 1 {
				c ^= foreground
			}
			out[at] = c
			at++
		}
	}
	afterBackground := false
	for len(r.p) > 0 {
		if firstRow && at >= width {
			firstRow, afterBackground = false, false
		}
		kind, n := runOrder(&r)
		size := n
		switch kind {
		case runTwoColors:
			size = 2 * n
		case runBits3, runBits5:
			size = 8
		case runWhite, runBlack:
			size = 1
		}
		if size > len(out)-at {
			return errRuns
		}
		if kind == runSetForeground || kind == runSetMask {
			foreground = uint16(r.u16()) //nolint:gosec // G115: 16 bits
		}
		switch kind {
		case runBackground:
			for i := range n {
				c := above(at)
				if i == 0 && afterBackground {
					c ^= foreground
				}
				out[at] = c
				at++
			}
		case runForeground, runSetForeground:
			for range n {
				out[at] = above(at) ^ foreground
				at++
			}
		case runMask, runSetMask:
			for left := n; left > 0; left -= 8 {
				mask(r.u8(), min(left, 8))
			}
		case runBits3:
			mask(3, 8)
		case runBits5:
			mask(5, 8)
		case runColor, runTwoColors, runWhite, runBlack:
			c := [2]uint16{0xffff, 0xffff}
			switch kind {
			case runBlack:
				c = [2]uint16{}
			case runColor:
				one := uint16(r.u16()) //nolint:gosec // G115: 16 bits
				c = [2]uint16{one, one}
			case runTwoColors:
				c = [2]uint16{uint16(r.u16()), uint16(r.u16())} //nolint:gosec // G115: 16 bits
			}
			for i := range size {
				out[at] = c[i&1]
				at++
			}
		case runPixels:
			for range n {
				out[at] = uint16(r.u16()) //nolint:gosec // G115: 16 bits
				at++
			}
		default:
			return errRuns
		}
		if r.short {
			return errRuns
		}
		afterBackground = kind == runBackground
	}
	clear(out[at:])
	return nil
}
