package llm

import (
	"regexp"
	"strings"
)

// Redact removes what looks like a secret from terminal output before it goes
// to a third party, and returns how often. Best effort: it knows the common
// shapes (`export TOKEN=...`, `Authorization: Bearer ...`, PEM blocks, API
// keys), not every pasted credential.
func Redact(s string) (string, int) {
	count := 0
	out := make([]string, 0, 256)
	for line := range strings.SplitSeq(s, "\n") {
		clean, n := redactLine(line)
		count += n
		out = append(out, clean)
	}
	return strings.Join(out, "\n"), count
}

func redactLine(line string) (string, int) {
	count := 0

	// 1. PEM block bodies. We keep BEGIN/END markers so the model
	//    knows "a PEM thing was here" but the actual key bytes are
	//    gone. Only the body line (between BEGIN and END) hits
	//    here — markers are short and pass the other rules.
	if pemBodyRe.MatchString(line) {
		return "<redacted: PEM body>", 1
	}

	// 2. KEY=value / KEY: value where KEY looks credential-y.
	if m := envSecretRe.FindStringSubmatchIndex(line); m != nil {
		// keep KEY + the operator before the value, drop the value.
		head := line[:m[3]]
		return head + "<redacted>", 1
	}

	// 3. Authorization: Bearer <token>  /  Authorization: Basic <blob>
	if m := bearerRe.FindStringSubmatchIndex(line); m != nil {
		return line[:m[3]] + "<redacted>", 1
	}

	// 4. Long contiguous non-whitespace blob (≥80 chars). Catches
	//    raw base64/JWT/hex blobs that aren't behind a KEY=.
	//    80 was picked over 100 to also catch typical 88-char
	//    44-byte base64 secrets and 86-char SSH key fingerprints.
	if longBlobRe.MatchString(line) {
		replaced := longBlobRe.ReplaceAllString(line, "<redacted: long blob>")
		// Count one redaction per matched blob.
		matches := len(longBlobRe.FindAllString(line, -1))
		return replaced, matches
	}

	return line, count
}

var (
	// PEM body lines: 64 base64 chars (rfc7468) + optional padding.
	// The header / footer lines start with `-----` and skip this.
	pemBodyRe = regexp.MustCompile(`^[A-Za-z0-9+/]{60,}={0,2}$`)

	// A name that sounds like a secret, then `=` or `:` and a value. There is
	// no word boundary before the name, as `\b` would miss `DB_PASSWORD`. That
	// also redacts some prose: too much is better than a leak. Group 1, the
	// name and the separator, stays.
	envSecretRe = regexp.MustCompile(
		`(?i)((?:password|passwd|pwd|secret|api[_-]?key|access[_-]?key|access[_-]?token|auth[_-]?token|bearer[_-]?token|client[_-]?secret|private[_-]?key|token)\s*[:=]\s*)\S+`)

	// HTTP Authorization header in a curl trace etc.
	bearerRe = regexp.MustCompile(
		`(?i)((?:authorization|x-api-key|x-auth-token)\s*[:=]\s*(?:Bearer\s+|Basic\s+)?)\S+`)

	// 80+ contiguous non-whitespace, non-quote chars. The exclusions
	// keep us from eating quoted strings whole.
	longBlobRe = regexp.MustCompile(`[^\s'"]{80,}`)
)
