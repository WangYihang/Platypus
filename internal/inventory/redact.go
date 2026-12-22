package inventory

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Mask replaces a redacted value or the secret part of one.
const Mask = "[redacted]"

// Redaction says how a result was redacted for its caller.
type Redaction string

// Redaction levels.
const (
	// RedactNone: values are shown as stored.
	RedactNone Redaction = "none"
	// RedactPolicy: values matching the policy's name patterns or a
	// secret detector are masked (mode "masked").
	RedactPolicy Redaction = "policy"
	// RedactAll: every value is masked, because the caller may not
	// see inventory values (lacks inventory:secrets).
	RedactAll Redaction = "all"
)

// DefaultRedactPatterns are the variable-name patterns a masked policy
// uses when it lists none. Matching is case-insensitive glob ("*"
// any run, "?" one character) on the whole name.
var DefaultRedactPatterns = []string{
	"*TOKEN*", "*SECRET*", "*PASSWORD*", "*PASSWD*", "*PASSPHRASE*",
	"*_KEY", "*_KEY_*", "*APIKEY*", "*CREDENTIAL*", "*PRIVATE*",
	"*AUTH*", "*COOKIE*", "*SESSION*", "*_DSN", "DATABASE_URL", "*_PASS", "*_PWD",
}

// Limits on a policy's patterns.
const (
	MaxRedactPatterns   = 100
	MaxRedactPatternLen = 128
)

// ValidatePatterns checks a policy's name patterns.
func ValidatePatterns(patterns []string) error {
	if len(patterns) > MaxRedactPatterns {
		return fmt.Errorf("at most %d redact patterns", MaxRedactPatterns)
	}
	for _, p := range patterns {
		switch {
		case strings.TrimSpace(p) == "":
			return fmt.Errorf("empty redact pattern")
		case len(p) > MaxRedactPatternLen:
			return fmt.Errorf("redact pattern longer than %d bytes", MaxRedactPatternLen)
		case strings.ContainsAny(p, "\n\r/"):
			return fmt.Errorf("redact pattern %q contains a newline or slash", p)
		}
		if _, err := path.Match(strings.ToUpper(p), ""); err != nil {
			return fmt.Errorf("redact pattern %q: %v", p, err)
		}
	}
	return nil
}

// secretDetectors find secrets by shape, whatever the variable is
// called. Each match is replaced by Mask; a group named "keep" is kept
// (the scheme and user of a URL).
var secretDetectors = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(-----END [A-Z ]*PRIVATE KEY-----|$)`),
	regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}\b`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
	regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`),
	regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}\b`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`),
	// Platypus tokens are <prefix>_<id>.<secret>: mask both parts.
	regexp.MustCompile(`\b(pat|pst|plt)_[A-Za-z0-9_-]{16,}(\.[A-Za-z0-9_-]+)?\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
	regexp.MustCompile(`(?P<keep>[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]+:)[^/\s@]+@`),
}

// quoted is the start of a value that may have spaces: in quotes, or in
// parentheses as PowerShell has it. argValue is a value in a command line,
// up to the next space.
const (
	quoted   = `(?:"[^"]*"|'[^']*'|\([^)]*\))[^\s;&|]*`
	argValue = `(` + quoted + `|[^\s;&|]+)`
)

// assignment finds a name with its value in a command line, so a name
// pattern can mask the value, which every form has at its end. The groups
// are a variable and its value, or a flag and its value.
var assignment = regexp.MustCompile(strings.Join([]string{
	// $NAME = value and $env:NAME = value of PowerShell.
	`\$\{?(?:[A-Za-z]+:)?([A-Za-z_][A-Za-z0-9_]*)\}?[ \t]*\+?=+[ \t]*` + argValue,
	`(?i:SetEnvironmentVariable)\(\s*["']?([A-Za-z_][A-Za-z0-9_]*)["']?\s*,\s*("[^"]*"|'[^']*'|[^\s;&|,)]+)`,
	`\b([A-Za-z_][A-Za-z0-9_]*)=` + argValue,
	`--([A-Za-z][A-Za-z0-9_-]*)=` + argValue,
	// What follows a space is no value if it is a flag itself. One dash
	// starts a flag only at the start of a word: Get-Token is a command.
	`(?:--|(?:^|[\s;&|({])-)([A-Za-z][A-Za-z0-9_-]*)(?:[ \t]+|:[ \t]*)(` + quoted + `|[^\s;&|"'-][^\s;&|]*)`,
}, "|"))

// firstFlag is where the groups of the forms with a flag start.
const firstFlag = 2 + 3*4

// flagArgument is an argument that is a flag, with its value or without.
var flagArgument = regexp.MustCompile(`^--?([A-Za-z][A-Za-z0-9_-]*)(=[\s\S]+)?$`)

// Redactor masks inventory values for one caller.
type Redactor struct {
	level Redaction
	// policy: the host's policy is "masked", so command lines are
	// masked whatever the caller may see (patterns are its patterns).
	policy   bool
	patterns []string
	masked   int
}

