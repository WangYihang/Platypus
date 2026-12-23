package plugin

// The globs of the allowlists for commands, addresses and files:
//
//	*   any characters except pathSep
//	**  any characters, pathSep too
//	?   one character except pathSep
//
// pathSep is '/' for files and 0 for the rest, where * and ** are the same. A
// pattern without these is compared as it is.

// matchGlob reports whether value matches pattern under the syntax
// described in the file header. matchGlob with pattern == "*" + any
// pathSep matches everything except strings containing pathSep when
// pathSep != 0; this is intentional — operators who want "any path
// recursively" should write "**" or just "/".
func matchGlob(pattern, value string, pathSep byte) bool {
	// Fast path: no metacharacters → literal compare. Avoids the
	// backtracking machinery for the (overwhelmingly common today)
	// exact-string allowlist entry.
	if !hasGlobMeta(pattern) {
		return pattern == value
	}
	return globRec(pattern, value, pathSep)
}

func hasGlobMeta(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '*', '?':
			return true
		}
	}
	return false
}

// globRec matches recursively, which is slow only for long patterns, and these
// are entries of an allowlist.
//
// `**` also matches nothing, together with a separator beside it:
// `/foo/**/bar` matches `/foo/bar`, and `/etc/**` matches `/etc`.
func globRec(pattern, value string, pathSep byte) bool {
	for len(pattern) > 0 {
		// /** at start (or after a literal-slash position): the leading
		// / is optional, so /etc/** matches /etc and /foo/**/bar
		// matches /foo/bar. We handle this BEFORE the default literal
		// branch so it triggers even when value is empty (which the
		// default branch would reject).
		if pathSep != 0 && len(pattern) >= 3 &&
			pattern[0] == pathSep && pattern[1] == '*' && pattern[2] == '*' {
			rest := pattern[3:]
			if globRec(rest, value, pathSep) {
				return true
			}
			// Fall through into ** handling below by stripping the /.
		}

		switch pattern[0] {
		case '*':
			if len(pattern) > 1 && pattern[1] == '*' {
				rest := pattern[2:]
				// **/X — the trailing pathSep is also elidable
				// (so **/x matches x).
				if pathSep != 0 && len(rest) > 0 && rest[0] == pathSep {
					if globRec(rest[1:], value, pathSep) {
						return true
					}
				}
				// ** matches zero or more chars (including pathSep).
				for i := 0; i <= len(value); i++ {
					if globRec(rest, value[i:], pathSep) {
						return true
					}
				}
				return false
			}
			// Single star: greedy but does not cross pathSep when
			// pathSep != 0.
			rest := pattern[1:]
			for i := 0; i <= len(value); i++ {
				if globRec(rest, value[i:], pathSep) {
					return true
				}
				if pathSep != 0 && i < len(value) && value[i] == pathSep {
					// Reached the separator without matching the
					// remainder — single * cannot consume it, so
					// give up.
					break
				}
			}
			return false

		case '?':
			if len(value) == 0 {
				return false
			}
			if pathSep != 0 && value[0] == pathSep {
				return false
			}
			pattern = pattern[1:]
			value = value[1:]

		default:
			if len(value) == 0 || pattern[0] != value[0] {
				return false
			}
			pattern = pattern[1:]
			value = value[1:]
		}
	}
	return len(value) == 0
}

// matchAny reports whether any pattern in `patterns` matches value.
// "*" alone is the legacy "unrestricted" marker — preserved as a
// fast path so existing manifests with `commands: ["*"]` keep their
// semantics under matchGlob (a `*` literal in matchGlob with
// pathSep=0 already matches everything, but tests assert this
// explicitly and the fast path is cheaper than walking the matcher).
func matchAny(patterns []string, value string, pathSep byte) bool {
	for _, p := range patterns {
		if p == "*" {
			return true
		}
		if matchGlob(p, value, pathSep) {
			return true
		}
	}
	return false
}
