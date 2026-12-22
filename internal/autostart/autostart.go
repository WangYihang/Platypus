// Package autostart holds what starts by itself on a host as the server
// keeps it (#443) and the rules that turn it into findings. The collector
// flags what it sees, here is how serious that is. Collecting is
// internal/inventory's job.
package autostart

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Audit is the head of one host's collection. The entries are kept
// apart, in storage's host_autostart_entries.
type Audit struct {
	CollectedAtUnix int64 `json:"collected_at_unix"`
	RulesVersion    int   `json:"rules_version"`
	EntriesTotal    int   `json:"entries_total"`
	// Kinds counts the entries by kind.
	Kinds map[string]int `json:"kinds"`
	// Users the entries run as, in name order, the first ones.
	Users []string `json:"users"`
	// Counts is what the collector left out on purpose, such as the units
	// that nothing starts.
	Counts map[string]int64 `json:"counts"`
	// Warnings are the files and lines that could not be read or
	// understood.
	Warnings []Warning `json:"warnings"`
	// EntriesDigest covers the entries, so a changed entry changes the
	// snapshot's content hash.
	EntriesDigest string `json:"entries_digest"`
	// OwnersMissing: the agent does not report who owns a file, so the
	// rules about owners found nothing.
	OwnersMissing bool `json:"owners_missing,omitempty"`

	// Incomplete: the collection did not cover everything;
	// IncompleteReasons says what is missing.
	Incomplete        bool     `json:"incomplete"`
	IncompleteReasons []string `json:"incomplete_reasons,omitempty"`
}

// Warning is about a file, or a line of it.
type Warning struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Line    int64  `json:"line,omitempty"`
	Message string `json:"message"`
}

func (w Warning) String() string {
	return strings.TrimPrefix(at(w.Path, w.Line)+": ", ": ") + w.Message
}

func at(path string, line int64) string {
	if line > 0 {
		return fmt.Sprintf("%s:%d", path, line)
	}
	return path
}

// RulesVersion changes when a rule is added or judges differently. A
// host's findings follow at its next collection.
const RulesVersion = 1

// CheckPrefix precedes a flag in SecurityFinding.CheckID.
const CheckPrefix = "autostart."

// Category is the findings' SecurityFinding.Category.
const Category = "autostart"

// rule is a flag of the collector and how serious it is.
type rule struct {
	hostaudit.Rule
	severity, confidence string
}

// agentJob is the file sys-cron-reboot writes: it downloads and starts
// the agent at boot.
const agentJob = "/etc/cron.d/platypus-agent"

// agentJobFlags are those that job has because of what it does.
var agentJobFlags = map[string]bool{
	"download_and_run": true, "runs_from_temp": true, "hidden_path": true, "root_runs_from_home": true,
}

// Judge sets the severity of the entry's flags. A flag this server does
// not know, from a newer collector, is low.
func Judge(e *storage.AutostartEntry) {
	for i := range e.Flags {
		f := &e.Flags[i]
		switch r, known := byFlag[f.Flag]; {
		case !known:
			f.Severity = storage.SeverityLow
		case e.Path == agentJob && agentJobFlags[f.Flag]:
			f.Severity = storage.SeverityInfo
		default:
			f.Severity = r.severity
		}
	}
}

// Evaluate returns a finding for each flag, with the entries that have it
// as evidence. The evidence says where, never the command: callers who
// may not see commands see it too. Judge must have been called.
func Evaluate(entries []*storage.AutostartEntry) []*storage.AuditFinding {
	hits := hostaudit.Hits{}
	for _, e := range entries {
		for _, f := range e.Flags {
			r, known := byFlag[f.Flag]
			if !known {
				r = rules[len(rules)-1]
			}
			hits.Add(r.ID, f.Severity, r.confidence, "%s", evidence(e, &f))
		}
	}
	return ruleset.Findings(hits)
}

func evidence(e *storage.AutostartEntry, f *storage.AutostartFlag) string {
	var b strings.Builder
	b.WriteString(at(e.Path, e.Line))
	if len(f.Lines) > 0 {
		b.WriteString(" line ")
		for i, n := range f.Lines {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprint(&b, n)
		}
		if more := f.Count - int64(len(f.Lines)); more > 0 {
			fmt.Fprintf(&b, " and %d more", more)
		}
	}
	switch {
	case e.Kind == storage.AutostartSudo && e.User != "":
		b.WriteString(", for " + e.User)
	case e.User != "":
		b.WriteString(", runs as " + e.User)
	}
	if !e.Enabled {
		b.WriteString(", disabled")
	}
	if _, known := byFlag[f.Flag]; !known {
		b.WriteString(", flag " + f.Flag)
	}
	if f.Severity == storage.SeverityInfo {
		b.WriteString(" (the job Platypus adds to start its agent at boot: check that the address in it is your server)")
	}
	return b.String()
}
