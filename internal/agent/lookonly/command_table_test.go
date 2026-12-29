package lookonly

import "testing"

// A command is allowed only when the plugin, method, host function, program and
// every argument line up with a rule. These cover the allowed shapes and the
// hostile values the command gate is there to refuse.

func TestCheckExecCommand_Allowed(t *testing.T) {
	cases := []struct {
		name           string
		plugin, method string
		program        string
		args           []string
	}{
		{"list_units default service", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--type=service"}},
		{"list_units fallback path, no type", "com.platypus.sys-systemd-linux", "list_units",
			"/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain"}},
		{"list_units state comma list + glob", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--type=timer", "--state=running,failed", "ssh*.service"}},
		{"df fixed", "com.platypus.sys-disk-linux", "list_filesystems",
			"/usr/bin/df", []string{"-B", "1", "-T", "-P"}},
		{"smartctl one disk", "com.platypus.sys-hardware-linux", "collect_hardware",
			"/usr/sbin/smartctl", []string{"--json=c", "-H", "-A", "-i", "-n", "standby", "/dev/sda"}},
		{"journald kernel view", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "-p", "4", "_TRANSPORT=kernel"}},
		{"journald system view, unit+since", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "-u", "ssh.service", "-p", "4", "--since", "2026-01-31 08:00"}},
		{"journald relative since + grep", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "10", "--since", "1 hour ago", "--grep", "fail.*auth"}},
		{"journald before-cursor branch", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "--cursor", "s=abc;i=1;b=2;m=3", "-r"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if reason := CheckExecCommand(c.plugin, c.method, c.program, c.args); reason != "" {
				t.Errorf("refused a real command: %s", reason)
			}
		})
	}
}

func TestCheckExecCommand_Refused(t *testing.T) {
	cases := []struct {
		name           string
		plugin, method string
		program        string
		args           []string
	}{
		// list_units hostile and malformed.
		{"pattern begins with dash (option smuggling)", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--root=/evil"}},
		{"pattern is a lone --", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--"}},
		{"unit type not in the set", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--type=; rm -rf /"}},
		{"state word not in the set", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--state=running,evil"}},
		{"acting verb instead of list-units", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"start", "sshd.service"}},
		{"trailing extra argument", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--type=service", "sshd.service", "extra"}},
		{"newline in pattern", "com.platypus.sys-systemd-linux", "list_units",
			"/usr/bin/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "ssh\n.service"}},
		{"unlisted program", "com.platypus.sys-systemd-linux", "list_units",
			"/tmp/systemctl", []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain"}},

		// smartctl hostile trailing operand.
		{"smartctl device escapes /dev", "com.platypus.sys-hardware-linux", "collect_hardware",
			"/usr/sbin/smartctl", []string{"--json=c", "-H", "-A", "-i", "-n", "standby", "/dev/../etc/shadow"}},
		{"smartctl acting flag appended", "com.platypus.sys-hardware-linux", "collect_hardware",
			"/usr/sbin/smartctl", []string{"--json=c", "-H", "-A", "-i", "-n", "standby", "-t", "long"}},
		{"smartctl no device", "com.platypus.sys-hardware-linux", "collect_hardware",
			"/usr/sbin/smartctl", []string{"--json=c", "-H", "-A", "-i", "-n", "standby"}},

		// df altered flags.
		{"df altered flag", "com.platypus.sys-disk-linux", "list_filesystems",
			"/usr/bin/df", []string{"-B", "1", "-T", "-P", "/"}},

		// journald: never-sent flags and bad values.
		{"journald until (never sent)", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "--until", "2026-01-01 00:00"}},
		{"journald boot (never sent)", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "-b", "all"}},
		{"journald standalone reverse (never sent)", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "-r"}},
		{"journald after-cursor (never sent)", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "--after-cursor", "s=1"}},
		{"journald unit begins with dash", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "-u", "--output=cat"}},
		{"journald priority out of range", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "-p", "9"}},
		{"journald since as epoch (UI never sends)", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "--since", "@1700000000"}},
		{"journald lines not a number", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "all"}},
		{"journald extra trailing arg", "com.platypus.sys-journald-linux", "query",
			"/usr/bin/journalctl", []string{"--no-pager", "-o", "json", "-n", "200", "/etc/shadow"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if reason := CheckExecCommand(c.plugin, c.method, c.program, c.args); reason == "" {
				t.Errorf("allowed a command it should refuse: %s %v", c.program, c.args)
			}
		})
	}
}

// A method with no entry, an unattributed call, and the wrong host function are
// all refused.
func TestCheckExecCommand_Structure(t *testing.T) {
	ok := []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--type=service"}
	if CheckExecCommand("com.platypus.sys-systemd-linux", "", "/usr/bin/systemctl", ok) == "" {
		t.Error("a call with no method in flight was allowed")
	}
	if CheckExecCommand("com.platypus.sys-systemd-linux", "unit_action", "/usr/bin/systemctl", ok) == "" {
		t.Error("a method with no entry was allowed")
	}
	if CheckExecCommand("com.platypus.no-such-plugin", "list_units", "/usr/bin/systemctl", ok) == "" {
		t.Error("an unknown plugin was allowed")
	}
	// list_units is a host_exec rule; the same program and args reached through
	// host_command (CheckFixedCommand) must not be allowed by it.
	if CheckFixedCommand("com.platypus.sys-systemd-linux", "list_units", []string{"/usr/bin/systemctl"}, ok) == "" {
		t.Error("a host_exec rule was honoured for a host_command call")
	}
}

// A very long state list of valid words is still accepted (length is not the
// gate; membership is), while one bad word in a long list is refused.
func TestMatchListUnits_LongStateList(t *testing.T) {
	long := "running"
	for i := 0; i < 200; i++ {
		long += ",failed"
	}
	args := []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain", "--state=" + long}
	if reason := CheckExecCommand("com.platypus.sys-systemd-linux", "list_units", "/usr/bin/systemctl", args); reason != "" {
		t.Errorf("a long all-valid state list was refused: %s", reason)
	}
	args[5] = "--state=" + long + ",evil"
	if reason := CheckExecCommand("com.platypus.sys-systemd-linux", "list_units", "/usr/bin/systemctl", args); reason == "" {
		t.Error("a long state list with one bad word was allowed")
	}
}
