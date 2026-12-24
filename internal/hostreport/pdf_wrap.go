package hostreport

import (
	"cmp"
	"strings"
	"unicode"
)

// glyph is a character with its look and place on a line.
type glyph struct {
	r     rune
	style style
	face  *face
	w     float64
}

// glyphs sets a line in size. Characters that no font has are written out,
// such as \u1f680, since a box or nothing would hide them.
func (p *paper) glyphs(l line, size float64) []glyph {
	var out []glyph
	for _, s := range l {
		first := p.sans
		if strings.HasPrefix(string(s.Style), string(code)) {
			first = p.mono
		}
		missing := func(r rune) bool { return !p.sans.has(r) && !first.has(r) }
		for _, r := range escape(showInvisible(strings.ReplaceAll(s.Text, "\t", "    ")), func(r rune) bool { return r != '\n' && missing(r) }) {
			f := first
			if !f.has(r) {
				f = p.sans
			}
			out = append(out, glyph{r, s.Style, f, f.width(r) * size})
		}
	}
	return out
}

// wrap breaks text into lines of width. Line breaks of the text count only if
// keep is set, as in HTML.
func (p *paper) wrap(l line, size, width float64, keep bool) [][]glyph {
	rest := p.glyphs(l, size)
	if !keep {
		for i, g := range rest {
			if g.r == '\n' {
				rest[i].r, rest[i].w = ' ', g.face.width(' ')*size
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

// lineEnd is how much of gs goes on a line: up to a space if there is one,
// else to a sign of a path or between Chinese characters, else what fits.
func lineEnd(gs []glyph, width float64) int {
	used, space, sign := 0.0, 0, 0
	for i, g := range gs {
		if g.r == '\n' {
			return i
		}
		if used+g.w > width && i > 0 {
			switch {
			case g.r == ' ':
				return i
			case space > i/2:
				return space
			}
			return cmp.Or(max(space, sign), i)
		}
		used += g.w
		if g.r == ' ' {
			space = i + 1
		} else if breaksAfter(g.r) && (i+1 == len(gs) || !strings.ContainsRune(closing, gs[i+1].r)) {
			sign = i + 1
		}
	}
	return len(gs)
}

// closing are signs that start no line in Chinese.
const closing = "，。；：、）！？”》」"

func breaksAfter(r rune) bool {
	return strings.ContainsRune("/,;:&|=-_.)"+closing, r) || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}
