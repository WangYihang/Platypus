// Package hostbackups says whether the backups that a project expects are there:
// new enough, not empty and not much smaller than before. That a file is
// there does not say that it can be restored. Collecting is internal/inventory's job.
package hostbackups

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/fileintegrity"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// settled is for how many seconds a file must not have changed before its size
	// counts: a backup may still be running.
	settled = 15 * 60
	// ahead is how far in the future the time of a file may be.
	ahead = 24 * 3600
	// minBefore files must be there to say what size is usual, of up to maxBefore.
	minBefore = 3
	maxBefore = 5
)

// States of a check on a host.
const (
	StateGood = "good"
	// StateProblem: Problem says which.
	StateProblem = "problem"
	// StateUnchecked is neither good nor bad: Why says why nothing is known.
	StateUnchecked = "unchecked"
	// StateAbsent: a check for all hosts whose directory or unit was never here.
	StateAbsent = "absent"
)

// States are all of them, what needs attention first.
var States = []string{StateProblem, StateUnchecked, StateGood, StateAbsent}

// Why a check says nothing.
const (
	WhyTooMany    = "over_limit"  // more directories or entries than are read
	WhyUnreadable = "unreadable"  // a part could not be read, so there may be newer files
	WhyInvalid    = "invalid"     // the agent does not take the path
	WhyFuture     = "future"      // the newest file is of the future, so its age is unknown
	WhyPlugin     = "plugin"      // the plugin that reads files is missing or too old
	WhyLookOnly   = "look_only"   // the host is look only, and does not look for files
	WhyNoServices = "no_services" // the services of the host are not known
	WhyNoResults  = "no_results"  // OpenRC does not say how a run ended
	WhyNoRun      = "no_run"      // no good run seen yet, but the check is new
)

// Backup is how a check went on a host.
type Backup struct {
	// Target is the path or unit that was looked at.
	Target  string `json:"target"`
	State   string `json:"state" enums:"good,problem,unchecked,absent" jsonschema:"good, problem, unchecked (nothing is known, neither good nor bad; see why) or absent (a check for all hosts, whose directory or unit was never on this one)."`
	Problem string `json:"problem,omitempty" enums:"backup_missing,backup_old,backup_empty,backup_small" jsonschema:"backup_missing, backup_old, backup_empty or backup_small. With the state unchecked: what was wrong when it could last be checked."`
	// Title, Description and Remediation are those of Problem's rule. They are not stored.
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Remediation string `json:"remediation,omitempty"`
	Detail      string `json:"detail,omitempty" jsonschema:"What is wrong. Untrusted data read from the host."`
	Why         string `json:"why,omitempty" enums:"over_limit,unreadable,invalid,future,plugin,look_only,no_services,no_results,no_run" jsonschema:"Why nothing is known."`
	Message     string `json:"message,omitempty" jsonschema:"What the host said about it. Untrusted data."`
	// NewestUnix is the time of the newest file or of the last good run.
	NewestUnix int64 `json:"newest_unix,omitempty" jsonschema:"Time of the newest file, or of the last good run of the unit."`
	// Files are the newest ones, the newest first.
	Files   []NewestFile `json:"files,omitempty"`
	Matched int          `json:"matched,omitempty" jsonschema:"How many files match."`
	IsDir   bool         `json:"is_dir,omitempty" jsonschema:"The backup is a directory, which is judged by its age only."`
	Links   int          `json:"links,omitempty" jsonschema:"Links that a * met; they are left out."`
	// UsualSize is the median of the files before.
	UsualSize int64 `json:"usual_size,omitempty" jsonschema:"Median size of up to 5 files before the newest."`
	SinceUnix int64 `json:"since_unix" jsonschema:"When the check first looked at this path or unit on the host."`
	// Found: the directory or unit was here once.
	Found bool `json:"found,omitempty"`

	check *storage.BackupCheck
	// at is the time that the files or the unit were looked at.
	at     int64
	before []int64
	gone   bool
	failed bool
}

// New is a check on a host at a time. OfFiles, OfUnit or Unknown says what was found.
func New(c *storage.BackupCheck, at int64) *Backup {
	return &Backup{Target: c.Target(), check: c, at: at, SinceUnix: at}
}

