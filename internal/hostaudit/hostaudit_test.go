package hostaudit

import (
	"fmt"
	"strings"
	"testing"
)

func TestFindings(t *testing.T) {
	rs := Ruleset{
		Prefix: "x.", Category: "c", Rules: []Rule{{ID: "b", Description: "B."}, {ID: "a", Description: "A."}, {ID: "none"}},
		Notes: map[string]string{ConfidenceLow: "Not sure."},
	}
	hits := Hits{}
	for i := range MaxEvidence + 30 {
		hits.Add("a", "low", ConfidenceLow, "place %d", i)
	}
	hits.Add("a", "high", ConfidenceLow, "worst\nforged line")
	hits.Add("a", "high", ConfidenceHigh, "%s", strings.Repeat("é", MaxEvidenceLine))
	hits.Add("b", "info", ConfidenceLow, "b")

	found := rs.Findings(hits)
	if len(found) != 2 || found[0].CheckID != "x.b" || found[1].FindingID != "x.a" {
		t.Fatalf("findings = %+v", found)
	}
	if b := found[0]; b.Severity != "info" || b.Description != "B.\n\nNot sure." || b.Category != "c" {
		t.Errorf("b = %+v", b)
	}
	// The most severe, with the confidence of the best supported of them.
	a := found[1]
	if a.Severity != "high" || a.Confidence != ConfidenceHigh || a.Description != "A." {
		t.Errorf("a = %+v", a)
	}
	lines := strings.Split(a.Evidence, "\n")
	if len(lines) != MaxEvidence+1 || lines[0] != "worst forged line" || !strings.HasSuffix(lines[1], "...[cut]") ||
		strings.Contains(lines[1], "\ufffd") || lines[MaxEvidence] != fmt.Sprintf("... and %d more", 32) {
		t.Errorf("evidence = %q", lines)
	}
}
