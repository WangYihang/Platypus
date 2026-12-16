package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fn(name string, score, line int) Finding {
	return Finding{Lang: "go", Metric: "cognitive", File: "a.go", Func: name, Score: score, Line: line}
}

func TestKeyIgnoresLine(t *testing.T) {
	if fn("f", 20, 1).key() != fn("f", 30, 99).key() {
		t.Fatal("key must not depend on line or score")
	}
}

func TestAssignOrdinals(t *testing.T) {
	// Input out of source order; ordinals follow line order.
	fs := []Finding{fn("init", 20, 50), fn("other", 20, 30), fn("init", 20, 10), fn("init", 20, 90)}
	assignOrdinals(fs)
	var got []string
	for _, f := range fs {
		got = append(got, f.Func)
	}
	want := []string{"init", "other", "init#2", "init#3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOverLimit(t *testing.T) {
	got := overLimit([]Finding{fn("a", threshold, 1), fn("b", threshold+1, 2)})
	if len(got) != 1 || got[0].Func != "b" {
		t.Fatalf("got %v", got)
	}
}

func TestCompareRules(t *testing.T) {
	base := []Finding{fn("same", 20, 0), fn("worse", 20, 0), fn("better", 20, 0), fn("gone", 20, 0)}
	current := []Finding{fn("same", 20, 1), fn("worse", 21, 2), fn("better", 18, 3), fn("fresh", 16, 4)}
	problems, hints := compare(current, base)

	wantProblems := []string{"got worse go cognitive a.go:2 worse", "new offender go cognitive a.go:4 fresh", "stale baseline entry go cognitive a.go gone"}
	if len(problems) != len(wantProblems) {
		t.Fatalf("problems = %q", problems)
	}
	for i, w := range wantProblems {
		if !strings.HasPrefix(problems[i], w) {
			t.Errorf("problem %d = %q, want prefix %q", i, problems[i], w)
		}
	}
	if len(hints) != 1 || !strings.Contains(hints[0], "better") || !strings.Contains(hints[0], "task complexity:baseline") {
		t.Errorf("hints = %q", hints)
	}
}

func TestCompareClean(t *testing.T) {
	base := []Finding{fn("f", 20, 0)}
	if p, h := compare([]Finding{fn("f", 20, 7)}, base); len(p)+len(h) != 0 {
		t.Fatalf("problems %q hints %q", p, h)
	}
}

func TestGrowth(t *testing.T) {
	base := []Finding{fn("f", 20, 0), fn("g", 20, 0)}
	got := growth([]Finding{fn("f", 19, 0), fn("g", 21, 0), fn("h", 16, 0)}, base)
	if len(got) != 2 || !strings.HasPrefix(got[0], "worse") || !strings.HasPrefix(got[1], "new") {
		t.Fatalf("got %q", got)
	}
}

func TestWriteBaselineRefusesGrowth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "b.json")
	ts := Finding{Lang: "ts", Metric: "cyclomatic", File: "x.ts", Func: "X", Score: 30}
	if err := saveBaseline(path, []Finding{fn("f", 20, 0), ts}); err != nil {
		t.Fatal(err)
	}
	o := options{baseline: path, langs: []string{"go"}}

	if err := writeBaseline(o, []Finding{fn("f", 21, 0)}, mustLoad(t, path)); err == nil {
		t.Fatal("raised score was accepted without -allow-grow")
	}
	o.allowGrow = true
	if err := writeBaseline(o, []Finding{fn("f", 21, 0)}, mustLoad(t, path)); err != nil {
		t.Fatal(err)
	}
	o.allowGrow = false
	if err := writeBaseline(o, nil, mustLoad(t, path)); err != nil {
		t.Fatal(err)
	}
	// Shrinking go must not touch the ts entries it did not run.
	if got := mustLoad(t, path); !reflect.DeepEqual(got, []Finding{ts}) {
		t.Fatalf("baseline = %v", got)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), `"line"`) {
		t.Fatalf("baseline must not record lines:\n%s", data)
	}
}

func TestLangFilters(t *testing.T) {
	ts := Finding{Lang: "ts", Func: "X"}
	all := []Finding{fn("f", 20, 0), ts}
	if got := onlyLangs(all, []string{"ts"}); !reflect.DeepEqual(got, []Finding{ts}) {
		t.Fatalf("onlyLangs = %v", got)
	}
	if got := exceptLangs(all, []string{"ts"}); len(got) != 1 || got[0].Lang != "go" {
		t.Fatalf("exceptLangs = %v", got)
	}
	if len(all) != 2 {
		t.Fatal("filters must not modify their input")
	}
}

func TestParseFlagsRejectsUnknownLang(t *testing.T) {
	if _, err := parseFlags([]string{"-langs", "go,cobol"}); err == nil {
		t.Fatal("want error")
	}
}

func mustLoad(t *testing.T, path string) []Finding {
	t.Helper()
	fs, err := loadBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}