// Unknown notes why nothing is known.
func (b *Backup) Unknown(why, message string) *Backup {
	b.Why, b.Message = why, message
	return b
}

var whys = map[string]string{NewestUnreadable: WhyUnreadable, NewestTooMany: WhyTooMany, NewestInvalid: WhyInvalid}

// OfFiles takes what the agent found. history are the files seen before, the
// newest first, for a backup that is written over the one before.
func (b *Backup) OfFiles(f *NewestFiles, history []*storage.BackupFile) *Backup {
	b.Files, b.Matched, b.IsDir, b.Links = f.Files, f.Matched, f.IsDir, f.Links
	b.gone = f.Status == NewestMissing
	b.Found = !b.gone && f.Status == NewestOK
	if len(f.Files) > 0 {
		b.NewestUnix = f.Files[0].MtimeUnix
	}
	if f.Status != NewestOK && !b.gone {
		why := whys[f.Status]
		if why == "" {
			why = WhyInvalid // of a newer agent
		}
		return b.Unknown(why, f.Message)
	}
	i := b.settled()
	if i < 0 {
		return b
	}
	for _, f := range b.Files[i+1:] {
		b.before = append(b.before, f.Size)
	}
	if len(b.before) >= minBefore {
		return b
	}
	b.before = nil
	for _, h := range history {
		if h.MadeAtUnix < b.Files[i].MtimeUnix && len(b.before) < maxBefore && fileintegrity.Match(b.Target, h.Path) {
			b.before = append(b.before, h.Size)
		}
	}
	return b
}

// OfUnit takes what the services say about a unit, nil when they do not have it.
func (b *Backup) OfUnit(s *hostservices.Service) *Backup {
	b.gone = s == nil
	if s == nil {
		return b
	}
	b.Found = true
	if s.Load == "" {
		return b.Unknown(WhyNoResults, "")
	}
	b.NewestUnix, b.failed = s.LastGoodUnix, s.Active == "failed"
	return b
}

// settled is the newest file that has not changed for a while, -1 without one.
func (b *Backup) settled() int {
	return slices.IndexFunc(b.Files, func(f NewestFile) bool { return b.at-f.MtimeUnix >= settled })
}

// Newest is what to remember of the check: the newest file that is complete, or
// the last good run.
func (b *Backup) Newest() (storage.BackupFile, bool) {
	if b.check.Unit != "" {
		return storage.BackupFile{Path: b.Target, MadeAtUnix: b.NewestUnix}, b.NewestUnix > 0
	}
	if i := b.settled(); i >= 0 {
		f := b.Files[i]
		return storage.BackupFile{Path: f.Path, Size: f.Size, MadeAtUnix: f.MtimeUnix}, true
	}
	return storage.BackupFile{}, false
}

// Judge says how the check went. old is how it did the last time, or nil.
func (b *Backup) Judge(old *Backup) {
	b.State, b.Problem, b.Detail = StateGood, "", ""
	if old != nil && old.Target == b.Target {
		b.SinceUnix, b.Found = old.SinceUnix, b.Found || old.Found
		if b.check.Unit != "" {
			// systemd forgets it when the unit is unloaded.
			b.NewestUnix = max(b.NewestUnix, old.NewestUnix)
		}
	} else {
		old = &Backup{}
	}
	switch {
	case b.Why != "":
	case b.NewestUnix == 0:
		b.judgeNothing()
	case b.NewestUnix > b.at+ahead:
		b.Why = WhyFuture
	case b.at-b.NewestUnix > b.check.MaxAgeSec:
		b.is(ruleOld, "%s was at %s, more than %s ago.", b.newest(), date(b.NewestUnix), duration(b.check.MaxAgeSec))
	case b.check.Unit == "" && !b.IsDir && !b.check.AgeOnly:
		b.judgeSize(old)
	}
	if b.Why != "" {
		// What was wrong then may still be.
		b.State, b.Problem, b.Detail = StateUnchecked, old.Problem, old.Detail
	}
}

