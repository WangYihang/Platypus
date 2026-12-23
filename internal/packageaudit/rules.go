package packageaudit

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A host's
// findings follow at its next collection.
const RulesVersion = 3

// Category is the findings' SecurityFinding.Category; with a dot it precedes
// a flag in SecurityFinding.CheckID.
const Category = "package_audit"

const (
	high   = storage.SeverityHigh
	medium = storage.SeverityMedium
	low    = storage.SeverityLow
	sure   = hostaudit.ConfidenceHigh
	likely = hostaudit.ConfidenceMedium
)

const (
	securityUpdatesPending = "security_updates_pending"
	listsOutdated          = "lists_outdated"
	repositoryNotSigned    = "repository_not_signed"
	repositoryWritable     = "repository_writable"
	restartNeeded          = "restart_needed"
	repositoryOverHTTP     = "repository_over_http"
	filesChanged           = "files_changed"
)

var rules = hostaudit.NewFlagRules(Category+".", Category,
	nil,
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          repositoryWritable,
		Title:       "Others than root can change where packages come from",
		Description: "Whoever can write to a repository file or a key can have this host install packages of their own as root.",
		Remediation: "Give the file or directory to root with `chown root:root`, and close it with `chmod go-w`. Check that its content is what you expect.",
	}, Severity: high, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          repositoryNotSigned,
		Title:       "Packages of a repository are installed without a check of who made them",
		Description: "The check of the signature is turned off. Whoever controls the server can have this host install anything as root; over plain HTTP, so can everyone on the way.",
		Remediation: "Add the key of the repository and turn the check on again: remove the setting that the evidence names.",
	}, Severity: high, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          securityUpdatesPending,
		Title:       "Security updates are not installed",
		Description: "The distribution has published fixes for security flaws in installed packages. There may be more since the host last refreshed its package lists.",
		Remediation: "Install them: `apt upgrade`, `dnf upgrade --security` or `zypper patch --category security`; on Windows under Settings, Windows Update, or with `sconfig` on a server without a desktop. Windows usually has to restart after that.",
	}, Severity: medium, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          listsOutdated,
		Title:       "The host has not looked for updates for a long time",
		Description: "The number of pending updates is as old as the package lists of the host, on Windows as its last search, so newer fixes are not in it.",
		Remediation: "Refresh the lists with `apt update`, `dnf makecache`, `zypper refresh`, `apk update` or, on Arch, `pacman -Syu`, which installs the updates too. On Windows, search under Settings, Windows Update, and check that the host reaches Microsoft or its WSUS server. Find out why it does not happen by itself.",
	}, Severity: medium, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          restartNeeded,
		Title:       "The host needs a restart to finish an update",
		Description: "Fixes in the kernel, or in what the system asks a restart for, do not work before that. Windows installs no further updates until then.",
		Remediation: "Restart the host when it suits.",
	}, Severity: medium, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          repositoryOverHTTP,
		Title:       "Packages are fetched over plain HTTP",
		Description: "Signatures protect the packages. But someone on the way sees which ones this host installs, and can hold updates back.",
		Remediation: "Use https:// in the address if the server offers it.",
	}, Severity: low, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          filesChanged,
		Title:       "Programs or libraries are not what their package installed",
		Description: "Their content differs from the checksum in the package database. The usual cause is harmless: a customised image, or software that patches or replaces files of packages. It can also be a program that an intruder replaced. This finding stays until a new check finds none.",
		Remediation: "Find out who changed the files. If nobody did on purpose, treat the host as taken over; otherwise install the package again, such as with `apt install --reinstall` or `dnf reinstall`, and check again.",
	}, Severity: medium, Confidence: likely},
)

// Flags lists the flags that have a rule.
func Flags() []string { return rules.Flags() }

const day = 24 * time.Hour

func (it *Item) judge(now time.Time) []storage.AuditFlag {
	out := []storage.AuditFlag{}
	add := func(when bool, flag, severity string) {
		if when {
			out = append(out, storage.AuditFlag{Flag: flag, Severity: severity})
		}
	}
	switch {
	case it.Updates != nil:
		u := it.Updates
		add(u.SecurityTotal != nil && *u.SecurityTotal > 0, securityUpdatesPending, medium)
		severity := outdated(u.RefreshedUnix, now)
		add(severity != "", listsOutdated, severity)
	case it.Update != nil:
		add(it.Update.Security == "yes", securityUpdatesPending, medium)
	case it.Patch != nil:
		add(true, securityUpdatesPending, medium)
	case it.Restart != nil:
		add(it.Restart.State == Needed, restartNeeded, medium)
	case it.Repository != nil && it.Repository.Enabled:
		r := it.Repository
		add(r.Signed == "no" && r.PlainHTTP, repositoryNotSigned, high)
		add(r.Signed == "no" && !r.PlainHTTP, repositoryNotSigned, medium)
		add(r.Signed != "no" && r.PlainHTTP, repositoryOverHTTP, low)
	case it.File != nil:
		add(it.File.others() != "", repositoryWritable, high)
	case it.FileCheck != nil:
		add(it.FileCheck.ChangedTotal > 0, filesChanged, medium)
	case it.Changed != nil:
		add(true, filesChanged, medium)
	}
	return out
}

