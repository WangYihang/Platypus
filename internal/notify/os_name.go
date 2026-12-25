package notify

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A copy of the table of the web UI, made by the tests of
// scripts/finding_texts.
//
//go:embed os_names.json
var osNamesJSON []byte

var osNames = func() (names map[string]string) {
	if err := json.Unmarshal(osNamesJSON, &names); err != nil {
		panic(err)
	}
	return names
}()

// OSName is the name of a host's system as the web UI writes it, or "".
func OSName(platform, os string) string {
	reported := cmp.Or(strings.TrimSpace(platform), strings.TrimSpace(os))
	if name, ok := osNames[strings.ToLower(reported)]; ok {
		return name
	}
	first, size := utf8.DecodeRuneInString(reported)
	if size == 0 {
		return ""
	}
	return string(unicode.ToUpper(first)) + reported[size:]
}
