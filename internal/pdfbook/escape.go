package pdfbook

import (
	"fmt"
	"strings"
	"unicode"
)

// ShowInvisible writes control and format characters, such as those that
// change the reading direction, as \u202e.
func ShowInvisible(s string) string {
	return escape(s, func(r rune) bool {
		return r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}

// escape writes the characters that hidden finds as \u202e.
func escape(s string, hidden func(rune) bool) string {
	if strings.IndexFunc(s, hidden) < 0 {
		return s
	}
	var out strings.Builder
	for _, r := range s {
		if hidden(r) {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}