// outdated is how bad it is that the lists are of then, empty if it is not.
func outdated(unix int64, now time.Time) string {
	age := now.Sub(time.Unix(unix, 0))
	switch {
	case unix == 0 || age <= 7*day:
		return ""
	case age <= 30*day:
		return low
	}
	return medium
}

// others says who but root can change the file, empty for nobody.
func (f *File) others() string {
	switch {
	case f.Mode&0o002 != 0:
		return "every user"
	case f.UID != nil && *f.UID != 0:
		return fmt.Sprintf("user %d", *f.UID)
	case f.Mode&0o020 != 0 && f.GID != nil && *f.GID != 0:
		return fmt.Sprintf("group %d", *f.GID)
	}
	return ""
}

// Evaluate returns a finding for each flag, with what has it as evidence.
func Evaluate(items []*storage.AuditItem) []*storage.AuditFinding {
	hits := hostaudit.Hits{}
	for _, it := range items {
		v := it.Item.(*Item)
		for _, flag := range it.Flags {
			r, _ := rules.For(flag.Flag)
			confidence := r.Confidence
			if v.Restart != nil && v.Restart.Guessed {
				confidence = likely
			}
			hits.Add(r.ID, flag.Severity, confidence, "%s", v.evidence(flag.Flag))
		}
	}
	return rules.Findings(hits)
}

func (it *Item) evidence(flag string) string {
	switch {
	case it.Updates != nil && flag == listsOutdated:
		return "last refreshed " + date(it.Updates.RefreshedUnix) + in(it.Updates.Repository)
	case it.Updates != nil:
		return it.Updates.pending()
	case it.Patch != nil:
		return joined(it.Patch.Name, it.Patch.Severity)
	case it.Update != nil:
		u := it.Update
		if u.Available == "" { // of Windows
			return joined(u.Name, u.Severity, u.Advisory)
		}
		return joined(fmt.Sprintf("%s %s -> %s", u.Name, cmp.Or(u.Installed, "?"), u.Available), u.Severity, u.Advisory)
	case it.Restart != nil:
		r := it.Restart
		if strings.HasPrefix(r.Running, "Windows ") { // which has no list of kernels
			return joined(r.Reason, "running "+r.Running)
		}
		return joined(r.Reason, r.basis(), "running "+cmp.Or(r.Running, "not known"), "newest installed "+cmp.Or(r.Newest, "not known"))
	case it.Repository != nil:
		r := it.Repository
		return joined(fmt.Sprintf("%s in %s", r.Name, hostaudit.At(r.Path, r.Line)), r.Setting, strings.Join(r.URLs, " "))
	case it.File != nil:
		return fmt.Sprintf("%s can write to %s (mode %04o)", it.File.others(), it.File.Path, it.File.Mode&0o7777)
	case it.FileCheck != nil:
		return fmt.Sprintf("%d changed as of %s", it.FileCheck.ChangedTotal, date(it.FileCheck.CheckedUnix))
	case it.Changed != nil:
		return it.Changed.Path
	}
	return it.Type
}

func (r *Restart) basis() string {
	if r.Guessed {
		return "worked out from the names of the installed kernels"
	}
	return ""
}

func (u *Updates) pending() string {
	line := fmt.Sprintf("pending updates that fix a security flaw: %d of %d", *u.SecurityTotal, *u.Total)
	if u.Manager == "zypper" {
		line = fmt.Sprintf("security patches: %d, packages to update: %d", *u.SecurityTotal, *u.Total)
	}
	if u.NotMarked > 0 {
		line += fmt.Sprintf(", not marked: %d", u.NotMarked)
	}
	if u.RefreshedUnix > 0 {
		line += ", as of " + date(u.RefreshedUnix)
	}
	return line
}

func in(repository string) string {
	if repository == "" {
		return ""
	}
	return ", the list of " + repository
}

func date(unix int64) string { return time.Unix(unix, 0).UTC().Format(time.DateOnly) }

func joined(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, strings.TrimSuffix(p, "."))
		}
	}
	return strings.Join(out, ", ")
}
