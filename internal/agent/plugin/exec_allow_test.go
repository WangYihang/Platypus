package plugin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAllowedProgram(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	root := mustEval(t, t.TempDir())
	sep := string(filepath.Separator)
	dir := filepath.Join(root, "dir")
	other := filepath.Join(root, "other")
	for _, d := range []string{filepath.Join(dir, "sub"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	program := func(path string) string {
		t.Helper()
		path += ext
		if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	tool := program(filepath.Join(dir, "tool"))
	deep := program(filepath.Join(dir, "sub", "deep"))
	outside := program(filepath.Join(other, "sh"))
	in := symlink(t, tool, filepath.Join(dir, "in"+ext))
	out := symlink(t, outside, filepath.Join(dir, "out"+ext))
	symlink(t, other, filepath.Join(dir, "outdir"))
	viaOutDir := filepath.Join(dir, "outdir", "sh"+ext)
	alias := symlink(t, dir, filepath.Join(root, "alias"))
	aliasTool := filepath.Join(alias, "tool"+ext)
	climb := dir + sep + ".." + sep + "other" + sep + "sh" + ext

	all := dir + sep + "**"
	cases := []struct {
		name    string
		allow   []string
		command string
		want    string // "" = refused
	}{
		{"star allows bare names", []string{"*"}, "systemctl", "systemctl"},
		{"star allows anything", []string{"*"}, climb, climb},
		{"exact path", []string{outside}, outside, outside},
		{"exact path that is a link", []string{out}, out, out},
		{"other path", []string{outside}, tool, ""},
		{"glob", []string{all}, tool, tool},
		{"glob, nested", []string{all}, deep, deep},
		{"glob, link inside", []string{all}, in, tool},
		{"glob, link out", []string{all}, out, ""},
		{"glob, link out to an allowed program", []string{all, outside}, out, outside},
		{"glob, directory link out", []string{all}, viaOutDir, ""},
		{"glob, dot-dot", []string{all}, climb, ""},
		{"glob, dot-dot to an allowed program", []string{all, outside}, climb, ""},
		{"glob, dot", []string{all}, dir + sep + "." + sep + "tool" + ext, ""},
		{"glob, double separator", []string{all}, dir + sep + sep + "tool" + ext, ""},
		{"glob over a linked directory", []string{alias + sep + "**"}, aliasTool, tool},
		{"glob, bare name", []string{"**"}, "sh", ""},
		{"no entries", nil, tool, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := allowedProgram(tc.allow, tc.command)
			if tc.want == "" {
				if !errors.Is(err, errCommandNotAllowed) {
					t.Fatalf("got %q, %v; want a refusal", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	if _, err := allowedProgram([]string{all}, filepath.Join(dir, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing program: %v, want not exist", err)
	}
}
