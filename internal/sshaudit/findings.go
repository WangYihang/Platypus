package sshaudit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A
// host's findings follow at its next collection.
const RulesVersion = 1

// CheckPrefix precedes a rule's id in SecurityFinding.CheckID.
const CheckPrefix = "ssh_audit."

// Category is the findings' SecurityFinding.Category.
const Category = "ssh"

// Confidence of a finding: high when sshd or the file itself says so,
// medium when it was worked out from the configuration files, low when
// it rests on a default value sshd did not confirm.
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

var confidenceNotes = map[string]string{
	ConfidenceMedium: "Confidence: medium. This was worked out from the configuration files, or applies only when a Match block does; sshd did not confirm it.",
	ConfidenceLow:    "Confidence: low. sshd -T could not be run, and the files do not set this: it is the default documented in sshd_config(5), which this sshd may not share.",
}

const (
	// maxEvidence lines are kept per finding, the most severe first; one
	// more says how many are not shown.
	maxEvidence     = 20
	maxEvidenceLine = 400
)

// severities from the least to the most severe.
var severities = []string{
	storage.SeverityInfo, storage.SeverityLow, storage.SeverityMedium, storage.SeverityHigh, storage.SeverityCritical,
}

// Rule is what a finding says, whatever host it is about.
type Rule struct {
	ID, Title, Description, Remediation string
}

// hit is one place a rule applies to.
type hit struct{ severity, confidence, evidence string }

type evaluation struct {
	audit  *Audit
	keys   []*storage.SSHKey
	shared storage.SharedKeys
	hits   map[string][]hit
}

func (e *evaluation) hit(rule, severity, confidence, format string, args ...any) {
	line := oneLine(fmt.Sprintf(format, args...))
	e.hits[rule] = append(e.hits[rule], hit{severity, confidence, line})
}

// oneLine keeps evidence to a line of its own: the parts that come from
// the host cannot add one.
func oneLine(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }), " ")
	if len(s) > maxEvidenceLine {
		s = strings.ToValidUTF8(s[:maxEvidenceLine], "") + "...[cut]"
	}
	return s
}

// Evaluate runs every rule. keys are the host's keys, shared those the
// project's other hosts have too. A rule gives at most one finding,
// with the places it applies to as evidence.
func Evaluate(a *Audit, keys []*storage.SSHKey, shared storage.SharedKeys) []*storage.SSHFinding {
	e := &evaluation{audit: a, keys: keys, shared: shared, hits: map[string][]hit{}}
	e.sshdSettings()
	e.algorithms()
	e.sshdFiles()
	e.hostKeys()
	e.accounts()
	e.authorizedKeys()
	e.sharedKeys()
	var out []*storage.SSHFinding
	for _, r := range Rules {
		if hits := e.hits[r.ID]; len(hits) > 0 {
			out = append(out, finding(r, hits))
		}
	}
	return out
}

func finding(r Rule, hits []hit) *storage.SSHFinding {
	slices.SortStableFunc(hits, func(a, b hit) int {
		return slices.Index(severities, b.severity) - slices.Index(severities, a.severity)
	})
	top := hits[0]
	// The best supported of the most severe ones.
	for _, h := range hits {
		if h.severity == top.severity && confidenceRank(h.confidence) > confidenceRank(top.confidence) {
			top = h
		}
	}
	lines := make([]string, 0, maxEvidence+1)
	for _, h := range hits[:min(len(hits), maxEvidence)] {
		lines = append(lines, h.evidence)
	}
	if more := len(hits) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("... and %d more", more))
	}
	description := r.Description
	if note := confidenceNotes[top.confidence]; note != "" {
		description += "\n\n" + note
	}
	return &storage.SSHFinding{
		Confidence: top.confidence,
		SecurityFinding: storage.SecurityFinding{
			FindingID: CheckPrefix + r.ID, CheckID: CheckPrefix + r.ID, Category: Category, Severity: top.severity,
			Title: r.Title, Description: description, Evidence: strings.Join(lines, "\n"), Remediation: r.Remediation,
		},
	}
}

func confidenceRank(c string) int {
	return slices.Index([]string{ConfidenceLow, ConfidenceMedium, ConfidenceHigh}, c)
}