// NewRedactor builds the redactor for a caller under pol (nil: the
// default policy). canSeeValues is the caller's inventory:secrets
// permission, decided by authz.
func NewRedactor(pol *storage.InventoryPolicy, canSeeValues bool) *Redactor {
	r := &Redactor{level: RedactNone}
	if pol != nil && pol.Mode == storage.InventoryModeMasked {
		r.level, r.policy = RedactPolicy, true
		src := pol.RedactPatterns
		if len(src) == 0 {
			src = DefaultRedactPatterns
		}
		r.patterns = make([]string, len(src))
		for i, p := range src {
			r.patterns[i] = strings.ToUpper(p)
		}
	}
	if !canSeeValues {
		r.level = RedactAll
	}
	return r
}

// StrictPolicy is pol for a document that leaves the server: masked,
// whatever pol's mode, by its own name patterns and the default ones.
func StrictPolicy(pol *storage.InventoryPolicy) *storage.InventoryPolicy {
	out := storage.InventoryPolicy{}
	if pol != nil {
		out = *pol
	}
	out.Mode = storage.InventoryModeMasked
	out.RedactPatterns = slices.Concat(DefaultRedactPatterns, out.RedactPatterns)
	return &out
}

// Level is how this redactor masks.
func (r *Redactor) Level() Redaction { return r.level }

// Masked is the number of values masked so far.
func (r *Redactor) Masked() int { return r.masked }

func (r *Redactor) nameMatches(name string) bool {
	up := strings.ToUpper(name)
	for _, p := range r.patterns {
		if ok, _ := path.Match(p, up); ok {
			return true
		}
	}
	return false
}

func (r *Redactor) flagMatches(flag string) bool {
	return r.nameMatches(strings.ReplaceAll(flag, "-", "_"))
}

// Value masks one variable's value.
func (r *Redactor) Value(name, value string) string {
	switch r.level {
	case RedactAll:
		if value == "" {
			return value
		}
		r.masked++
		return Mask
	case RedactPolicy:
		if r.nameMatches(name) && value != "" {
			r.masked++
			return Mask
		}
		return r.detect(value)
	}
	return value
}

// detect masks secrets found by shape inside s.
func (r *Redactor) detect(s string) string {
	out := s
	for _, re := range secretDetectors {
		keep := re.SubexpIndex("keep")
		out = re.ReplaceAllStringFunc(out, func(m string) string {
			r.masked++
			if keep < 0 {
				return Mask
			}
			sub := re.FindStringSubmatch(m)
			return sub[keep] + Mask + "@"
		})
	}
	return out
}

// Command masks secrets in a recorded command line: values assigned
// to names matching the policy, and secrets found by shape. Only the
// host's policy masks commands: they are shown in full to callers
// allowed to read the history, so RedactAll does not apply to them,
// but a masked policy does whatever the caller may see (#472: a
// caller without inventory:secrets used to get process command lines
// unmasked under a masked policy).
func (r *Redactor) Command(cmd string) string {
	if !r.policy {
		return cmd
	}
	var out strings.Builder
	for {
		m := assignment.FindStringSubmatchIndex(cmd)
		if m == nil {
			break
		}
		// Only the groups of one form are set: a name and its value.
		g := 2
		for m[g] < 0 {
			g += 4
		}
		name, next := cmd[m[g]:m[g+1]], m[g+1]
		if r.nameMatches(name) || g >= firstFlag && r.flagMatches(name) {
			r.masked++
			out.WriteString(cmd[:m[g+2]] + Mask)
			next = m[g+3]
		} else {
			// Its value may have a name of its own: -e DB_PASSWORD=x.
			out.WriteString(cmd[:next])
		}
		cmd = cmd[next:]
	}
	out.WriteString(cmd)
	return r.detect(out.String())
}

// Cmdline masks a process command line, argument by argument, as Command
// does. The value of a flag is the rest of its argument, or the whole next
// one unless that is a flag too.
func (r *Redactor) Cmdline(args []string) []string {
	if !r.policy || len(args) == 0 {
		return args
	}
	out := make([]string, len(args))
	secretNext := false
	for i, a := range args {
		flag := flagArgument.FindStringSubmatch(a)
		switch {
		case secretNext && a != "" && !strings.HasPrefix(a, "-"):
			out[i], secretNext = Mask, false
			r.masked++
		case flag != nil && r.flagMatches(flag[1]):
			out[i], secretNext = a, flag[2] == ""
			if flag[2] != "" {
				out[i] = strings.TrimSuffix(a, flag[2]) + "=" + Mask
				r.masked++
			}
		default:
			out[i], secretNext = r.Command(a), false
		}
	}
	return out
}

func (r *Redactor) vars(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = r.Value(k, v)
	}
	return out
}

// Snapshot returns a copy of snap with its values masked.
func (r *Redactor) Snapshot(snap *Snapshot) *Snapshot {
	if r.level == RedactNone || snap == nil {
		return snap
	}
	out := *snap
	out.Processes = make([]EnvProcess, len(snap.Processes))
	for i, p := range snap.Processes {
		p.Environment = r.vars(p.Environment)
		p.Cmdline = r.Cmdline(p.Cmdline)
		out.Processes[i] = p
	}
	out.Files = make([]EnvFile, len(snap.Files))
	for i, f := range snap.Files {
		f.Variables = r.vars(f.Variables)
		out.Files[i] = f
	}
	return &out
}
