// complexity_ratchet keeps function complexity from growing in Go,
// TypeScript and Rust. New code must stay at or under the limit (15);
// functions that were already over it are listed in
// complexity-baseline.json and may only get simpler.
//
// Usage, from the repo root (Taskfile.yml passes the pinned tools):
//
//	task complexity:check                    # check against the baseline
//	task complexity:check -- go ts           # only some languages
//	task complexity:baseline                 # rewrite the baseline
//	task complexity:baseline ALLOW_GROW=1    # ...even if it grows
//
// Linters, all at threshold 15:
//
//	go    golangci-lint gocognit (cognitive) + gocyclo (cyclomatic), golangci.yml
//	ts    oxlint eslint/complexity (cyclomatic) on desktop/frontend/src, oxlintrc.json
//	rust  clippy cognitive_complexity on every examples/plugins crate built
//	      for wasm32, clippy.toml, one shared CARGO_TARGET_DIR
//
// A baseline entry is keyed by language, metric, file and function name,
// never by line, so edits elsewhere in a file do not disturb it. Go
// methods are named as the linter prints them, e.g. "(*Server).Run".
// Anonymous functions have no name of their own: a TypeScript arrow or
// function expression is keyed "<Enclosing>.<anonymous>" after the
// innermost named function around it ("<anonymous>" at the top level),
// and a Rust closure is keyed "<closure>". When several functions in one
// file share a key, the second and later ones in source order get "#2",
// "#3", and so on.
//
// Rules, checked by `task complexity:check`:
//
//   - a function over the limit that is not in the baseline fails;
//   - a baselined function whose score went up fails;
//   - a baselined function whose score went down passes, with a hint to
//     run `task complexity:baseline` and lock the gain in;
//   - a baseline entry whose function is gone or now within the limit
//     fails until the baseline is regenerated, so it only ever shrinks.
//
// `task complexity:baseline` refuses to add entries or raise scores
// unless ALLOW_GROW=1 is set, for a deliberate, reviewed exception.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

// threshold is the limit; a function scoring above it is an offender.
// The configs next to this file use the same number.
const threshold = 15

type options struct {
	baseline  string
	write     bool
	allowGrow bool
	langs     []string
	tools     tools
}

func main() {
	opts, err := parseFlags(os.Args[1:])
	if err == nil {
		err = run(opts)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "complexity_ratchet:", err)
		os.Exit(1)
	}
}

func parseFlags(args []string) (options, error) {
	var o options
	var langs string
	fs := flag.NewFlagSet("complexity_ratchet", flag.ContinueOnError)
	fs.StringVar(&o.baseline, "baseline", "complexity-baseline.json", "baseline file")
	fs.BoolVar(&o.write, "write", false, "regenerate the baseline instead of checking")
	fs.BoolVar(&o.allowGrow, "allow-grow", false, "with -write, allow new entries and higher scores")
	fs.StringVar(&langs, "langs", "go,ts,rust", "comma-separated languages to run")
	fs.StringVar(&o.tools.golangci, "golangci", "golangci-lint", "golangci-lint command")
	fs.StringVar(&o.tools.oxlint, "oxlint", "desktop/frontend/node_modules/.bin/oxlint", "oxlint binary")
	fs.StringVar(&o.tools.cargoTarget, "cargo-target-dir", "build/complexity-target", "shared CARGO_TARGET_DIR for clippy")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	o.langs = strings.Split(langs, ",")
	for _, l := range o.langs {
		if linters[l] == nil {
			return o, fmt.Errorf("unknown language %q (want go, ts or rust)", l)
		}
	}
	return o, nil
}

func run(o options) error {
	current, err := collect(o.langs, o.tools)
	if err != nil {
		return err
	}
	old, err := loadBaseline(o.baseline)
	if err != nil {
		return err
	}
	if o.write {
		return writeBaseline(o, current, old)
	}
	return check(current, onlyLangs(old, o.langs))
}

// collect runs each selected linter and returns its offenders, keyed.
func collect(langs []string, t tools) ([]Finding, error) {
	var all []Finding
	for _, l := range langs {
		fmt.Fprintf(os.Stderr, "→ complexity: %s\n", l)
		fs, err := linters[l](t)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l, err)
		}
		all = append(all, overLimit(fs)...)
	}
	assignOrdinals(all)
	return all, nil
}

func check(current, base []Finding) error {
	problems, hints := compare(current, base)
	for _, h := range hints {
		fmt.Println("hint:", h)
	}
	for _, p := range problems {
		fmt.Println("FAIL:", p)
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d complexity problem(s); limit is %d", len(problems), threshold)
	}
	fmt.Printf("complexity: ok (%d baselined offenders, limit %d)\n", len(current), threshold)
	return nil
}

func writeBaseline(o options, current, old []Finding) error {
	if grown := growth(current, onlyLangs(old, o.langs)); len(grown) > 0 && !o.allowGrow {
		for _, g := range grown {
			fmt.Println("grows:", g)
		}
		return errors.New("baseline would grow; fix the code, or rerun with ALLOW_GROW=1 for a reviewed exception")
	}
	next := append(exceptLangs(old, o.langs), current...)
	if err := saveBaseline(o.baseline, next); err != nil {
		return err
	}
	fmt.Printf("complexity: wrote %s (%d entries)\n", o.baseline, len(next))
	return nil
}
