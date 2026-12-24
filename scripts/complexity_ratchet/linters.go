package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	configDir   = "scripts/complexity_ratchet"
	frontendDir = "desktop/frontend"
)

type tools struct {
	golangci    string // command line, e.g. "go run github.com/...@v2.16.0"
	oxlint      string
	cargoTarget string
}

// linters maps a language to the function that runs its linter and
// returns every function it scored; collect drops those within limit.
var linters = map[string]func(tools) ([]Finding, error){
	"go":   runGolangci,
	"ts":   runOxlint,
	"rust": runClippy,
}

// runTool runs a linter and returns its stdout; its stderr goes to
// ours. Exit status 1 is how oxlint says "found something", so it is
// not an error here; a broken run shows up as output that does not
// parse. (golangci-lint is told to exit 0 on findings, so that `go run`
// does not print a stray "exit status 1".)
func runTool(dir string, env []string, argv ...string) ([]byte, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		err = nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", strings.Join(argv, " "), err)
	}
	return out, nil
}

// ---------- Go: golangci-lint gocognit + gocyclo ----------

func runGolangci(t tools) ([]Finding, error) {
	tmp, err := os.CreateTemp("", "complexity-golangci-*.json")
	if err != nil {
		return nil, err
	}
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmp.Name()) }()
	argv := append(strings.Fields(t.golangci), "run", "-c", configDir+"/golangci.yml",
		"--output.json.path", tmp.Name(), "--show-stats=false", "--issues-exit-code=0", "./...")
	if _, err := runTool(".", nil, argv...); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp.Name())
	if err != nil {
		return nil, err
	}
	return parseGolangci(data)
}

var golangciText = regexp.MustCompile("complexity (\\d+) of func `([^`]+)`")

var golangciMetric = map[string]string{"gocognit": "cognitive", "gocyclo": "cyclomatic"}

func parseGolangci(data []byte) ([]Finding, error) {
	var out struct {
		Issues []struct {
			FromLinter, Text string
			Pos              struct {
				Filename     string
				Line, Column int
			}
		}
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("golangci-lint output: %w", err)
	}
	var fs []Finding
	for _, is := range out.Issues {
		m := golangciText.FindStringSubmatch(is.Text)
		metric := golangciMetric[is.FromLinter]
		if m == nil || metric == "" {
			return nil, fmt.Errorf("unexpected golangci-lint issue (%s) %s: %s", is.FromLinter, is.Pos.Filename, is.Text)
		}
		score, _ := strconv.Atoi(m[1])
		fs = append(fs, Finding{Lang: "go", Metric: metric, File: is.Pos.Filename, Func: m[2],
			Score: score, Line: is.Pos.Line, Col: is.Pos.Column})
	}
	return fs, nil
}

// ---------- TypeScript: oxlint eslint/complexity ----------

// The config sets max 0, so oxlint reports every function. Only those
// over the limit are kept, but the rest are needed to name anonymous
// functions after the named function that encloses them.
func runOxlint(t tools) ([]Finding, error) {
	bin, err := filepath.Abs(t.oxlint)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(bin); err != nil {
		return nil, fmt.Errorf("%w; run `cd %s && pnpm install --frozen-lockfile`", err, frontendDir)
	}
	cfg, _ := filepath.Abs(configDir + "/oxlintrc.json")
	out, err := runTool(frontendDir, nil, bin, "-c", cfg, "--format", "json", "src")
	if err != nil {
		return nil, err
	}
	return parseOxlint(out, frontendDir)
}

var oxlintText = regexp.MustCompile("^[a-z ]*?(?: `([^`]+)`)? has a complexity of (\\d+)\\.")

type oxFunc struct {
	Finding
	start, end int
}

func parseOxlint(data []byte, dir string) ([]Finding, error) {
	var out struct {
		Diagnostics []struct {
			Message, Code, Filename string
			Labels                  []struct {
				Span struct{ Offset, Length, Line, Column int }
			}
		}
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("oxlint output: %w", err)
	}
	var fns []oxFunc
	for _, d := range out.Diagnostics {
		m := oxlintText.FindStringSubmatch(d.Message)
		if d.Code != "eslint(complexity)" || m == nil || len(d.Labels) == 0 {
			return nil, fmt.Errorf("unexpected oxlint diagnostic %s: %s", d.Filename, d.Message)
		}
		score, _ := strconv.Atoi(m[2])
		s := d.Labels[0].Span
		fns = append(fns, oxFunc{
			Lang: "ts", Metric: "cyclomatic", File: path.Join(dir, d.Filename),
			Func: m[1], Score: score, Line: s.Line, Col: s.Column,
			start: s.Offset, end: s.Offset + s.Length,
		})
	}
	fs := make([]Finding, len(fns))
	for i, f := range fns {
		if f.Func == "" {
			f.Func = anonymousName(fns, f)
		}
		fs[i] = f.Finding
	}
	return fs, nil
}

