//go:build windows

package plugin

import (
	"math"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// cpOEM is CP_OEMCP: the system's OEM code page.
const cpOEM = 1

func fromOEM(b []byte) (string, bool) { return fromCodePage(cpOEM, b) }

// fromCodePage decodes b from a Windows code page.
func fromCodePage(page uint32, b []byte) (string, bool) {
	if len(b) == 0 || len(b) > math.MaxInt32 {
		return "", false
	}
	size := int32(len(b))
	n, err := windows.MultiByteToWideChar(page, 0, &b[0], size, nil, 0)
	if err != nil || n <= 0 {
		return "", false
	}
	wide := make([]uint16, n)
	if n, err = windows.MultiByteToWideChar(page, 0, &b[0], size, &wide[0], n); err != nil || n <= 0 {
		return "", false
	}
	return string(utf16.Decode(wide[:n])), true
}
