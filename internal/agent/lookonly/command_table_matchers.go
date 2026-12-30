package lookonly

import "slices"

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

// argCursor walks an argument list left to right. Each step consumes fixed
// tokens or a flag and its validated value, in the plugin's emission order;
// once bad is set nothing more is consumed and the match fails. Keeping the
// nesting here lets each matcher read as a flat list of the shapes it accepts.
type argCursor struct {
	args []string
	i    int
	bad  bool
}

// peek returns the next unconsumed token, or ok=false when none remain or the
// cursor has already failed.
func (c *argCursor) peek() (string, bool) {
	if c.bad || c.i >= len(c.args) {
		return "", false
	}
	return c.args[c.i], true
}

// rest returns the tokens not yet consumed.
func (c *argCursor) rest() []string {
	if c.i > len(c.args) {
		return nil
	}
	return c.args[c.i:]
}

// head consumes the fixed leading tokens in order; a missing or different token
// fails the cursor.
func (c *argCursor) head(tokens ...string) {
	if c.bad {
		return
	}
	if len(c.args)-c.i < len(tokens) {
		c.bad = true
		return
	}
	for _, t := range tokens {
		if c.args[c.i] != t {
			c.bad = true
			return
		}
		c.i++
	}
}

// need consumes one token that must satisfy valid; absence or failure fails the
// cursor.
func (c *argCursor) need(valid func(string) bool) {
	if c.bad {
		return
	}
	if c.i >= len(c.args) || !valid(c.args[c.i]) {
		c.bad = true
		return
	}
	c.i++
}

// token consumes the next token when it equals tok; it reports whether it did.
func (c *argCursor) token(tok string) bool {
	if s, ok := c.peek(); ok && s == tok {
		c.i++
		return true
	}
	return false
}

// flag consumes `name value` when the next token is name, validating value; a
// present name with a missing or invalid value fails the cursor. It reports
// whether name was present.
func (c *argCursor) flag(name string, valid func(string) bool) bool {
	if s, ok := c.peek(); !ok || s != name {
		return false
	}
	if c.i+1 >= len(c.args) || !valid(c.args[c.i+1]) {
		c.bad = true
		return true
	}
	c.i += 2
	return true
}

// pair consumes `a b` when the next token is a; a present a not followed by b
// fails the cursor. It reports whether a was present.
func (c *argCursor) pair(a, b string) bool {
	if s, ok := c.peek(); !ok || s != a {
		return false
	}
	if c.i+1 >= len(c.args) || c.args[c.i+1] != b {
		c.bad = true
		return true
	}
	c.i += 2
	return true
}

// optPrefix consumes one token of the form prefix+value when present,
// validating value; a present prefix with an invalid value fails the cursor.
func (c *argCursor) optPrefix(prefix string, valid func(string) bool) {
	s, ok := c.peek()
	if !ok {
		return
	}
	v, has := cutPrefix(s, prefix)
	if !has {
		return
	}
	if !valid(v) {
		c.bad = true
		return
	}
	c.i++
}

// optValue consumes one token when it satisfies valid (an optional positional).
func (c *argCursor) optValue(valid func(string) bool) {
	if s, ok := c.peek(); ok && valid(s) {
		c.i++
	}
}

// done reports a full, successful match: not failed and every token consumed.
func (c *argCursor) done() bool { return !c.bad && c.i == len(c.args) }

// isToken returns a validator that accepts only the literal tok.
func isToken(tok string) func(string) bool {
	return func(s string) bool { return s == tok }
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
	c := &argCursor{args: args}
	c.head("list-units", "--all", "--no-legend", "--no-pager", "--plain")
	c.optPrefix("--type=", func(t string) bool { return unitTypes[t] })
	c.optPrefix("--state=", func(s string) bool { return allWords(s, unitStates) })
	c.optValue(reUnitPattern.MatchString)
	return c.done()
}

// matchJournaldQuery accepts the journald flags in the plugin's emission order:
// the fixed head, then optional -u/-p/--since/--grep, the kernel transport, and
// a before-cursor branch (--cursor <c> -r). until, boot, a standalone -r and
// --after-cursor are never sent by a caller, so they are refused.
func matchJournaldQuery(args []string) bool {
	c := &argCursor{args: args}
	c.head("--no-pager", "-o", "json", "-n")
	c.need(reLines.MatchString)
	c.flag("-u", reJournalToken.MatchString)
	c.flag("-p", rePriority.MatchString)
	c.flag("--since", validSince)
	c.flag("--grep", reGrep.MatchString)
	c.token("_TRANSPORT=kernel")
	if c.token("--cursor") {
		c.need(reJournalToken.MatchString)
		c.need(isToken("-r"))
	}
	return c.done()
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
	c := &argCursor{args: args}
	c.head("--no-pager", "-o", "json", "--reverse", "-n")
	c.need(reAuthCount.MatchString)
	c.need(reAuthUntil.MatchString)
	if c.bad {
		return false
	}
	c.token(authFields) // optional field list
	return matchAuthTail(c.rest())
}

// matchAuthTail accepts the match-term tail of the --reverse listing: nothing
// (Matching::Any), the root term alone (Matching::Root), or the login terms —
// both facilities, then a term per tag, in order (Matching::Logins).
func matchAuthTail(rest []string) bool {
	switch {
	case len(rest) == 0:
		return true
	case len(rest) == 1 && rest[0] == "_UID=0":
		return true
	}
	want := []string{"SYSLOG_FACILITY=4", "SYSLOG_FACILITY=10"}
	for _, t := range authTags {
		want = append(want, "SYSLOG_IDENTIFIER="+t)
	}
	return slices.Equal(rest, want)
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
	c := &argCursor{args: args}
	c.head("show", "--style", "ndjson", "--info", "--debug")
	if !c.flag("--start", validLogTime) {
		c.pair("--last", "boot")
	}
	c.flag("--end", validLogTime)
	c.flag("--predicate", reGrep.MatchString)
	c.need(isToken("--max"))
	c.need(reLines.MatchString)
	return c.done()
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
