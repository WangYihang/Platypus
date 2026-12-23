// Package shellquote puts values into scripts and command lines.
package shellquote

import "strings"

// Sh is s as one word of a POSIX shell.
func Sh(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// PowerShell takes the typographic quotes U+2018 to U+201B for plain ones.
var powerShell = strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019",
	"\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")

// PowerShell is s as a string of PowerShell that expands nothing.
func PowerShell(s string) string { return "'" + powerShell.Replace(s) + "'" }
