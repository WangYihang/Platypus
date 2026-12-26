package storage

import (
	"database/sql/driver"
	"strings"
	"unicode/utf8"
)

// A NUL or broken UTF-8 in one text from a host, such as a line of its shell
// history, makes PostgreSQL refuse the whole statement, with all other rows in
// it. SQLite takes both. So every argument of either database comes through
// here, from database/sql by way of CheckNamedValue, and no repository has to
// think of it. Bytes ([]byte) stay as they are.

// storableArg gives v the type the drivers take, with text that both store.
func storableArg(v any) (any, error) {
	v, err := driver.DefaultParameterConverter.ConvertValue(v)
	if s, ok := v.(string); ok && err == nil && !isStorable(s) {
		return storableText(s), nil
	}
	return v, err
}

func isStorable(s string) bool { return utf8.ValidString(s) && strings.IndexByte(s, 0) < 0 }

// storableText is s with U+FFFD for what PostgreSQL does not take as text. Only
// who compares, cuts or returns s after it is stored needs to call it.
func storableText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}
