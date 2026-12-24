package repo_checks

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMapNamesInternalDirectories: the map in CONTRIBUTING.md names every
// directory of internal/.
func TestMapNamesInternalDirectories(t *testing.T) {
	root := repoRoot(t)
	text, err := os.ReadFile(filepath.Join(root, "CONTRIBUTING.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, layout, found := strings.Cut(string(text), "\n## Layout\n")
	if !found {
		t.Fatal("CONTRIBUTING.md has no section Layout")
	}
	layout, _, _ = strings.Cut(layout, "\n## ")
	entries, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	facts, err := os.ReadDir(filepath.Join(root, "internal/hostfacts"))
	if err != nil {
		t.Fatal(err)
	}
	entries = append(entries, facts...)
	for _, e := range entries {
		if e.IsDir() && !strings.Contains(layout, "`"+e.Name()+"`") {
			t.Errorf("%s, a directory of internal or internal/hostfacts, is not in the section Layout of CONTRIBUTING.md", e.Name())
		}
	}
}

// TestEveryPackageIsUsed: a program, or a test of a package that is in use,
// imports every package. A package that only its own tests import is dead.
func TestEveryPackageIsUsed(t *testing.T) {
	type pkg struct {
		Dir, ImportPath, Name                       string
		GoFiles, Imports, TestImports, XTestImports []string
	}
	cmd := exec.Command("go", "list", "-json=Dir,ImportPath,Name,GoFiles,Imports,TestImports,XTestImports", "./...")
	cmd.Dir, cmd.Stderr = repoRoot(t), os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	pkgs := map[string]pkg{}
	for dec := json.NewDecoder(strings.NewReader(string(out))); ; {
		var p pkg
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs[p.ImportPath] = p
		// go test keeps a result until a file the test itself read changes.
		if _, err := os.ReadDir(p.Dir); err != nil {
			t.Fatal(err)
		}
	}

	used := map[string]bool{}
	var use func(path string)
	use = func(path string) {
		p, ours := pkgs[path]
		if !ours || used[path] {
			return
		}
		used[path] = true
		for _, imports := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
			for _, i := range imports {
				use(i)
			}
		}
	}
	for path, p := range pkgs {
		if p.Name == "main" || len(p.GoFiles) == 0 { // a program, or nothing but tests
			use(path)
		}
	}
	for path := range pkgs {
		if !used[path] {
			t.Errorf("nothing uses %s: delete it", path)
		}
	}
}
