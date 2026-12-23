package finding_texts

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	warningCall = regexp.MustCompile(`(?:\.warn|Warning::new)\(\s*"(\w+)"\s*,`)
	// oneString is the rest of a call that ends with a string.
	oneString = regexp.MustCompile(`(?s),\s*"((?:[^"\\]|\\.)*)"\s*,?\s*$`)
	lineBreak = regexp.MustCompile(`\\\n\s*`)
)

// warningTexts adds the warnings of the plugins that say one thing: those
// whose code comes with the same string at every place. The web UI shows the
// others as they are sent.
func warningTexts(t *testing.T, into texts) {
	files, err := filepath.Glob(root + "examples/plugins/*/*/src/*.rs")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources of plugins: %v", err)
	}
	said := map[string]string{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		code, _, _ := strings.Cut(string(raw), "\n#[cfg(test)]\nmod ")
		if strings.HasSuffix(file, "_test.rs") {
			continue
		}
		for _, at := range warningCall.FindAllStringSubmatchIndex(code, -1) {
			id, text := code[at[2]:at[3]], ""
			if m := oneString.FindStringSubmatch(callArgs(code[at[1]-1:])); m != nil {
				text = lineBreak.ReplaceAllString(m[1], "")
			}
			if old, ok := said[id]; ok && old != text {
				text = ""
			}
			said[id] = text
		}
	}
	for id, text := range said {
		if text != "" {
			into.add("warning", id, map[string]string{"text": text})
		}
	}
}

// callArgs is code up to the parenthesis that closes the call it begins in.
func callArgs(code string) string {
	open := 1
	for i, c := range code {
		switch c {
		case '(':
			open++
		case ')':
			open--
		}
		if open == 0 {
			return code[:i]
		}
	}
	return code
}
