package docs

import (
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// The programs in the guide are the files of examples/clients, of which
// `task test -- other-languages` runs two.
func TestOtherLanguagesGuide_ShowsTheExamples(t *testing.T) {
	files, err := filepath.Glob("../examples/clients/*")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, file := range files {
		want = append(want, readDoc(t, file))
	}
	slices.Sort(want)
	block := regexp.MustCompile("(?ms)^```(?:java|csharp|rust|php|ruby)\n(.*?\n)```$")
	for _, path := range []string{"other-languages.md", "zh/other-languages.md"} {
		var got []string
		for _, m := range block.FindAllStringSubmatch(readDoc(t, path), -1) {
			got = append(got, m[1])
		}
		slices.Sort(got)
		if len(want) != 5 || !slices.Equal(got, want) {
			t.Errorf("%s does not show the %d programs of examples/clients as they are", path, len(want))
		}
	}
}
