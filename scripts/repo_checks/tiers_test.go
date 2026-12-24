package repo_checks

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNightlyTestsExist: a test that _go:merge in Taskfile.yml leaves to the
// night exists under that name. After a renaming no run at night would have it.
func TestNightlyTestsExist(t *testing.T) {
	root := repoRoot(t)
	taskfile, err := os.ReadFile(filepath.Join(root, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "internal/agent/plugin/*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	var tests strings.Builder
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		tests.Write(text)
	}
	lists := regexp.MustCompile(`(?m)^      (?:TRANSFERS|LARGE|MACHINE): (\S+)$`).FindAllStringSubmatch(string(taskfile), -1)
	if len(lists) != 3 {
		t.Fatalf("%d lists of tests in Taskfile.yml, want TRANSFERS, LARGE and MACHINE", len(lists))
	}
	for _, list := range lists {
		for name := range strings.SplitSeq(list[1], "|") {
			if !strings.Contains(tests.String(), "\nfunc "+name+"(t *testing.T)") {
				t.Errorf("Taskfile.yml names %s, which is no test of internal/agent/plugin", name)
			}
		}
	}
}
