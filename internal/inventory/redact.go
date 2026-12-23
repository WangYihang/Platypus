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
// called. Each match is replaced by Mask; the groups "keep" before it
// (the scheme and user of a URL) and "end" after it are kept.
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
	regexp.MustCompile(`(?P<keep>[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:)[^/\s]+(?P<end>@)`),
}

// shortFlags finds the passwords that tools take in a flag of one letter,
// which names nothing: -p is a port or a path elsewhere.
var shortFlags = func() *regexp.Regexp {
	const args = `\b(?:[^|;&\n"']|"[^"]*"|'[^']*')*?\s`
	return regexp.MustCompile(`(?P<keep>\b(?:` + strings.Join([]string{
		`(?:mysql|mariadb)[\w-]*` + args + `-p`, // a space would end it
		`curl` + args + `(?:-[A-Za-z]*[uU]\s*|--(?:proxy-)?user[ =]\s*)`,
		`(?:sshpass|mongo\w*|(?:docker|podman|nerdctl|buildah|helm)` + args + `login)` + args + `-p\s*`,
		`redis-cli` + args + `-a\s*`,
	}, "|") + `))(?:"[^"]*(?:"|$)|'[^']*(?:'|$)|[^\s;&|]+)`)
}()

// assignment finds a name that a value follows in a command line; argument
// finds the end of the value. The groups are the names, a form each: those of
// variables, then from firstFlag on those of flags.
var assignment = regexp.MustCompile(strings.Join([]string{
	// $NAME = value and $env:NAME = value of PowerShell.
	`\$\{?(?:[A-Za-z]+:)?([A-Za-z_][A-Za-z0-9_]*)\}?[ \t]*\+?=+[ \t]*`,
	`(?i:SetEnvironmentVariable)\(\s*["']?([A-Za-z_][A-Za-z0-9_]*)["']?\s*,\s*`,
	`\b([A-Za-z_][A-Za-z0-9_]*)=`,
	`--([A-Za-z][A-Za-z0-9_-]*)=`,
	// One dash starts a flag only at the start of a word: Get-Token is a
	// command.
	`(?:--|(?:^|[\s;&|({])-)([A-Za-z][A-Za-z0-9_-]*)(?:[ \t]+|:[ \t]*)`,
}, "|"))

const (
	formCall  = 2 // SetEnvironmentVariable(name, value
	firstFlag = 4
	formSpace = 5 // --flag value
)

// closers end a value that may have spaces: in quotes, or in parentheses as
// PowerShell has it.
var closers = map[byte]string{'"': `"`, '\'': `'`, '(': `)`}

const wordEnd = " \t\r\n\f;&|"

// arguments finds the values in a command line. It is asked about ever later
// parts of it, and remembers which closers do not come any more, so that it
// need not look for them again.
type arguments struct{ gone map[string]bool }

// end is the length of the value that s starts with, 0 when there is none.
func (a *arguments) end(s string, form int) int {
	if s == "" {
		return 0
	}
	stop := wordEnd
	if form == formCall {
		stop += ",)"
	}
	if c := closers[s[0]]; c != "" && !a.gone[c] && (c != ")" || form != formCall) {
		if n := strings.Index(s[1:], c); n >= 0 {
			end := n + 2
			if form != formCall {
				end += until(s[end:], stop)
			}
			return end
		}
		a.gone[c] = true
	}
	// What follows a space is no value if it is a flag itself.
	if form == formSpace && strings.IndexByte(`"'-`, s[0]) >= 0 {
		return 0
	}
	return until(s, stop)
}

// until is the length of what s has before one of the bytes of stop.
func until(s, stop string) int {
	if n := strings.IndexAny(s, stop); n >= 0 {
		return n
	}
	return len(s)
}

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
	for _, re := range secretDetectors {
		s = r.replace(re, s)
	}
	return s
}

// replace masks what re finds in s, but for its groups "keep" and "end". A
// group that re lacks is empty.
func (r *Redactor) replace(re *regexp.Regexp, s string) string {
	n := len(re.FindAllStringIndex(s, -1))
	if n == 0 {
		return s
	}
	r.masked += n
	return re.ReplaceAllString(s, "${keep}"+Mask+"${end}")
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
	// First: -pmy-password would be the name of a flag below.
	cmd = r.replace(shortFlags, cmd)
	var out strings.Builder
	args := arguments{gone: map[string]bool{}}
	for {
		m := assignment.FindStringSubmatchIndex(cmd)
		if m == nil {
			break
		}
		// Only the group of one form is set: a name.
		form := 1
		for m[2*form] < 0 {
			form++
		}
		// A value that stays may have a name of its own: -e DB_PASSWORD=x.
		name, next := cmd[m[2*form]:m[2*form+1]], m[2*form+1]
		if r.nameMatches(name) || form >= firstFlag && r.flagMatches(name) {
			if n := args.end(cmd[m[1]:], form); n > 0 {
				r.masked++
				out.WriteString(cmd[:m[1]] + Mask)
				cmd = cmd[m[1]+n:]
				continue
			}
		}
		out.WriteString(cmd[:next])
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
