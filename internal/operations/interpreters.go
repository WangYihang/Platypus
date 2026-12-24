package operations

import (
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
)

const (
	interpreterBash       = "bash"
	interpreterPowerShell = "powershell"
)

// interpreters are what runs a script, each with the arguments for a text.
// The text goes along as an argument, so that nothing is left on the host.
var interpreters = map[string]func(text string) []string{
	"sh":            func(text string) []string { return []string{"-c", text} },
	interpreterBash: func(text string) []string { return []string{"-c", text} },
	"python3":       func(text string) []string { return []string{"-c", text} },
	interpreterPowerShell: func(text string) []string {
		return []string{"-NoProfile", "-NonInteractive", "-EncodedCommand", encodedCommand(text)}
	},
}

// encodedCommand is text as PowerShell takes it whatever quotes it has:
// UTF-16LE in base64.
func encodedCommand(text string) string {
	var raw []byte
	for _, u := range utf16.Encode([]rune(text)) {
		raw = binary.LittleEndian.AppendUint16(raw, u)
	}
	return base64.StdEncoding.EncodeToString(raw)
}
