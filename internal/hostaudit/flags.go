package hostaudit

import "github.com/WangYihang/Platypus/internal/storage"

// FlagRule is the rule for a flag of a collector and how serious it is.
type FlagRule struct {
	Rule
	Severity, Confidence string
}

// FlagRules is a ruleset with a rule for each flag a collector sets. The
// last one is for flags this server does not know.
type FlagRules struct {
	Ruleset
	rules []FlagRule
}

// NewFlagRules adds the rule for unknown flags to rules, whose findings are
// listed in this order.
func NewFlagRules(prefix, category string, notes map[string]string, rules ...FlagRule) FlagRules {
	rules = append(rules, FlagRule{Rule{
		ID:          "other",
		Title:       "The collector flagged something this server does not know",
		Description: "The collector on the host is newer than this server. The evidence names the flag.",
		Remediation: "Update the server.",
	}, storage.SeverityLow, ConfidenceMedium})
	plain := make([]Rule, len(rules))
	for i, r := range rules {
		plain[i] = r.Rule
	}
	return FlagRules{Ruleset{Prefix: prefix, Category: category, Rules: plain, Notes: notes}, rules}
}

// For returns the rule for a flag, and false with the last one for a flag
// this server does not know.
func (fr FlagRules) For(flag string) (FlagRule, bool) {
	last := len(fr.rules) - 1
	for _, r := range fr.rules[:last] {
		if r.ID == flag {
			return r, true
		}
	}
	return fr.rules[last], false
}

// Flags lists the flags that have a rule.
func (fr FlagRules) Flags() []string {
	out := make([]string, len(fr.rules)-1)
	for i := range out {
		out[i] = fr.rules[i].ID
	}
	return out
}
