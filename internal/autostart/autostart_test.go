package autostart

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func entry(path, user, flag string, lines ...int64) *storage.AutostartEntry {
	e := &storage.AutostartEntry{Kind: storage.AutostartCron, Path: path, User: user, Enabled: true, Commands: []storage.AutostartCommand{{Command: "hunter2"}}}
	e.Flags = []storage.AutostartFlag{{Flag: flag, Lines: lines, Count: int64(len(lines))}}
	return e
}

func TestRules(t *testing.T) {
	sudo := entry("/etc/sudoers", "%wheel", "sudo_all_without_password")
	sudo.Kind, sudo.Line = storage.AutostartSudo, 7
	off := entry("/etc/systemd/system/a.service", "root", "hidden_path")
	off.Enabled = false
	many := entry("/etc/profile", "", "preload", 1, 2)
	many.Flags[0].Count = 9
	for name, c := range map[string]struct {
		entry                    *storage.AutostartEntry
		check, severity, evident string
	}{
		"lines":   {entry("/home/ann/.bashrc", "ann", "reverse_shell", 3, 5), "reverse_shell", "critical", "/home/ann/.bashrc line 3, 5, runs as ann"},
		"more":    {many, "preload", "high", "/etc/profile line 1, 2 and 7 more"},
		"sudo":    {sudo, "sudo_all_without_password", "high", "/etc/sudoers:7, for %wheel"},
		"off":     {off, "hidden_path", "medium", "/etc/systemd/system/a.service, runs as root, disabled"},
		"unknown": {entry("/x", "root", "from_the_future"), "other", "low", "/x, runs as root, flag from_the_future"},
		"own job": {entry(agentJob, "root", "download_and_run"), "download_and_run", "info", agentJob + ", runs as root (the job Platypus adds to start its agent at boot: check that the address in it is your server)"},
		// Only what the job does is expected of it.
		"own job, changed": {entry(agentJob, "root", "reverse_shell"), "reverse_shell", "critical", agentJob + ", runs as root"},
	} {
		Judge(c.entry)
		found := Evaluate([]*storage.AutostartEntry{c.entry})
		if len(found) != 1 {
			t.Errorf("%s: %d findings", name, len(found))
			continue
		}
		if f := found[0]; f.CheckID != CheckPrefix+c.check || f.Severity != c.severity || f.Evidence != c.evident {
			t.Errorf("%s: %s %s %q", name, f.CheckID, f.Severity, f.Evidence)
		}
	}
	if found := Evaluate([]*storage.AutostartEntry{{Path: "/etc/crontab"}}); len(found) != 0 {
		t.Errorf("findings without a flag: %v", found)
	}
}

// Every flag of the collector has a rule, and the other way round.
func TestRules_CoverTheCollector(t *testing.T) {
	src, err := os.ReadFile("../../examples/plugins/system/sys-autostart-linux/src/flags.rs")
	if err != nil {
		t.Fatal(err)
	}
	var flags []string
	for _, m := range regexp.MustCompile(`(?m)^pub const [A-Z_]+: &str = "([a-z_]+)";`).FindAllStringSubmatch(string(src), -1) {
		flags = append(flags, m[1])
	}
	known := rules.Flags()
	slices.Sort(flags)
	slices.Sort(known)
	if !slices.Equal(flags, known) {
		t.Errorf("collector: %v\nserver: %v", flags, known)
	}
	for _, r := range rules.Rules {
		if r.Title == "" || r.Description == "" || r.Remediation == "" || strings.HasSuffix(r.Title, ".") {
			t.Errorf("%s: %+v", r.ID, r)
		}
	}
}
