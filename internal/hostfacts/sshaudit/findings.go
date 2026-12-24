package sshaudit

import (
	"github.com/WangYihang/Platypus/internal/hostaudit"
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
	ConfidenceHigh   = hostaudit.ConfidenceHigh
	ConfidenceMedium = hostaudit.ConfidenceMedium
	ConfidenceLow    = hostaudit.ConfidenceLow
)

var ruleset = hostaudit.Ruleset{
	Prefix: CheckPrefix, Category: Category, Rules: Rules,
	Notes: map[string]string{
		ConfidenceMedium: "Confidence: medium. This was worked out from the configuration files, or applies only when a Match block does; sshd did not confirm it.",
		ConfidenceLow:    "Confidence: low. sshd -T could not be run, and the files do not set this: it is the default documented in sshd_config(5), which this sshd may not share.",
	},
}

type evaluation struct {
	audit  *Audit
	keys   []*storage.SSHKey
	shared storage.SharedKeys
	hits   hostaudit.Hits
}

func (e *evaluation) hit(rule, severity, confidence, format string, args ...any) {
	e.hits.Add(rule, severity, confidence, format, args...)
}

// Evaluate runs every rule. keys are the host's keys, shared those the
// project's other hosts have too. A rule gives at most one finding,
// with the places it applies to as evidence.
func Evaluate(a *Audit, keys []*storage.SSHKey, shared storage.SharedKeys) []*storage.AuditFinding {
	e := &evaluation{audit: a, keys: keys, shared: shared, hits: hostaudit.Hits{}}
	e.sshdSettings()
	e.algorithms()
	e.sshdFiles()
	e.hostKeys()
	e.accounts()
	e.authorizedKeys()
	e.sharedKeys()
	return ruleset.Findings(e.hits)
}
