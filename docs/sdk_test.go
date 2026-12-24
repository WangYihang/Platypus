package docs

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The code in the guide is that of the examples, which the tests of the SDKs
// run, and each piece is there in all three languages.
func TestSDKGuide_ShowsTheExamples(t *testing.T) {
	examples := map[string]string{
		"python": "../sdk/python/examples/*.py",
		"go":     "../sdk/go/examples/*/main.go",
		"ts":     "../sdk/typescript/examples/*.ts",
	}
	for language, pattern := range examples {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("no examples in %s: %v", pattern, err)
		}
		all := ""
		for _, file := range files {
			all += "\n" + readDoc(t, file)
		}
		examples[language] = all
	}
	block := regexp.MustCompile("(?ms)^```(python|go|ts)\n(.*?\n)```$")
	want := []string{"python", "go", "ts"}
	for _, path := range []string{"sdk.md", "zh/sdk.md"} {
		var languages []string
		for _, m := range block.FindAllStringSubmatch(readDoc(t, path), -1) {
			languages = append(languages, m[1])
			if !contains(examples[m[1]], m[2]) {
				t.Errorf("%s: this %s is in none of the examples:\n%s", path, m[1], m[2])
			}
		}
		if len(languages) == 0 || !slices.Equal(languages, slices.Repeat(want, len(languages)/len(want))) {
			t.Errorf("%s has code in %v, want %v again and again", path, languages, want)
		}
	}
}

// contains also finds whole lines that are indented by a tab in the file, as
// the body of a function in Go is.
func contains(file, code string) bool {
	indented := regexp.MustCompile("(?m)^(.)").ReplaceAllString(code, "\t$1")
	return strings.Contains(file, "\n"+code) || strings.Contains(file, "\n"+indented)
}
