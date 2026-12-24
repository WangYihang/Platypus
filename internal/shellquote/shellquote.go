// Package shellquote puts values into scripts and command lines.
package shellquote

import (
	"regexp"
	"strings"
)

// Sh is s as one word of a POSIX shell.
func Sh(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// plain is a word that a shell takes as it is.
var plain = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// Line is words as a line for a POSIX shell, with quotes only where needed.
func Line(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		if out[i] = w; !plain.MatchString(w) {
			out[i] = Sh(w)
		}
	}
	return strings.Join(out, " ")
}

// PowerShell takes the typographic quotes U+2018 to U+201B for plain ones.
var powerShell = strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019",
	"\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")

// PowerShell is s as a string of PowerShell that expands nothing.
func PowerShell(s string) string { return "'" + powerShell.Replace(s) + "'" }
