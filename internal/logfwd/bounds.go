package logfwd

import (
	"sort"
	"strings"
	"unicode/utf8"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Size bounds of a forwarded line. The agent cuts lines to them before
// sending (counting a truncation); the server enforces them again.
const (
	MaxMessageBytes   = 4 << 10
	MaxAttrs          = 16
	MaxAttrKeyBytes   = 64
	MaxAttrValueBytes = 512
)

// Label bounds: every label the server attaches to a forwarded line
// is cut to this length and restricted to a small character set, so
// a hostile agent cannot mint unbounded or confusing label values.
const MaxLabelBytes = 64

// Truncate cuts s to at most n bytes on a rune boundary. It reports
// whether anything was cut.
func Truncate(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// NormalizeLabel makes s a bounded label value: lower case when
// lower is set, characters outside [A-Za-z0-9._+-] replaced by '_',
// at most MaxLabelBytes long. Empty input stays empty.
func NormalizeLabel(s string, lower bool) string {
	s = strings.TrimSpace(s)
	if lower {
		s = strings.ToLower(s)
	}
	if len(s) > MaxLabelBytes {
		s = s[:MaxLabelBytes]
	}
	return strings.Map(labelRune, s)
}

func labelRune(r rune) rune {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return r
	case r == '.', r == '_', r == '-', r == '+':
		return r
	}
	return '_'
}

// NormalizeAttrKey restricts an attribute key to [A-Za-z0-9._-] and
// MaxAttrKeyBytes. It returns "" for a key with nothing usable.
func NormalizeAttrKey(k string) string {
	k = NormalizeLabel(k, false)
	if len(k) > MaxAttrKeyBytes {
		k = k[:MaxAttrKeyBytes]
	}
	if strings.Trim(k, "_") == "" {
		return ""
	}
	return k
}

// Bound cuts rec to the size bounds in place: message length,
// attribute count and key / value lengths, and a normalised plugin
// id. Attributes beyond MaxAttrs are dropped in key order so the
// result does not depend on map iteration. It reports whether
// anything was cut.
func Bound(rec *v2pb.LogRecord) bool {
	var cut bool
	rec.Message, cut = Truncate(rec.GetMessage(), MaxMessageBytes)
	rec.PluginId = NormalizeLabel(rec.GetPluginId(), true)
	attrs, attrsCut := boundAttrs(rec.GetAttrs())
	rec.Attrs = attrs
	return cut || attrsCut
}

func boundAttrs(in map[string]string) (map[string]string, bool) {
	if len(in) == 0 {
		return nil, false
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	cut := len(keys) > MaxAttrs
	out := make(map[string]string, min(len(keys), MaxAttrs))
	for _, k := range keys {
		if len(out) == MaxAttrs {
			break
		}
		nk := NormalizeAttrKey(k)
		v, vCut := Truncate(in[k], MaxAttrValueBytes)
		cut = cut || vCut || nk != k
		if nk != "" {
			out[nk] = v
		}
	}
	return out, cut
}
