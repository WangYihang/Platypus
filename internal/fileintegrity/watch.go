// Package fileintegrity says which files of a host are watched, what a change
// of them is, and what differs between two versions (#466,
// docs/design/file-integrity.md).
package fileintegrity

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// MaxEntries is how many entries a project may add.
const MaxEntries = 50

const (
	maxExcludes = 20
	maxPattern  = 1024
	// maxStars bounds how many ways the plugin tries to match a pattern.
	maxStars = 5
)

// leftOut are files that editors and package managers leave behind.
var leftOut = []string{
	"*.dpkg-*", "*.ucf-*", "*.rpmnew", "*.rpmsave", "*.rpmorig", "*.pacnew", "*.pacsave", "*.apk-new", "*~", "*.swp", ".placeholder",
}

// defaults are the watched files of every project, by severity.
var defaults = []struct {
	severity string
	paths    []string
}{
	{storage.SeverityCritical, []string{"/etc/ld.so.preload"}},
	{storage.SeverityHigh, []string{
		"/etc/passwd", "/etc/group", "/etc/gshadow", "/etc/sudoers", "/etc/sudoers.d", "/etc/pam.conf", "/etc/pam.d", "/etc/security",
		"/etc/nsswitch.conf", "/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d", "/etc/ssh/ssh_config", "/etc/ssh/ssh_config.d", "/etc/polkit-1",
	}},
	{storage.SeverityMedium, []string{
		// Every new password changes it.
		"/etc/shadow",
		"/etc/login.defs", "/etc/crontab", "/etc/cron.*", "/etc/systemd/system", "/etc/profile", "/etc/profile.d", "/etc/bash.bashrc",
		"/etc/bashrc", "/etc/environment", "/root/.bashrc", "/root/.bash_profile", "/root/.bash_login", "/root/.profile", "/root/.zshrc",
		"/etc/ld.so.conf", "/etc/ld.so.conf.d", "/etc/hosts", "/etc/sysctl.conf", "/etc/sysctl.d", "/etc/modprobe.d",
		"/etc/modules-load.d", "/etc/udev/rules.d", "/etc/apt/sources.list", "/etc/apt/sources.list.d", "/etc/apt/trusted.gpg.d",
		"/etc/apt/keyrings", "/etc/yum.repos.d", "/etc/zypp/repos.d", "/etc/pki/rpm-gpg", "/etc/pacman.conf", "/etc/pacman.d/mirrorlist",
		"/etc/apk/repositories", "/etc/apk/keys", "/etc/selinux/config", "/etc/apparmor.d", "/etc/audit", "/etc/rsyslog.conf",
		"/etc/rsyslog.d",
	}},
}

// Defaults are the entries that every project starts with.
func Defaults() []storage.FileWatchEntry {
	var out []storage.FileWatchEntry
	for _, d := range defaults {
		for _, p := range d.paths {
			out = append(out, storage.FileWatchEntry{Path: p, Severity: d.severity})
		}
	}
	return out
}

// Entries are what is watched with w, the most specific first: a path is of
// the first entry that covers it, and an own one goes before a default.
func Entries(w *storage.FileWatch) []storage.FileWatchEntry {
	out := slices.Clone(w.Entries)
	own := map[string]bool{}
	for _, e := range w.Entries {
		own[e.Path] = true
	}
	for _, e := range Defaults() {
		if !own[e.Path] && !slices.Contains(w.Disabled, e.Path) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b storage.FileWatchEntry) int { return len(b.Path) - len(a.Path) })
	for i := range out {
		out[i].Exclude = slices.Concat(out[i].Exclude, leftOut)
	}
	return out
}

