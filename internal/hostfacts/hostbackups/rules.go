package hostbackups

import (
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A host's
// problems follow at its next collection.
const RulesVersion = 1

const (
	ruleMissing = "backup_missing"
	ruleOld     = "backup_old"
	ruleEmpty   = "backup_empty"
	ruleSmall   = "backup_small"
)

// noRestore is what a check does not say.
const noRestore = " The check only shows that a file is there, not that it can be restored."

var ruleset = hostaudit.Ruleset{Prefix: "backups.", Rules: []hostaudit.Rule{
	{
		ID:          ruleMissing,
		Title:       "Backup missing",
		Description: "The directory or unit of the check is not there, or no file matches its path." + noRestore,
		Remediation: "See whether the job runs, whether its disk or share is mounted, and whether the path of the check is right.",
	},
	{
		ID:          ruleOld,
		Title:       "Backup too old",
		Description: "The newest file, or the last good run of the unit, is older than the check allows." + noRestore,
		Remediation: "Look at the job that makes it: its log, its timer or its line in cron, and the space left on the target.",
	},
	{
		ID:          ruleEmpty,
		Title:       "Backup empty or too small",
		Description: "The newest file is empty or smaller than the check allows, and has not changed for 15 minutes." + noRestore,
		Remediation: "Look at the log of the job. A dump that is empty often could not log in, or the disk was full.",
	},
	{
		ID:          ruleSmall,
		Title:       "Backup much smaller than before",
		Description: "The newest file has less than half of the usual size, the median of up to 5 files before it." + noRestore,
		Remediation: "See whether data is missing in it. After a cleanup it can be right: then mark it as expected.",
	},
}}

var severities = map[string]string{
	ruleMissing: storage.SeverityHigh, ruleOld: storage.SeverityHigh, ruleEmpty: storage.SeverityHigh, ruleSmall: storage.SeverityMedium,
}

// Rule returns a rule by its ID, an empty one for an ID of a newer release.
func Rule(id string) hostaudit.Rule { return ruleset.Rule(id) }

// Problems returns what is wrong with each backup, at most one thing.
func Problems(items []*storage.AuditItem, _ func(string) string) []*storage.Problem {
	var out []*storage.Problem
	for _, it := range items {
		b := it.Item.(*Backup)
		if b.Problem == "" {
			continue
		}
		h := hostaudit.Hits{}
		h.Add(b.Problem, severities[b.Problem], hostaudit.ConfidenceHigh, "%s", b.Detail)
		out = append(out, ruleset.Problems(b.check.ID, b.check.Name, h)...)
	}
	return out
}
