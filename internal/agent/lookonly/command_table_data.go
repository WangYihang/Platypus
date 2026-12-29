package lookonly

import "regexp"

// commandTable is the per-(plugin, method) allowlist of commands a look-only
// host may run, keyed plugin id → method → rules. A method with no entry here
// may run no command on a look-only host. The entries follow the audited plugin
// sources (and, for host_command methods, their manifests), and the patterns
// for the values that vary are drawn from what the web UI and the server-side
// inventory collector actually send (the CLI and HTTP API send nothing these
// methods do not): the gate lets real traffic pass and refuses the rest.
//
// Linux first: the methods a look-only host answers on Linux are gated here; the
// darwin and windows commands follow. A method still missing an entry is refused
// (the same as before), so entries land without regressing the rest.
var commandTable = map[string]map[string][]commandRule{
	// systemctl list-units. Real callers send only unit_type ("service", or
	// omitted — the plugin then defaults to "service"); state and pattern are
	// never sent. The gate still permits the documented shapes, bounded: a unit
	// type from the fixed set, states as a comma list of words from the fixed
	// set, and a glob pattern that cannot begin with '-' (so it can never be
	// read as an option), matching the server's own plainWord pre-check.
	"com.platypus.sys-systemd-linux": {
		"list_units": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/systemctl", "/bin/systemctl"},
			args:     matcherFunc(matchListUnits),
		}},
	},

	// df -B 1 -T -P: fixed, no caller value.
	"com.platypus.sys-disk-linux": {
		"list_filesystems": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/df", "/bin/df"},
			args:     fixedArgs{"-B", "1", "-T", "-P"},
		}},
	},

	// smartctl, read-only flags, then one /dev name the plugin discovered from
	// /sys/class/block (not a request value) and validated. The gate repeats the
	// /dev-name check and refuses anything else after the fixed flags.
	"com.platypus.sys-hardware-linux": {
		"collect_hardware": {{
			via:      ViaExec,
			programs: []string{"/usr/sbin/smartctl", "/usr/bin/smartctl"},
			args: fixedThenEach{
				prefix: []string{"--json=c", "-H", "-A", "-i", "-n", "standby"},
				tail:   reDevName,
				min:    1,
			},
		}},
	},

	// journalctl, read-only. Real callers set lines, and optionally unit,
	// priority, since, grep and the kernel flag, plus a before-cursor for "load
	// older"; they never send until, boot, reverse or after-cursor, so the gate
	// refuses those. matchJournaldQuery walks the flags in the plugin's emission
	// order and checks each value.
	"com.platypus.sys-journald-linux": {
		"query": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/journalctl", "/bin/journalctl"},
			args:     matcherFunc(matchJournaldQuery),
		}},
	},
}

// unitTypes are the systemd unit types --type= accepts.
var unitTypes = words(
	"service", "socket", "target", "device", "mount", "automount",
	"swap", "timer", "path", "slice", "scope",
)

// unitStates are the load, active and common sub states --state= accepts. A
// comma list is allowed when every word is in this set.
var unitStates = words(
	// load
	"loaded", "not-found", "bad-setting", "error", "masked",
	// active
	"active", "reloading", "inactive", "failed", "activating", "deactivating", "maintenance",
	// common sub
	"running", "exited", "dead", "listening", "waiting", "plugged", "mounted",
	"start", "start-pre", "start-post", "stop", "stop-sigterm", "auto-restart",
)

