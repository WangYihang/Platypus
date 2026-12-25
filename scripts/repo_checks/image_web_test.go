package repo_checks

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	fromContext = regexp.MustCompile(`(?m)^COPY ([^-].*) \S+$`)
	upwards     = regexp.MustCompile(`["'](\.\./[^"']+)["']`)
	testFile    = regexp.MustCompile(`\.test\.tsx?$`)
)

// TestImageHasWhatTheWebUIImports: the stage of the Dockerfile that builds the
// web UI, which checks the types of the tests too, copies every file from
// outside desktop/frontend that one of its files names.
func TestImageHasWhatTheWebUIImports(t *testing.T) {
	root := repoRoot(t)
	dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	stage, _, found := strings.Cut(string(dockerfile), " AS builder\n")
	if !found {
		t.Fatal("Dockerfile has no stage builder after that of the web UI")
	}
	var copied []string
	for _, m := range fromContext.FindAllStringSubmatch(stage, -1) {
		copied = append(copied, strings.Fields(m[1])...)
	}
	has := func(file string) bool {
		for _, c := range copied {
			if file == c || strings.HasSuffix(c, "/") && strings.HasPrefix(file, c) {
				return true
			}
		}
		return false
	}
	outside := 0
	err = filepath.WalkDir(filepath.Join(root, "desktop/frontend/src"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(filepath.Ext(path), ".ts") {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range upwards.FindAllStringSubmatch(string(text), -1) {
			name, raw := strings.CutSuffix(m[1], "?raw")
			file, err := filepath.Rel(root, filepath.Join(filepath.Dir(path), name))
			if err != nil {
				return err
			}
			file = filepath.ToSlash(file)
			if strings.HasPrefix(file, "desktop/frontend/") {
				continue
			}
			outside++
			// Neither a file as text nor a pattern of files has to be there for its type.
			free := testFile.MatchString(path) && (raw || strings.Contains(name, "*"))
			if !free && !has(file) {
				t.Errorf("%s names %s, which the image does not have: copy it in the Dockerfile, or let a test read it with ?raw", d.Name(), file)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if outside == 0 {
		t.Error("no file from outside desktop/frontend found, although the guides are")
	}
}
