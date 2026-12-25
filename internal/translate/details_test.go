package translate

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The web UI is tested with the same examples.
func TestDetailExamples(t *testing.T) {
	raw, err := os.ReadFile("testdata/details.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]string
	if err := json.Unmarshal(raw, &examples); err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for sent, want := range examples {
		if got, known := Chinese.Detail(sent); got != want || !known {
			t.Errorf("%s: %s, %v; want %s", sent, got, known, want)
		}
		if got, _ := English.Detail(sent); got != sent {
			t.Errorf("English: %s", got)
		}
		for _, line := range append(strings.Split(sent, "; "), sent) {
			for _, f := range detailForms {
				if _, ok := f.chineseOf(line); ok {
					used[f.source] = true
					break
				}
			}
		}
	}
	for _, f := range detailForms {
		if !used[f.source] {
			t.Errorf("testdata/details.json has no example of %q", f.source)
		}
	}
}

func TestDetailOfProgram(t *testing.T) {
	const program = "mds: Vulnerable: no microcode"
	if got, known := Chinese.Detail(program); got != program || known {
		t.Errorf("%s, %v", got, known)
	}
}