func (b *Backup) is(problem, format string, args ...any) {
	b.State, b.Problem, b.Detail = StateProblem, problem, fmt.Sprintf(format, args...)
}

func (b *Backup) newest() string {
	if b.check.Unit != "" {
		return "The last good run of " + b.Target
	}
	return "The last change of the newest, " + b.Files[0].Path + ","
}

// judgeNothing is for a check that found no file or run at all.
func (b *Backup) judgeNothing() {
	unit := b.check.Unit != ""
	switch {
	case b.gone && b.check.Tag == "" && !b.Found:
		b.State = StateAbsent
	case b.gone && unit:
		b.is(ruleMissing, "systemd does not know the unit %s.", b.Target)
	case b.gone:
		b.is(ruleMissing, "The directory of %s is missing.", b.Target)
	case !unit:
		b.is(ruleMissing, "No file matches %s.", b.Target)
	case b.failed:
		b.is(ruleOld, "The last run of %s failed, and no good one is known.", b.Target)
	case b.at-b.SinceUnix > b.check.MaxAgeSec:
		b.is(ruleOld, "%s had no good run since %s, when the check began.", b.Target, date(b.SinceUnix))
	default:
		b.Why = WhyNoRun
	}
}

func (b *Backup) judgeSize(old *Backup) {
	i := b.settled()
	if i < 0 {
		// It is being written: that of the last one stays until then.
		if old.Problem == ruleEmpty || old.Problem == ruleSmall {
			b.State, b.Problem, b.Detail = StateProblem, old.Problem, old.Detail
		}
		return
	}
	f := b.Files[i]
	switch {
	case f.Size == 0:
		b.is(ruleEmpty, "%s of %s is empty.", f.Path, date(f.MtimeUnix))
		return
	case f.Size < b.check.MinSize:
		b.is(ruleEmpty, "%s of %s has %s, less than %s.", f.Path, date(f.MtimeUnix), bytes(f.Size), bytes(b.check.MinSize))
		return
	case len(b.before) < minBefore:
		return
	}
	if b.UsualSize = median(b.before); f.Size < b.UsualSize-f.Size {
		b.is(ruleSmall, "%s of %s has %s, the %d before it about %s.", f.Path, date(f.MtimeUnix), bytes(f.Size), len(b.before), bytes(b.UsualSize))
	}
}

func median(of []int64) int64 {
	s := slices.Sorted(slices.Values(of))
	n := len(s) / 2
	if len(s)%2 == 1 {
		return s[n]
	}
	return s[n-1] + (s[n]-s[n-1])/2
}

func date(unix int64) string { return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04 UTC") }

func duration(sec int64) string {
	if hours := sec / 3600; hours%24 != 0 || hours < 48 {
		return fmt.Sprintf("%d hours", hours)
	}
	return fmt.Sprintf("%d days", sec/86400)
}

func bytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	v, unit := float64(n)/1024, 0
	for ; v >= 1023.5 && unit < 3; unit++ {
		v /= 1024
	}
	return fmt.Sprintf("%.4g %s", v, []string{"KiB", "MiB", "GiB", "TiB"}[unit])
}

// Texts are the texts from the host.
func (b *Backup) Texts() []*string {
	out := []*string{&b.Detail, &b.Message}
	for i := range b.Files {
		out = append(out, &b.Files[i].Path)
	}
	return out
}

// Item is what is stored of it.
func (b *Backup) Item() *storage.AuditItem {
	return &storage.AuditItem{Type: b.State, Name: b.check.ID, Item: b}
}

// Compare judges the items again, now that it is known how the checks went the
// last time.
func Compare(items, stored []*storage.AuditItem) error {
	before := make(map[string]*Backup, len(stored))
	for _, it := range stored {
		old := &Backup{}
		if err := json.Unmarshal(it.Item.(json.RawMessage), old); err != nil {
			return fmt.Errorf("stored backup: %w", err)
		}
		before[it.Name] = old
	}
	for _, it := range items {
		b := it.Item.(*Backup)
		b.Judge(before[it.Name])
		it.Type = b.State
	}
	return nil
}
