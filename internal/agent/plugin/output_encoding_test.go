package plugin

import (
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// The bytes are what these programs write into a pipe on a system with
// that OEM code page.
func TestDecodeOutput(t *testing.T) {
	with := func(e encoding.Encoding) func([]byte) (string, bool) {
		return func(b []byte) (string, bool) {
			s, err := e.NewDecoder().Bytes(b)
			return string(s), err == nil
		}
	}
	gbk, sjis, cp850 := with(simplifiedchinese.GBK), with(japanese.ShiftJIS), with(charmap.CodePage850)
	for name, c := range map[string]struct {
		in     string
		decode func([]byte) (string, bool)
		want   string
	}{
		"ascii":                 {"Windows IP\r\n", gbk, "Windows IP\r\n"},
		"936":                   {"\xd6\xd0\xce\xc4.txt", gbk, "中文.txt"},
		"932":                   {"\x93\xfa\x96\x7b\x8c\xea", sjis, "日本語"},
		"850":                   {"Gr\x94\xe1e", cp850, "Größe"},
		"UTF-8":                 {"中文 Größe", gbk, "中文 Größe"},
		"UTF-8 cut at the end":  {"中文\xe4\xb8", gbk, "中文\xe4\xb8"},
		"UTF-8 cut at the head": {"\xb8\xad文", gbk, "\xb8\xad文"},
		"no code page":          {"\xd6\xd0", fromNothing, "\xd6\xd0"},
		"empty":                 {"", gbk, ""},
	} {
		if got := decodeOutput([]byte(c.in), c.decode); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func fromNothing([]byte) (string, bool) { return "", false }