var (
	// reUnitPattern is a unit glob: unit-name characters plus the globs * and ?,
	// never beginning with '-' so it cannot be read as an option. Length-capped.
	reUnitPattern = regexp.MustCompile(`^[A-Za-z0-9@%:._*?][A-Za-z0-9@%:._*?-]{0,254}$`)
	// reDevName is /dev/<name> where name is what the plugin validates (alnum,
	// '-', '_'), so the gate repeats it.
	reDevName = regexp.MustCompile(`^/dev/[A-Za-z0-9_-]{1,64}$`)
	// reJournalToken is a journald value that must not be read as an option and
	// carries no control character: a unit or a cursor. No leading '-', and no
	// NUL or newline (mirroring the plugin's validate_token).
	reJournalToken = regexp.MustCompile(`^[^-\x00\n][^\x00\n]*$`)
	// rePriority is a single syslog level the UI sends as a digit, or a level
	// word the plugin also accepts.
	rePriority = regexp.MustCompile(`^([0-7]|emerg|alert|crit|err|warning|notice|info|debug)$`)
	// reLines is the -n count: a positive integer.
	reLines = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
	// reGrep is a search value: any text without a NUL or newline (the plugin's
	// own rule), length-capped. It sits after --grep, so it is never read as an
	// option.
	reGrep = regexp.MustCompile(`^[^\x00\n]*$`)
	// reSinceAbsolute is the space-separated local datetime the UI sends
	// ("2026-01-31 08:00"), with optional seconds and optional time.
	reSinceAbsolute = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}( \d{2}:\d{2}(:\d{2})?)?$`)
	// reSinceRelative is the relative form the plugin documents ("1 hour ago").
	reSinceRelative = regexp.MustCompile(`^\d{1,9} (second|seconds|minute|minutes|hour|hours|day|days|week|weeks|month|months|year|years) ago$`)
)

// words makes a set from its arguments.
func words(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// validSince reports whether a --since/--until value is one real callers send:
// the UI's space-separated datetime, a documented relative phrase, or the day
// words. Not RFC3339 or an epoch number — the UI sends neither.
func validSince(s string) bool {
	switch s {
	case "today", "yesterday", "now":
		return true
	}
	return reSinceAbsolute.MatchString(s) || reSinceRelative.MatchString(s)
}

// matchListUnits accepts `list-units` with the fixed flags, then an optional
// --type= from the fixed set, an optional --state= of comma-listed words from
// the fixed set, and an optional glob pattern — in that order, nothing else.
func matchListUnits(args []string) bool {
	head := []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain"}
	if len(args) < len(head) {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	rest := args[len(head):]
	i := 0
	if i < len(rest) {
		if t, ok := cutPrefix(rest[i], "--type="); ok {
			if !unitTypes[t] {
				return false
			}
			i++
		}
	}
	if i < len(rest) {
		if s, ok := cutPrefix(rest[i], "--state="); ok {
			if !allWords(s, unitStates) {
				return false
			}
			i++
		}
	}
	if i < len(rest) {
		if !reUnitPattern.MatchString(rest[i]) {
			return false
		}
		i++
	}
	return i == len(rest)
}

// matchJournaldQuery accepts the journald flags in the plugin's emission order:
// the fixed head, then optional -u/-p/--since/--grep, the kernel transport, and
// a before-cursor branch (--cursor <c> -r). until, boot, a standalone -r and
// --after-cursor are never sent by a caller, so they are refused.
func matchJournaldQuery(args []string) bool {
	head := []string{"--no-pager", "-o", "json", "-n"}
	if len(args) < len(head)+1 {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	if !reLines.MatchString(args[len(head)]) {
		return false
	}
	rest := args[len(head)+1:]
	i := 0
	if i < len(rest) && rest[i] == "-u" {
		if i+1 >= len(rest) || !reJournalToken.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "-p" {
		if i+1 >= len(rest) || !rePriority.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "--since" {
		if i+1 >= len(rest) || !validSince(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "--grep" {
		if i+1 >= len(rest) || !reGrep.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "_TRANSPORT=kernel" {
		i++
	}
	if i < len(rest) && rest[i] == "--cursor" {
		if i+2 >= len(rest) || !reJournalToken.MatchString(rest[i+1]) || rest[i+2] != "-r" {
			return false
		}
		i += 3
	}
	return i == len(rest)
}

// cutPrefix is strings.CutPrefix, inlined to keep this file's imports minimal.
func cutPrefix(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):], true
	}
	return "", false
}

// allWords reports whether every comma-separated piece of s is in set, and
// there is at least one. An empty piece (a stray or trailing comma) fails.
func allWords(s string, set map[string]bool) bool {
	if s == "" {
		return false
	}
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			if !set[s[start:i]] {
				return false
			}
			start = i + 1
		}
	}
	return true
}
