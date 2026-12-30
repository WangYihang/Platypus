package lookonly

// This file holds the argument matchers for commandTable (split out of
// command_table_data.go to keep each file under the length limit).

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

// matchAuthEvents accepts the two journalctl shapes collect_auth_events issues:
// the boot-header read (`--no-pager --header`), and the --reverse listing — the
// fixed head, a plugin-computed line count and --until cutoff, the optional
// field list, then no match term (any), the root term (_UID=0), or the login
// terms (the two facilities and every tag, in order). Nothing else.
func matchAuthEvents(args []string) bool {
	if len(args) == 2 && args[0] == "--no-pager" && args[1] == "--header" {
		return true
	}
	head := []string{"--no-pager", "-o", "json", "--reverse", "-n"}
	if len(args) < len(head)+2 {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	if !reAuthCount.MatchString(args[len(head)]) || !reAuthUntil.MatchString(args[len(head)+1]) {
		return false
	}
	rest := args[len(head)+2:]
	if len(rest) > 0 && rest[0] == authFields {
		rest = rest[1:]
	}
	if len(rest) == 0 { // Matching::Any
		return true
	}
	if len(rest) == 1 && rest[0] == "_UID=0" { // Matching::Root
		return true
	}
	// Matching::Logins: both facilities, then a term per tag, in order.
	want := []string{"SYSLOG_FACILITY=4", "SYSLOG_FACILITY=10"}
	for _, t := range authTags {
		want = append(want, "SYSLOG_IDENTIFIER="+t)
	}
	if len(rest) != len(want) {
		return false
	}
	for i, w := range want {
		if rest[i] != w {
			return false
		}
	}
	return true
}

// validLogTime accepts a "log show" --start/--end value: the UI's since forms
// or the darwin timestamp the plugin derives from a cursor.
func validLogTime(s string) bool {
	return validSince(s) || reDarwinTS.MatchString(s)
}

// matchLogDarwin accepts `log show` in the darwin plugin's emission order: the
// fixed head, then an optional --start <time> or --last boot, an optional
// --end <time>, an optional --predicate (a composed read-only query string, a
// value that cannot be read as an option), and the required --max <n>.
func matchLogDarwin(args []string) bool {
	head := []string{"show", "--style", "ndjson", "--info", "--debug"}
	if len(args) < len(head)+2 {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	rest := args[len(head):]
	i := 0
	if i < len(rest) && rest[i] == "--start" {
		if i+1 >= len(rest) || !validLogTime(rest[i+1]) {
			return false
		}
		i += 2
	} else if i+1 < len(rest) && rest[i] == "--last" && rest[i+1] == "boot" {
		i += 2
	}
	if i < len(rest) && rest[i] == "--end" {
		if i+1 >= len(rest) || !validLogTime(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "--predicate" {
		if i+1 >= len(rest) || !reGrep.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i >= len(rest) || rest[i] != "--max" {
		return false
	}
	if i+1 >= len(rest) || !reLines.MatchString(rest[i+1]) {
		return false
	}
	i += 2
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
