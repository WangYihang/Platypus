//go:build unix

package repo_checks

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestSetRelease names a release in a small repository, with what macOS has:
// a sed without "-i", and a bash without mapfile. The one of the system runs it,
// so on a Mac that is bash 3.2 itself; PLATYPUS_TEST_BASH can name another.
func TestSetRelease(t *testing.T) {
	script, err := os.ReadFile("../set-release.sh")
	if err != nil {
		t.Fatal(err)
	}
	sed, err := exec.LookPath("sed")
	if err != nil {
		t.Skip("no sed here")
	}
	bash := os.Getenv("PLATYPUS_TEST_BASH")
	if bash == "" {
		bash = "bash"
	}
	dir, bin := t.TempDir(), t.TempDir()
	write := func(name, text string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(bin+"/sed", "#!/bin/sh\n[ \"$1\" = -n ] && [ $# = 3 ] && exec "+sed+" \"$@\"\necho \"sed $*: not the same on macOS\" >&2\nexit 1\n", 0o755)
	write(bin+"/helm", "#!/bin/sh\n", 0o755)
	// The Chinese of the second guide is behind, and has to stay marked so.
	write(bin+"/node", "#!/bin/sh\necho \"$*\" >>../node.log\necho '  docs/zh/deploy-b.md is older than docs/deploy-b.md: x'\n", 0o755)
	write(bin+"/environment", "enable -n mapfile readarray 2>/dev/null || true\n", 0o644)
	write(dir+"/scripts/task", "#!/bin/sh\necho \"$*\" >task.log\n", 0o755)
	write(dir+"/scripts/set-release.sh", string(script), 0o755)
	day := time.Now().Format(time.DateOnly)
	files := map[string][2]string{
		"CHANGELOG.md":                {"# Changelog\n\n## Unreleased\n\n## v2.9.1 (2026-12-01)\n", "# Changelog\n\n## v2.10.0 (" + day + ")\n\n## v2.9.1 (2026-12-01)\n"},
		"SECURITY.md":                 {"| 2.9.x  | yes |\n| < 2.9 | no |\n", "| 2.10.x  | yes |\n| < 2.10 | no |\n"},
		"website/site.config.ts":      {"export const RELEASE = \"v2.9.1\";\n", "export const RELEASE = \"v2.10.0\";\n"},
		"website/data/changelog.yaml": {"  - heading: Unreleased\n    slug: next\n  - heading: v2.9.1\n", "  - heading: v2.10.0\n    slug: v2.10.0\n  - heading: v2.9.1\n"},
		"website/data/docs.yaml": {"versions:\n  - { id: main, path: docs }\n  - { id: v2.10, tag: v2.10.0-rc.1 }\n  - { id: v2.1, tag: v2.1.0 }\n",
			"versions:\n  - { id: main, path: docs }\n  - { id: v2.10, path: docs/v2.10, tag: v2.10.0, label: 2.10.0 }\n  - { id: v2.1, tag: v2.1.0 }\n"},
		"docs/whats-new.md":               {"What the next release has\n", "What v2.10.0 has\n"},
		"docs/zh/whats-new.md":            {"本页列出下一个版本的变化\n", "本页列出 v2.10.0 的变化\n"},
		"docs/zh/deploy-a.md":             {"platypus-server:v2.9.1\n", "platypus-server:v2.10.0\n"},
		"docs/zh/deploy-b.md":             {"platypus-server:v2.9.1\n", "platypus-server:v2.10.0\n"},
		"deploy/compose/a file.yaml":      {"image: platypus-server:v2.9.1\n# since v2.9.1\n", "image: platypus-server:v2.10.0\n# since v2.9.1\n"},
		"deploy/helm/platypus/Chart.yaml": {"version: 2.9.1\nappVersion: v2.9.1\n", "version: 2.10.0\nappVersion: v2.10.0\n"},
	}
	for name, text := range files {
		write(filepath.Join(dir, name), text[0], 0o644)
	}
	run := func(name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "BASH_ENV="+bin+"/environment", "GIT_CONFIG_GLOBAL=/dev/null")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for _, args := range [][]string{{"git", "init", "-q"}, {"git", "add", "."}, {bash, "scripts/set-release.sh", "v2.10.0"}} {
		if out, err := run(args[0], args[1:]...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	for name, text := range files {
		if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != text[1] {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, text[1])
		}
	}
	if log, _ := os.ReadFile(dir + "/node.log"); !strings.HasSuffix(string(log), "--done\nscripts/zh.ts --done docs/zh/deploy-a.md docs/zh/whats-new.md\n") {
		t.Errorf("node scripts/zh.ts ran so:\n%s", log)
	}
	// What only a newer bash knows, and no run here may have reached.
	if found := regexp.MustCompile(`(?m)^[^#\n]*(\bmapfile\b|\breadarray\b|declare -A|local -n|\$\{\w+(,,|\^\^)|sed -i)`).FindString(string(script)); found != "" {
		t.Errorf("not in bash 3.2 or the sed of macOS: %s", found)
	}
	if out, err := run(bash, "scripts/set-release.sh", "v2.10.0"); err == nil || !strings.Contains(out, "is set already") {
		t.Errorf("a second time: %v\n%s", err, out)
	}
}
