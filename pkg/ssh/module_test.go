// Package ssh_test checks the module as a whole.
package ssh_test

import (
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The module is for programs that are not Platypus, and under another licence, so
// it has nothing of the rest of the repository, also not in its tests.
func TestNothingOfPlatypus(t *testing.T) {
	const repository, module = "github.com/WangYihang/Platypus", "github.com/WangYihang/Platypus/pkg/ssh"
	for _, system := range []string{"linux", "darwin", "windows", "freebsd"} {
		cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-test", "-f", "{{.ImportPath}}", "./...") //nolint:gosec // G204: no input
		cmd.Env = append(os.Environ(), "GOOS="+system, "CGO_ENABLED=0", "GOWORK=off")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", system, err)
		}
		for path := range strings.FieldsSeq(string(out)) {
			if strings.HasPrefix(path, repository) && path != module && !strings.HasPrefix(path, module+"/") && !strings.HasPrefix(path, module+"_test") && path != module+".test" {
				t.Errorf("%s: imports %s", system, path)
			}
		}
	}
}

// Each module here is one more for all who use this one.
func TestFewDependencies(t *testing.T) {
	text, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "replace") {
		t.Error("go.mod has a replace, which others do not get")
	}
	known := []string{"github.com/creack/pty", "github.com/kr/fs", "github.com/pkg/sftp", "golang.org/x/crypto", "golang.org/x/sys"}
	for _, m := range regexp.MustCompile(`(?m)^(?:require )?\s*(\S+\.\S+/\S+) v`).FindAllStringSubmatch(string(text), -1) {
		if !slices.Contains(known, m[1]) {
			t.Errorf("go.mod needs %s", m[1])
		}
	}
}
