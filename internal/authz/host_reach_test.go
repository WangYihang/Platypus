package authz_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Which hosts a caller sees is decided here and nowhere else.
func TestOnlyAuthzLimitsHosts(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && (name == "node_modules" || (strings.HasPrefix(name, ".") && path != root)) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		if filepath.Dir(path) == filepath.Join(root, "internal", "authz") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(text), "storage.LimitedHosts(") {
			t.Errorf("%s makes a reach: ask internal/authz", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
