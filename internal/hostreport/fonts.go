package hostreport

import (
	"bytes"
	"compress/gzip"
	_ "embed" // the fonts
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"codeberg.org/go-pdf/fpdf"
)

// Noto Serif CJK for text, WenQuanYi Micro Hei for headings, for code and for
// the characters that the first lacks: fonts/README.md.
var (
	//go:embed fonts/serif.ttf.gz
	serifFont []byte
	//go:embed fonts/sans.ttf.gz
	sansFont []byte
	//go:embed fonts/mono.ttf.gz
	monoFont []byte
)

type face struct {
	name   string
	pdf    *fpdf.Fpdf
	chars  func(rune) bool
	widths map[rune]float64
	// used are the characters asked for, and whether they may be drawn.
	used map[rune]bool
}

// maxRun bounds how many characters that follow each other in Unicode a PDF
// has. The library takes cubic time for them: a host that sends all Chinese
// ones in a row would keep the server busy for hours. No real text has so many.
const maxRun = 200

func newFace(pdf *fpdf.Fpdf, name string, packed []byte) (*face, error) {
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("font %s: %w", name, err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("font %s: %w", name, err)
	}
	chars, err := charsOf(raw)
	if err != nil {
		return nil, fmt.Errorf("font %s: %w", name, err)
	}
	pdf.AddUTF8FontFromBytes(name, "", raw)
	return &face{name: name, pdf: pdf, chars: chars, widths: map[rune]float64{}, used: map[rune]bool{}}, pdf.Error()
}

// has reports whether r can be drawn.
func (f *face) has(r rune) bool {
	if !f.chars(r) {
		return false
	}
	ok, asked := f.used[r]
	if asked {
		return ok
	}
	run := 1
	for c := r - 1; f.used[c]; c-- {
		run++
	}
	for c := r + 1; f.used[c]; c++ {
		run++
	}
	f.used[r] = run <= maxRun
	return f.used[r]
}

func (f *face) width(r rune) float64 {
	w, ok := f.widths[r]
	if !ok {
		f.pdf.SetFont(f.name, "", 1)
		w = float64(f.pdf.GetStringSymbolWidth(string(r))) / 1000
		f.widths[r] = w
	}
	return w
}

var errNoCmap = errors.New("no table of characters")

// charsOf reads which characters a font has from its cmap table of format
// 4, which the PDF library does not tell.
func charsOf(ttf []byte) (func(rune) bool, error) {
	u16 := func(at int) int { return u16(ttf, at) }
	u32 := func(at int) int { return int(binary.BigEndian.Uint32(ttf[at:])) }
	for t := range u16(4) {
		entry := 12 + 16*t
		if string(ttf[entry:entry+4]) != "cmap" {
			continue
		}
		cmap := u32(entry + 8)
		for i := range u16(cmap + 2) {
			at := cmap + u32(cmap+4+8*i+4)
			if u16(at) == 4 {
				has := format4(ttf[at:])
				return func(r rune) bool { return has[r] }, nil
			}
		}
	}
	return nil, errNoCmap
}

func u16(b []byte, at int) int { return int(binary.BigEndian.Uint16(b[at:])) }

func format4(table []byte) map[rune]bool {
	has := map[rune]bool{}
	segs := u16(table, 6) / 2
	for s := range segs {
		end, start := u16(table, 14+2*s), u16(table, 16+2*segs+2*s)
		for c := start; c <= end && c < 0xffff; c++ {
			has[rune(c)] = true
		}
	}
	return has
}
