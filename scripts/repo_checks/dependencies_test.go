// Package repo_checks tests the repository itself rather than a program.
package repo_checks

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// These tests hold the floors of versions and the overrides that keep known
// vulnerabilities out of the two Go modules and the web UI. They only read
// files, so they need no network; govulncheck and pnpm audit are run
// elsewhere.

// The floor of the Go version for the desktop module, compared as a pair: a
// patch alone would refuse go1.27.0, a minor alone would allow an unpatched
// .0. Raise it together with go.mod and desktop/go.mod.
const (
	minDesktopToolchainMinor = 27
	minDesktopToolchainPatch = 5
)

// TestDesktopGoModEffectiveToolchainFloor checks the standard library that the
// desktop module builds with: the higher of the go directive and the toolchain
// line. The toolchain line alone says nothing, and go mod tidy deletes it when
// both are equal.
func TestDesktopGoModEffectiveToolchainFloor(t *testing.T) {
	repoRoot := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(repoRoot, "desktop", "go.mod"))
	if err != nil {
		t.Fatalf("read desktop/go.mod: %v", err)
	}
	text := string(body)

	goPat := regexp.MustCompile(`(?m)^go\s+1\.(\d+)(?:\.(\d+))?\b`)
	m := goPat.FindStringSubmatch(text)
	if m == nil {
		t.Fatal("desktop/go.mod has no `go 1.X[.Y]` directive")
	}
	minor, patch := atoi(t, m[1]), 0
	if m[2] != "" {
		patch = atoi(t, m[2])
	}

	// A toolchain pin only ever raises the effective floor; Go ignores
	// one that is lower than the `go` directive.
	tcPat := regexp.MustCompile(`(?m)^toolchain\s+go1\.(\d+)\.(\d+)\b`)
	if tc := tcPat.FindStringSubmatch(text); tc != nil {
		tcMinor, tcPatch := atoi(t, tc[1]), atoi(t, tc[2])
		if tcMinor > minor || (tcMinor == minor && tcPatch > patch) {
			minor, patch = tcMinor, tcPatch
		}
	}

	if minor < minDesktopToolchainMinor ||
		(minor == minDesktopToolchainMinor && patch < minDesktopToolchainPatch) {
		t.Fatalf(
			"desktop/go.mod builds against go1.%d.%d at the earliest, but the "+
				"minimum is go1.%d.%d — raise the `go` directive, or add a "+
				"`toolchain go1.%d.%d` line under it when the language version "+
				"needs to stay where it is. Below the floor the build inherits "+
				"the patch-level stdlib vulnerabilities govulncheck reports. "+
				"(If this bump is intentional, raise the minDesktopToolchain* "+
				"constants in this test too.)",
			minor, patch,
			minDesktopToolchainMinor, minDesktopToolchainPatch,
			minDesktopToolchainMinor, minDesktopToolchainPatch,
		)
	}
}

// TestDockerfileGoMatchesToolchain: the golang image sets
// GOTOOLCHAIN=local, so the release images are built with the Go of its
// tag whatever go.mod asks for.
func TestDockerfileGoMatchesToolchain(t *testing.T) {
	root := repoRoot(t)
	read := func(name string) string {
		body, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	tc := regexp.MustCompile(`(?m)^toolchain go(\S+)$`).FindStringSubmatch(read("go.mod"))
	if tc == nil {
		t.Fatal("go.mod has no toolchain line")
	}
	images := regexp.MustCompile(`(?m)^FROM .*\bgolang:([^@\s]+)`).FindAllStringSubmatch(read("Dockerfile"), -1)
	if len(images) == 0 {
		t.Fatal("the Dockerfile uses no golang image")
	}
	for _, m := range images {
		if m[1] != tc[1] {
			t.Errorf("the Dockerfile builds with golang:%s, go.mod names toolchain go%s", m[1], tc[1])
		}
	}
}

// TestFrontendPostcssOverride locks the pnpm.overrides entry that
// forces postcss >= 8.5.10 transitively, regardless of what
// `geist > next > postcss` happens to resolve to. Without the
// override pnpm picks the satisfiable-but-vulnerable 8.4.31 and
// triggers GHSA-qx2v-qp2m-jg93 (XSS via unescaped </style>).
func TestFrontendPostcssOverride(t *testing.T) {
	repoRoot := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(repoRoot, "desktop", "frontend", "package.json"))
	if err != nil {
		t.Fatalf("read desktop/frontend/package.json: %v", err)
	}
	text := string(body)

	if !strings.Contains(text, `"postcss"`) {
		t.Fatal(
			`desktop/frontend/package.json does not mention "postcss" anywhere; ` +
				`a pnpm.overrides entry like "postcss": ">=8.5.10" is required to ` +
				`pin the transitive dep against GHSA-qx2v-qp2m-jg93.`,
		)
	}
	// Loose match: the override block must declare a postcss range
	// of >=8.5.10 (or newer). We accept either ">=8.5.10" or a
	// single-version pin that's already past the fix line.
	rangeRe := regexp.MustCompile(`"postcss"\s*:\s*"[^"]*8\.5\.(1\d|[2-9]\d?)\d*"|"postcss"\s*:\s*">=\s*8\.5\.(1\d|[2-9])"`)
	if !rangeRe.MatchString(text) {
		t.Fatalf(
			`desktop/frontend/package.json does mention postcss but the version `+
				`range doesn't pin >= 8.5.10. The override must force at least `+
				`8.5.10 to dodge GHSA-qx2v-qp2m-jg93. Current package.json text: %s`,
			snippetAround(text, `"postcss"`),
		)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			// `go.mod` lives at the repo root and at desktop/. The
			// root one is the larger of the two (more lines), but
			// we only need to find the *containing* root, which is
			// the topmost go.mod walking up.
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate go.mod walking up from %s", dir)
		}
		dir = parent
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			t.Fatalf("non-digit in toolchain patch: %q", s)
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// snippetAround returns ~80 chars surrounding the first occurrence
// of needle so the test failure message points the operator at the
// offending line without dumping the whole file.
func snippetAround(text, needle string) string {
	i := strings.Index(text, needle)
	if i < 0 {
		return "<not found>"
	}
	start := i - 40
	if start < 0 {
		start = 0
	}
	end := i + 80
	if end > len(text) {
		end = len(text)
	}
	return text[start:end]
}
