package repo_checks

import (
	"bytes"
	_ "embed"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const mostLines = 600

// longFiles are the files over mostLines from before this rule, a path in each
// line. The list only gets shorter.
//
//go:embed long_files.txt
var longFiles string

// TestFilesAreShort: a source file has mostLines at most. A longer one mostly
// holds several subjects: split it by subject, within its package (#594).
func TestFilesAreShort(t *testing.T) {
	root := repoRoot(t)
	var long []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// build/ at the root is output, ignored by git.
			if path == filepath.Join(root, "build") || path != root && (strings.HasPrefix(d.Name(), ".") || slices.Contains([]string{"node_modules", "dist", "target"}, d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if !slices.Contains([]string{".go", ".rs", ".ts", ".tsx", ".sh"}, filepath.Ext(path)) {
			return nil
		}
		text, err := os.ReadFile(path) //nolint:gosec // G304, G122: of this repository
		if err != nil {
			return err
		}
		if first, _, _ := bytes.Cut(text, []byte("\n\n")); bytes.Count(text, []byte("\n")) > mostLines && !isGenerated(path, first) {
			rel, err := filepath.Rel(root, path)
			long = append(long, filepath.ToSlash(rel))
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	known := strings.Fields(longFiles)
	for _, f := range long {
		if !slices.Contains(known, f) {
			t.Errorf("%s has more than %d lines: split it by subject", f, mostLines)
		}
	}
	for _, f := range known {
		if !slices.Contains(long, f) {
			t.Errorf("%s is no longer over %d lines: take it out of long_files.txt", f, mostLines)
		}
	}
}

func isGenerated(path string, first []byte) bool {
	return strings.Contains(filepath.Base(path), ".gen.") || strings.HasSuffix(path, ".pb.go") || bytes.Contains(first, []byte("generated"))
}