// Check returns w tidied up, or what is wrong with it, for the user.
func Check(w *storage.FileWatch) (*storage.FileWatch, error) {
	if len(w.Entries) > MaxEntries {
		return nil, fmt.Errorf("at most %d paths can be added", MaxEntries)
	}
	out := &storage.FileWatch{ProjectID: w.ProjectID, Entries: []storage.FileWatchEntry{}, Disabled: []string{}}
	known := Defaults()
	for _, d := range w.Disabled {
		if !slices.ContainsFunc(known, func(e storage.FileWatchEntry) bool { return e.Path == d }) {
			return nil, fmt.Errorf("%q is not a path that is watched by default", d)
		}
		if !slices.Contains(out.Disabled, d) {
			out.Disabled = append(out.Disabled, d)
		}
	}
	for _, e := range w.Entries {
		e, err := checkEntry(e)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out.Entries, func(o storage.FileWatchEntry) bool { return o.Path == e.Path }) {
			return nil, fmt.Errorf("%s is listed twice", e.Path)
		}
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

func checkEntry(e storage.FileWatchEntry) (storage.FileWatchEntry, error) {
	e.Path = strings.TrimSpace(e.Path)
	if tooComplex(e.Path) || !strings.HasPrefix(e.Path, "/") || strings.ContainsAny(e.Path, "\x00\n\r") {
		return e, fmt.Errorf("%q is not a path that begins with / and has at most 5 *", e.Path)
	}
	e.Path = path.Clean(e.Path)
	top := strings.Split(e.Path, "/")[1]
	switch {
	case top == "" || slices.ContainsFunc([]string{"proc", "sys", "dev", "run"}, func(d string) bool { return Match(top, d) }):
		return e, fmt.Errorf("%s cannot be watched", e.Path)
	case strings.Contains(e.Path, "**"):
		return e, errors.New("** is not needed: what is below a directory is watched too")
	case !slices.Contains(severities, e.Severity):
		return e, fmt.Errorf("the severity of %s must be one of %s", e.Path, strings.Join(severities, ", "))
	case len(e.Exclude) > maxExcludes:
		return e, fmt.Errorf("%s: at most %d patterns can be left out", e.Path, maxExcludes)
	}
	var exclude []string
	for _, x := range e.Exclude {
		if x = strings.TrimSpace(x); x == "" {
			continue
		}
		if tooComplex(x) || strings.Contains(x, "**") || strings.Contains(x, "/") && !strings.HasPrefix(x, "/") {
			return e, fmt.Errorf("%s: leave out a name such as *.bak or a whole path, with at most 5 *, not %q", e.Path, x)
		}
		exclude = append(exclude, x)
	}
	e.Exclude = exclude
	return e, nil
}

func tooComplex(pattern string) bool {
	return len(pattern) > maxPattern || strings.Count(pattern, "*") > maxStars
}

var severities = []string{storage.SeverityCritical, storage.SeverityHigh, storage.SeverityMedium, storage.SeverityLow, storage.SeverityInfo}

// Covering is the entry that path is of, nil for none.
func Covering(entries []storage.FileWatchEntry, file string) *storage.FileWatchEntry {
	i := slices.IndexFunc(entries, func(e storage.FileWatchEntry) bool { return Covers(e, file) })
	if i < 0 {
		return nil
	}
	return &entries[i]
}

// Covers says whether file is of e, as the plugin does (integrity.rs).
func Covers(e storage.FileWatchEntry, file string) bool {
	depth := strings.Count(e.Path, "/")
	var ends []int
	for i := 1; i < len(file); i++ {
		if file[i] == '/' {
			ends = append(ends, i)
		}
	}
	ends = append(ends, len(file))
	if depth == 0 || len(ends) < depth || !Match(e.Path, file[:ends[depth-1]]) {
		return false
	}
	return !slices.ContainsFunc(ends[depth-1:], func(end int) bool { return excludes(e, file[:end]) })
}

func excludes(e storage.FileWatchEntry, file string) bool {
	name := path.Base(file)
	return slices.ContainsFunc(e.Exclude, func(p string) bool {
		if strings.Contains(p, "/") {
			return Match(p, file)
		}
		return Match(p, name)
	})
}

// Match is the agent's pattern: * and ? stay within a name.
func Match(pattern, s string) bool {
	return slices.EqualFunc(strings.Split(pattern, "/"), strings.Split(s, "/"), matchName)
}

// matchName goes back to the last * only, so many of them cost no more.
func matchName(pattern, s string) bool {
	star, from := -1, 0
	p, i := 0, 0
	for i < len(s) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, from = p, i
			p++
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == s[i]):
			p, i = p+1, i+1
		case star >= 0:
			from++
			p, i = star+1, from
		default:
			return false
		}
	}
	return strings.Trim(pattern[p:], "*") == ""
}
