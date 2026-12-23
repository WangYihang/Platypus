package fileintegrity

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// The plugin has the same table: integrity_test.rs of sys-files-read.
func TestCovers(t *testing.T) {
	for _, tc := range []struct {
		pattern, exclude, path string
		want                   bool
	}{
		{"/etc/pam.d", "", "/etc/pam.d", true},
		{"/etc/pam.d", "", "/etc/pam.d/a/b", true},
		{"/etc/pam.d", "", "/etc/pam.dx", false},
		{"/etc/pam.d", "", "/etc", false},
		{"/etc/cron.*", "", "/etc/cron.d/x", true},
		{"/etc/cron.*", "", "/etc/x/cron.d", false},
		{"/etc/pam.d", "*.bak", "/etc/pam.d/su.bak", false},
		{"/etc/pam.d", "old", "/etc/pam.d/old/su", false},
		{"/etc/pam.d", "/etc/pam.d/o*", "/etc/pam.d/old/su", false},
		{"/etc/pam.d", "etc", "/etc/pam.d/su", true},
	} {
		if got := Covers(storage.FileWatchEntry{Path: tc.pattern, Exclude: []string{tc.exclude}}, tc.path); got != tc.want {
			t.Errorf("%s without %q covers %s: %v", tc.pattern, tc.exclude, tc.path, got)
		}
	}
}

func TestCheck(t *testing.T) {
	one := func(path string, exclude ...string) *storage.FileWatch {
		return &storage.FileWatch{Entries: []storage.FileWatchEntry{{Path: path, Severity: "high", Exclude: exclude}}}
	}
	for want, w := range map[string]*storage.FileWatch{
		"begins with /":         one("etc/x"),
		"/ cannot be watched":   one("/"),
		"cannot be watched":     one("/etc/../proc/1"),
		"/pro?/x cannot be":     one("/pro?/x"),
		"/* cannot be":          one("/*"),
		"** is not needed":      one("/srv/**"),
		"at most 5 *":           one("/srv/******"),
		"not \"a/b\"":           one("/srv", "a/b"),
		"is listed twice":       {Entries: append(one("/srv").Entries, one("/srv/").Entries...)},
		"must be one of":        {Entries: []storage.FileWatchEntry{{Path: "/srv", Severity: "bad"}}},
		"at most 50 paths":      {Entries: make([]storage.FileWatchEntry, 51)},
		"is not a path that is": {Disabled: []string{"/etc/nothing"}},
	} {
		if _, err := Check(w); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v; want %q", w, err, want)
		}
	}
	w, err := Check(&storage.FileWatch{
		Disabled: []string{"/etc/hosts", "/etc/hosts"},
		Entries:  []storage.FileWatchEntry{{Path: " /etc/pam.d/su/ ", Severity: "low", Exclude: []string{" ", "*.bak"}}},
	})
	if err != nil || len(w.Disabled) != 1 || w.Entries[0].Path != "/etc/pam.d/su" || len(w.Entries[0].Exclude) != 1 {
		t.Fatalf("%+v, %v", w, err)
	}
	entries := Entries(w)
	if Covering(entries, "/etc/hosts") != nil || Covering(entries, "/etc/pam.d/login.dpkg-old") != nil ||
		Covering(entries, "/etc/pam.d/su").Severity != "low" || Covering(entries, "/etc/pam.d/login").Severity != "high" {
		t.Errorf("entries = %+v", entries)
	}
	if entries := Entries(one("/etc/shadow")); Covering(entries, "/etc/shadow").Severity != "high" {
		t.Error("an own entry does not replace the default")
	}
}

func TestMatch(t *testing.T) {
	long := strings.Repeat("a", 200)
	for _, c := range []struct {
		pattern, s string
		want       bool
	}{
		{"/etc/cron.*", "/etc/cron.d", true},
		{"/etc/*", "/etc/a/b", false},
		{"/etc/?", "/etc/", false},
		{"*.bak", "x.bak.bak", true},
		{"*", "", true},
		{"a*b*c", "a-b-b-c", true},
		{"a*b*c", "a-c-b", false},
		// Trying every way to split it would take for ever.
		{strings.Repeat("*a", 60) + "b", long, false},
		{strings.Repeat("*a", 60), long, true},
	} {
		if got := Match(c.pattern, c.s); got != c.want {
			t.Errorf("Match(%.20q, %.20q) = %v", c.pattern, c.s, got)
		}
	}
}
