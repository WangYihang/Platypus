package main

import "fmt"

const tighten = "run `task complexity:baseline` to lock it in"

// compare applies the ratchet rules to the current offenders against
// the baseline. problems fail the check; hints do not.
func compare(current, base []Finding) (problems, hints []string) {
	baseScore := scores(base)
	seen := map[string]bool{}
	for _, f := range current {
		seen[f.key()] = true
		old, ok := baseScore[f.key()]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("new offender %s: %d > %d; simplify it", f, f.Score, threshold))
		case f.Score > old:
			problems = append(problems, fmt.Sprintf("got worse %s: %d, baseline %d", f, f.Score, old))
		case f.Score < old:
			hints = append(hints, fmt.Sprintf("improved %s: %d, baseline %d; %s", f, f.Score, old, tighten))
		}
	}
	for _, b := range base {
		if !seen[b.key()] {
			problems = append(problems, fmt.Sprintf("stale baseline entry %s %s %s %s: gone or within the limit; %s",
				b.Lang, b.Metric, b.File, b.Func, tighten))
		}
	}
	return problems, hints
}

// growth lists the current offenders that would enter the baseline or
// raise their score in it.
func growth(current, base []Finding) []string {
	baseScore := scores(base)
	var out []string
	for _, f := range current {
		old, ok := baseScore[f.key()]
		if !ok {
			out = append(out, fmt.Sprintf("new %s: %d", f, f.Score))
		} else if f.Score > old {
			out = append(out, fmt.Sprintf("worse %s: %d, baseline %d", f, f.Score, old))
		}
	}
	return out
}

func scores(fs []Finding) map[string]int {
	m := make(map[string]int, len(fs))
	for _, f := range fs {
		m[f.key()] = f.Score
	}
	return m
}
