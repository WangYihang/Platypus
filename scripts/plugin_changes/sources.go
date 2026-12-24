package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	cratesRoot = "plugins"
	// oldCratesRoot is where they were when some of the plugins were staged.
	oldCratesRoot = "examples/plugins"
	// Both sources are built here in turn: the path of a source is part of
	// the wasm.
	workDir = "build/plugin-changes"
)

// builder builds the crate in dir and returns its wasm.
type builder func(dir, entry string) ([]byte, error)

// sources finds and builds the source of plugins, now and as staged.
type sources struct {
	// now is the git tree of cratesRoot in the working tree, also with what
	// is not committed.
	now   string
	index string
	build builder
}

func newSources(build builder) (*sources, error) {
	shallow, err := git(nil, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, err
	}
	if shallow != "false" {
		return nil, errors.New("this clone has no full history, so what was staged cannot be found: run git fetch --unshallow")
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, err
	}
	index, err := filepath.Abs(filepath.Join(workDir, "index"))
	if err != nil {
		return nil, err
	}
	s := &sources{index: index, build: build}
	if _, err := s.git("read-tree", "HEAD"); err != nil {
		return nil, err
	}
	if _, err := s.git("add", "-A", "--", cratesRoot); err != nil {
		return nil, err
	}
	tree, err := s.git("write-tree")
	s.now = tree + ":" + cratesRoot
	return s, err
}

// git runs git with an index of its own, so that of the user stays as it is.
func (s *sources) git(args ...string) (string, error) {
	return git([]string{"GIT_INDEX_FILE=" + s.index}, args...)
}

func git(env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...) //nolint:gosec // G204: arguments of this program
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// changedCode names the files that make the plugin in dir another program
// than the staged wasm, "" when it is the same.
func (s *sources) changedCode(dir, wasm string) (string, error) {
	wasm = filepath.ToSlash(wasm)
	// Staged a moment ago, from these sources.
	if fresh, err := git(nil, "status", "--porcelain", "--", wasm); err != nil || fresh != "" {
		return "", err
	}
	commit, err := git(nil, "log", "-1", "--format=%H", "--", wasm)
	if err != nil {
		return "", err
	}
	crate, err := filepath.Rel(cratesRoot, dir)
	if err != nil {
		return "", err
	}
	crate = filepath.ToSlash(crate)
	staged := commit + ":" + cratesRoot
	if _, err := git(nil, "cat-file", "-e", staged); err != nil {
		staged = commit + ":" + oldCratesRoot
	}
	files, err := s.changedFiles(crate, staged)
	if err != nil || len(files) == 0 {
		return "", err
	}
	before, err := s.buildFrom(staged, crate, path.Base(wasm))
	if err != nil {
		return "", fmt.Errorf("build of what was staged in %.8s: %w", commit, err)
	}
	after, err := s.buildFrom(s.now, crate, path.Base(wasm))
	if err != nil || bytes.Equal(before, after) {
		return "", err
	}
	return strings.Join(files, ", "), nil
}

var pathDependency = regexp.MustCompile(`\bpath\s*=\s*"(\.\.[^"]*)"`)

// changedFiles are those of the crate and the shared crates it names that can
// end up in the wasm. plugin.yaml is compared on its own.
func (s *sources) changedFiles(crate, staged string) ([]string, error) {
	args := []string{"diff", "--name-only", staged, s.now, "--", crate}
	cargo, err := git(nil, "show", s.now+"/"+crate+"/Cargo.toml")
	if err != nil {
		return nil, err
	}
	for _, m := range pathDependency.FindAllStringSubmatch(cargo, -1) {
		args = append(args, path.Join(crate, m[1]))
	}
	out, err := git(nil, args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Fields(out) {
		if base := path.Base(f); base != "plugin.yaml" && base != "platforms.yaml" && path.Ext(f) != ".md" {
			files = append(files, f)
		}
	}
	return files, nil
}

func (s *sources) buildFrom(tree, crate, entry string) ([]byte, error) {
	src := filepath.Join(workDir, "src")
	if err := os.RemoveAll(src); err != nil {
		return nil, err
	}
	if _, err := s.git("read-tree", tree); err != nil {
		return nil, err
	}
	if _, err := s.git("checkout-index", "-a", "--prefix="+filepath.ToSlash(src)+"/"); err != nil {
		return nil, err
	}
	return s.build(filepath.Join(src, filepath.FromSlash(crate)), entry)
}

// buildWasm leaves line numbers out, which change with every comment. That
// flag is not stable yet, hence RUSTC_BOOTSTRAP; this wasm is never shipped.
func buildWasm(dir, entry string) ([]byte, error) {
	target, err := filepath.Abs(filepath.Join(workDir, "target"))
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("cargo", "build", "-q", "--release", "--target", "wasm32-unknown-unknown")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CARGO_TARGET_DIR="+target, "RUSTC_BOOTSTRAP=1", "RUSTFLAGS=-Zlocation-detail=none")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("cargo build: %w\n%s", err, out)
	}
	return os.ReadFile(filepath.Join(target, "wasm32-unknown-unknown", "release", entry))
}
