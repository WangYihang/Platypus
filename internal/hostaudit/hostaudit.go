// Package hostaudit turns what rules found in a host's inventory into
// security findings: one per rule, with the places as evidence.
package hostaudit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Confidence of a hit: high when the host itself says so, medium when it
// was worked out, low when it rests on an assumption.
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

const (
	// MaxEvidence lines are kept per finding, the most severe first; one
	// more says how many are not shown.
	MaxEvidence     = 20
	MaxEvidenceLine = 400
)

// Severities from the least to the most severe.
var Severities = []string{
	storage.SeverityInfo, storage.SeverityLow, storage.SeverityMedium, storage.SeverityHigh, storage.SeverityCritical,
}

// Rule is what a finding says, whatever host it is about.
type Rule struct {
	ID, Title, Description, Remediation string
}

// Rule returns the rule with this ID, the zero one if there is none.
func (r Ruleset) Rule(id string) Rule {
	for _, rule := range r.Rules {
		if rule.ID == id {
			return rule
		}
	}
	return Rule{}
}

// Hit is one place a rule applies to.
type Hit struct{ Severity, Confidence, Evidence string }

// Hits are the places by rule id.
type Hits map[string][]Hit

// Add notes a place a rule applies to.
func (h Hits) Add(rule, severity, confidence, format string, args ...any) {
	line := OneLine(fmt.Sprintf(format, args...))
	h[rule] = append(h[rule], Hit{severity, confidence, line})
}

// OneLine keeps evidence to a line of its own: the parts that come from
// the host cannot add one.
func OneLine(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }), " ")
	if len(s) > MaxEvidenceLine {
		s = strings.ToValidUTF8(s[:MaxEvidenceLine], "") + "...[cut]"
	}
	return s
}

// Ruleset is the rules of one kind of audit.
type Ruleset struct {
	// Prefix precedes a rule's id in SecurityFinding.CheckID.
	Prefix   string
	Category string
	// Rules in the order their findings are listed in.
	Rules []Rule
	// Notes are added to the description of a finding with that
	// confidence.
	Notes map[string]string
}

// Findings returns a finding for each rule that has hits.
func (rs Ruleset) Findings(all Hits) []*storage.AuditFinding {
	var out []*storage.AuditFinding
	for _, r := range rs.Rules {
		if hits := all[r.ID]; len(hits) > 0 {
			out = append(out, rs.finding(r, hits))
		}
	}
	return out
}

func (rs Ruleset) finding(r Rule, hits []Hit) *storage.AuditFinding {
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return slices.Index(Severities, b.Severity) - slices.Index(Severities, a.Severity)
	})
	top := hits[0]
	// The best supported of the most severe ones.
	for _, h := range hits {
		if h.Severity == top.Severity && ConfidenceRank(h.Confidence) > ConfidenceRank(top.Confidence) {
			top = h
		}
	}
	lines := make([]string, 0, MaxEvidence+1)
	for _, h := range hits[:min(len(hits), MaxEvidence)] {
		lines = append(lines, h.Evidence)
	}
	if more := len(hits) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("... and %d more", more))
	}
	description := r.Description
	if note := rs.Notes[top.Confidence]; note != "" {
		description += "\n\n" + note
	}
	return &storage.AuditFinding{
		Confidence: top.Confidence,
		SecurityFinding: storage.SecurityFinding{
			FindingID: rs.Prefix + r.ID, CheckID: rs.Prefix + r.ID, Category: rs.Category, Severity: top.Severity,
			Title: r.Title, Description: description, Evidence: strings.Join(lines, "\n"), Remediation: r.Remediation,
		},
	}
}

// Problems returns a problem of item for each rule that has a hit, with the
// evidence as its detail. name is what people call the item.
func (rs Ruleset) Problems(item, name string, all Hits) []*storage.Problem {
	var out []*storage.Problem
	for _, f := range rs.Findings(all) {
		out = append(out, &storage.Problem{
			Item: item, Name: name, Problem: strings.TrimPrefix(f.CheckID, rs.Prefix), Severity: f.Severity, Title: f.Title,
			Detail: strings.ReplaceAll(f.Evidence, "\n", "; "),
		})
	}
	return out
}

// ConfidenceRank orders confidences, the best supported highest.
func ConfidenceRank(c string) int {
	return slices.Index([]string{ConfidenceLow, ConfidenceMedium, ConfidenceHigh}, c)
}
