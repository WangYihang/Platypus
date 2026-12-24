package hostreport

import (
	"cmp"
	"strings"
	"unicode"
)

// glyph is a character with its width. It is small, as there can be millions:
// what it shares with its neighbours is in its span.
type glyph struct {
	r    rune
	w    float32
	face *face
	of   *span
}

// pageRoom is what a page number takes until it is known.
const pageRoom = "0000"

// glyphs sets a line in size. Characters that no font has are written out,
// such as \u1f680, since a box or nothing would hide them.
func (p *paper) glyphs(l line, size float64) []glyph {
	var out []glyph
	for _, s := range l {
		if s.PageOf != "" {
			s.Text = pageRoom
		}
		first := p.faceOf(s.Style)
		missing := func(r rune) bool { return r != '\n' && !p.sans.has(r) && !first.has(r) }
		text := escape(showInvisible(strings.ReplaceAll(s.Text, "\t", "    ")), missing)
		// A text is not in two faces that take turns, as names with a rare
		// character would be. Code has its Chinese from the other face anyway.
		if first == p.serif && strings.ContainsFunc(text, func(r rune) bool { return r != '\n' && !first.has(r) }) {
			first = p.sans
		}
		for _, r := range text {
			f := first
			if !f.has(r) {
				f = p.sans
			}
			out = append(out, glyph{r: r, face: f, w: float32(f.width(r) * size), of: &s})
		}
	}
	return out
}

// faceOf: headings and words that stand out are in the sans-serif face, as
// Chinese papers have them.
func (p *paper) faceOf(s style) *face {
	switch {
	case strings.HasPrefix(string(s), string(code)):
		return p.mono
	case isBold(s):
		return p.sans
	}
	return p.serif
}

// wrap breaks text into lines of width. Line breaks of the text count only if
// keep is set, as in HTML.
func (p *paper) wrap(l line, size, width float64, keep bool) [][]glyph {
	rest := p.glyphs(l, size)
	if !keep {
		for i, g := range rest {
			if g.r == '\n' {
				rest[i].r, rest[i].w = ' ', float32(g.face.width(' ')*size)
			}
		}
	}
	var out [][]glyph
	for len(rest) > 0 {
		end := lineEnd(rest, width)
		out, rest = append(out, rest[:end]), rest[end:]
		if len(rest) > 0 && rest[0].r == '\n' {
			rest = rest[1:]
			continue
		}
		for len(rest) > 0 && rest[0].r == ' ' {
			rest = rest[1:]
		}
	}
	return out
}

// lineEnd is how much of gs goes on a line: up to a space or a Chinese
// character if there is one, else to a sign of a path, else what fits.
func lineEnd(gs []glyph, width float64) int {
	used, word, sign := 0.0, 0, 0
	for i, g := range gs {
		if g.r == '\n' {
			return i
		}
		if used+float64(g.w) > width && i > 0 {
			switch {
			case g.r == ' ':
				return i
			case word > i/2:
				return word
			}
			return cmp.Or(max(word, sign), i)
		}
		used += float64(g.w)
		switch breakAfter(gs, i) {
		case betweenWords:
			word = i + 1
		case atSign:
			sign = i + 1
		}
	}
	return len(gs)
}

const (
	noBreak = iota
	atSign
	betweenWords
)

// breakAfter is the kind of place for a new line after gs[i].
func breakAfter(gs []glyph, i int) int {
	r, next := gs[i].r, ' '
	if i+1 < len(gs) {
		next = gs[i+1].r
		if gs[i].of.Whole && gs[i+1].of.Whole && gs[i].of.Link == gs[i+1].of.Link {
			return noBreak
		}
	}
	switch {
	case r == ' ':
		return betweenWords
	case strings.ContainsRune(closing, next) || strings.ContainsRune(opening, r):
		return noBreak
	case isEastAsian(r) || isEastAsian(next) || strings.ContainsRune(closing, r) || strings.ContainsRune(opening, next):
		return betweenWords
	case strings.ContainsRune("/,;:&|=-_.)", r):
		return atSign
	}
	return noBreak
}

// Signs that start no line in Chinese, and those that end none.
const (
	closing = "，。；：、）！？”》」"
	opening = "（“《「"
)

func isEastAsian(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}