// anonymousName names an anonymous function after the innermost named
// function in the same file whose span contains it.
func anonymousName(fns []oxFunc, f oxFunc) string {
	var best *oxFunc
	for i := range fns {
		g := &fns[i]
		inside := g.File == f.File && g.start <= f.start && f.end <= g.end
		if g.Func != "" && inside && (best == nil || g.end-g.start < best.end-best.start) {
			best = g
		}
	}
	if best == nil {
		return "<anonymous>"
	}
	return best.Func + ".<anonymous>"
}

// ---------- Rust: clippy cognitive_complexity ----------

func runClippy(t tools) ([]Finding, error) {
	crates, _ := filepath.Glob("examples/plugins/*/Cargo.toml")
	optional, _ := filepath.Glob("plugins/optional/*/Cargo.toml")
	system, _ := filepath.Glob("plugins/system/*/Cargo.toml")
	shared, _ := filepath.Glob("plugins/shared/*/Cargo.toml")
	target, _ := filepath.Abs(t.cargoTarget)
	conf, _ := filepath.Abs(configDir)
	env := []string{"CARGO_TARGET_DIR=" + target, "CLIPPY_CONF_DIR=" + conf}
	var fs []Finding
	for _, manifest := range slices.Concat(crates, optional, system, shared) {
		dir := filepath.ToSlash(filepath.Dir(manifest))
		out, err := runTool(dir, env, "cargo", "clippy", "-q", "--release",
			"--target", "wasm32-unknown-unknown", "--message-format=json",
			"--", "-A", "clippy::all", "-W", "clippy::cognitive_complexity")
		if err != nil {
			return nil, err
		}
		found, err := parseClippy(out, dir)
		if err != nil {
			return nil, err
		}
		fs = append(fs, found...)
	}
	return fs, nil
}

var (
	clippyScore = regexp.MustCompile(`cognitive complexity of \((\d+)/\d+\)`)
	identifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

type clippySpan struct {
	FileName    string `json:"file_name"`
	LineStart   int    `json:"line_start"`
	ColumnStart int    `json:"column_start"`
	IsPrimary   bool   `json:"is_primary"`
	Text        []struct {
		Text           string
		HighlightStart int `json:"highlight_start"`
		HighlightEnd   int `json:"highlight_end"`
	}
}

func parseClippy(data []byte, dir string) ([]Finding, error) {
	var fs []Finding
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var line struct {
			Reason  string
			Message struct {
				Message string
				Code    *struct{ Code string }
				Spans   []clippySpan
			}
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			return nil, fmt.Errorf("cargo output: %w", err)
		}
		msg := line.Message
		if line.Reason != "compiler-message" || msg.Code == nil || msg.Code.Code != "clippy::cognitive_complexity" {
			continue
		}
		f, err := clippyFinding(msg.Message, msg.Spans, dir)
		if err != nil {
			return nil, err
		}
		fs = append(fs, f)
	}
	return fs, sc.Err()
}

func clippyFinding(message string, spans []clippySpan, dir string) (Finding, error) {
	m := clippyScore.FindStringSubmatch(message)
	for _, s := range spans {
		if m == nil || !s.IsPrimary || len(s.Text) == 0 {
			continue
		}
		score, _ := strconv.Atoi(m[1])
		return Finding{Lang: "rust", Metric: "cognitive", File: path.Join(dir, s.FileName),
			Func: highlighted(s), Score: score, Line: s.LineStart, Col: s.ColumnStart}, nil
	}
	return Finding{}, fmt.Errorf("unexpected clippy message in %s: %s", dir, message)
}

// highlighted returns the function name the span points at, or
// "<closure>" when it points at something that is not a name.
func highlighted(s clippySpan) string {
	t := s.Text[0]
	r := []rune(t.Text)
	if t.HighlightStart < 1 || t.HighlightEnd > len(r)+1 || t.HighlightStart >= t.HighlightEnd {
		return "<closure>"
	}
	name := string(r[t.HighlightStart-1 : t.HighlightEnd-1])
	if !identifier.MatchString(name) {
		return "<closure>"
	}
	return name
}
