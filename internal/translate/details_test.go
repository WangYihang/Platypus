package translate

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The web UI is tested with the same examples.
func TestDetailExamples(t *testing.T) {
	testExamples(t, "testdata/details.json", detailForms, Language.Detail)
}

func TestChangeExamples(t *testing.T) {
	testExamples(t, "testdata/changes.json", changeForms, Language.ChangeTitle)
}

func testExamples(t *testing.T, file string, forms []detailForm, read func(Language, string) (string, bool)) {
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]string
	if err := json.Unmarshal(raw, &examples); err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for sent, want := range examples {
		if got, known := read(Chinese, sent); got != want || !known {
			t.Errorf("%s: %s, %v; want %s", sent, got, known, want)
		}
		if got, _ := read(English, sent); got != sent {
			t.Errorf("English: %s", got)
		}
		for _, line := range append(append(strings.Split(sent, "; "), strings.Split(sent, " of ")...), sent) {
			for _, f := range forms {
				if _, ok := f.chineseOf(line, forms); ok {
					used[f.source] = true
					break
				}
			}
		}
	}
	for _, f := range forms {
		if !used[f.source] {
			t.Errorf("%s has no example of %q", file, f.source)
		}
	}
}

func TestDetailOfProgram(t *testing.T) {
	const program = "mds: Vulnerable: no microcode"
	if got, known := Chinese.Detail(program); got != program || known {
		t.Errorf("%s, %v", got, known)
	}
}
