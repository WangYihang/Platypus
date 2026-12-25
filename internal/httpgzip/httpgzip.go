// Package httpgzip decides whether an HTTP answer may be compressed.
package httpgzip

import "strings"

// Accepted reports whether an Accept-Encoding header allows gzip.
// A "gzip;q=0" entry refuses it.
func Accepted(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(params), " ", ""))
		weight, weighted := strings.CutPrefix(q, "q=")
		return !weighted || strings.Trim(weight, "0.") != ""
	}
	return false
}
