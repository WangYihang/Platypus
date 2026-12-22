package plugin

import "unicode/utf8"

// outputText is the captured output of a command as UTF-8. On Windows a
// program that writes to a pipe uses the system's OEM code page (936 on a
// Chinese system, 850 on a Western one), which JSON would turn into U+FFFD
// (#492). Output that is UTF-8 already, as plugins ask PowerShell for, is
// kept.
func outputText(b []byte) string { return decodeOutput(b, fromOEM) }

// decodeOutput converts b with decode unless it is UTF-8. A character cut
// off at either end, by the capture limit or a killed command, does not
// count against it.
func decodeOutput(b []byte, decode func([]byte) (string, bool)) string {
	if utf8.Valid(trimPartialRunes(b)) {
		return string(b)
	}
	if s, ok := decode(b); ok {
		return s
	}
	return string(b)
}

func trimPartialRunes(b []byte) []byte {
	for i := 0; i < utf8.UTFMax-1 && len(b) > 0 && !utf8.RuneStart(b[0]); i++ {
		b = b[1:]
	}
	for i := 1; i < utf8.UTFMax && i <= len(b); i++ {
		if last := b[len(b)-i:]; utf8.RuneStart(last[0]) {
			if !utf8.FullRune(last) {
				b = b[:len(b)-i]
			}
			break
		}
	}
	return b
}
