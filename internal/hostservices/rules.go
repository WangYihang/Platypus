package hostservices

import (
	"cmp"
	"fmt"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A host's
// problems follow at its next collection.
const RulesVersion = 1

// Category is the findings' SecurityFinding.Category; with a dot it precedes
// a rule in SecurityFinding.CheckID.
const Category = "services"

const (
	failed  = "service_failed"
	looping = "service_looping"
)

var ruleset = hostaudit.Ruleset{Prefix: Category + ".", Category: Category, Rules: []hostaudit.Rule{
	{
		ID:          failed,
		Title:       "Service failed",
		Description: "The service or timed job ended with an error and does not run. A timed job stays failed until its next good run.",
		Remediation: "Read its last log lines with `journalctl -u NAME`, remove the cause and start it again. `systemctl reset-failed NAME` clears the state of one that is no longer needed.",
	},
	{
		ID:          looping,
		Title:       "Service keeps restarting",
		Description: "The service ends again and again and is restarted automatically, 3 or more times within 15 minutes. It never counts as failed, and what it offers comes and goes.",
		Remediation: "Read its log with `journalctl -u NAME` to see why it ends, and remove the cause.",
	},
}}

// Flags are the IDs of the rules, for filters.
func Flags() []string {
	out := make([]string, len(ruleset.Rules))
	for i, r := range ruleset.Rules {
		out[i] = r.ID
	}
	return out
}

// Rule returns a rule by its ID, an empty one for an ID of a newer release.
func Rule(id string) hostaudit.Rule {
	for _, r := range ruleset.Rules {
		if r.ID == id {
			return r
		}
	}
	return hostaudit.Rule{ID: id}
}

// Evaluate returns a finding for each rule that applies, with the services as
// evidence.
func Evaluate(items []*storage.AuditItem) []*storage.AuditFinding {
	h := hostaudit.Hits{}
	for _, it := range items {
		it.Item.(*Service).judge(h)
	}
	return ruleset.Findings(h)
}

// Problems returns what is wrong with each service.
func Problems(items []*storage.AuditItem, _ func(string) string) []*storage.Problem {
	var out []*storage.Problem
	for _, it := range items {
		s, h := it.Item.(*Service), hostaudit.Hits{}
		s.judge(h)
		out = append(out, ruleset.Problems(s.Name, s.Name, h)...)
	}
	return out
}

// results are how a run ended, by the word of systemd.
var results = map[string]string{
	"timeout":         "it did not start or stop in time",
	"oom-kill":        "out of memory",
	"watchdog":        "it stopped answering the watchdog",
	"start-limit-hit": "it was started too often in a short time",
	"resources":       "systemd could not prepare its start",
	"protocol":        "it did not report its start as expected",
}

// exitCodes are those that shells and systemd give a meaning.
var exitCodes = map[int]string{
	126: "a program could not be executed",
	127: "a program was not found",
	200: "its working directory could not be opened",
	203: "the program could not be started",
	216: "its group does not exist",
	217: "its user does not exist",
	226: "its sandbox could not be set up",
}

var signals = map[int]string{1: "HUP", 2: "INT", 3: "QUIT", 4: "ILL", 6: "ABRT", 7: "BUS", 8: "FPE", 9: "KILL", 11: "SEGV", 13: "PIPE", 15: "TERM"}

// reason is why it failed.
func (s *State) reason() string {
	switch {
	case s.Active == "crashed":
		return "it ended by itself"
	case results[s.Result] != "":
		return results[s.Result]
	case s.Signal != nil:
		what := "ended by signal"
		if s.Result == "core-dump" {
			what = "crashed with signal"
		}
		if name := signals[*s.Signal]; name != "" {
			return fmt.Sprintf("%s %d (%s)", what, *s.Signal, name)
		}
		return fmt.Sprintf("%s %d", what, *s.Signal)
	case s.ExitCode != nil && *s.ExitCode != 0:
		if meaning := exitCodes[*s.ExitCode]; meaning != "" {
			return fmt.Sprintf("exit code %d, %s", *s.ExitCode, meaning)
		}
		return fmt.Sprintf("exit code %d", *s.ExitCode)
	case s.Result == "exit-code" || s.Result == "signal":
		return "a command before or after the main program failed"
	}
	return cmp.Or(s.Result, "no reason known")
}
