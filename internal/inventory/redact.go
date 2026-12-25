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
// any run, "?" one character) on the whole name. A pattern without "_" also
// matches a name that has some, or "-": *APIKEY* finds api_key and apiKey.
var DefaultRedactPatterns = []string{
	"*TOKEN*", "*SECRET*", "*PASSWORD*", "*PASSWD*", "*PASSPHRASE*",
	"*_KEY", "*_KEY_*", "*APIKEY*", "*CREDENTIAL*", "*PRIVATE*",
	"*AUTH*", "*COOKIE*", "*SESSION*", "*_DSN", "*DATABASEURL", "*_PASS", "*_PWD",
	"*ACCESSKEY*", "*SIGNINGKEY*", "*ENCRYPTIONKEY*", "*MASTERKEY*", "*ACCOUNTKEY*", "*SHAREDKEY*", "*SSHKEY*",
	"PASS", "DBPASS", "USERPASS", "DBPWD", "USERPWD",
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

// detector finds a secret by its shape. What it finds has one of needs: to
// look for those first is far quicker.
type detector struct {
	needs []string
	re    *regexp.Regexp
}

func (d detector) may(s string) bool {
	return slices.ContainsFunc(d.needs, func(need string) bool { return strings.Contains(s, need) })
}

// secretDetectors find secrets by shape, whatever the variable is
// called. Each match is replaced by Mask; the groups "keep" before it
// (the scheme and user of a URL) and "end" after it are kept.
var secretDetectors = []detector{
	{[]string{"PRIVATE KEY-----"}, regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(-----END [A-Z ]*PRIVATE KEY-----|$)`)},
	{[]string{"AKIA", "ASIA"}, regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{[]string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_"}, regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}\b`)},
	{[]string{"github_pat_"}, regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`)},
	{[]string{"glpat-"}, regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`)},
	{[]string{"xox"}, regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}\b`)},
	{[]string{"sk-"}, regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`)},
	// Platypus tokens are <prefix>_<id>.<secret>: mask both parts.
	{[]string{"pat_", "pst_", "plt_"}, regexp.MustCompile(`\b(pat|pst|plt)_[A-Za-z0-9_-]{16,}(\.[A-Za-z0-9_-]+)?\b`)},
	{[]string{"eyJ"}, regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)},
	{[]string{"://"}, regexp.MustCompile(`(?P<keep>[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:)[^/\s]+(?P<end>@)`)},
}

// shortFlags finds the passwords that tools take in a flag of one letter,
// which names nothing: -p is a port or a path elsewhere.
var shortFlags = func() detector {
	const args = `\b(?:[^|;&\n"']|"[^"]*"|'[^']*')*?\s`
	return detector{[]string{"mysql", "mariadb", "curl", "sshpass", "mongo", "login", "redis-cli"}, regexp.MustCompile(`(?P<keep>\b(?:` + strings.Join([]string{
		`(?:mysql|mariadb)[\w-]*` + args + `-p`, // a space would end it
		`curl` + args + `(?:-[A-Za-z]*[uU]\s*|--(?:proxy-)?user[ =]\s*)`,
		`(?:sshpass|mongo\w*|(?:docker|podman|nerdctl|buildah|helm)` + args + `login)` + args + `-p\s*`,
		`redis-cli` + args + `-a\s*`,
	}, "|") + `))(?:"[^"]*(?:"|$)|'[^']*(?:'|$)|[^\s;&|]+)`)}
}()

// assignment finds a name that a value follows in a command line; argument
// finds the end of the value. The groups are the names, a form each.
var assignment = regexp.MustCompile(strings.Join([]string{
	// $NAME = value and $env:NAME = value of PowerShell.
	`\$\{?(?:[A-Za-z]+:)?([A-Za-z_][A-Za-z0-9_]*)\}?[ \t]*\+?=+[ \t]*`,
	`(?i:SetEnvironmentVariable)\(\s*["']?([A-Za-z_][A-Za-z0-9_]*)["']?\s*,\s*`,
	`\b([A-Za-z_][A-Za-z0-9_-]*)=`, // also logfmt
	`--([A-Za-z][A-Za-z0-9_-]*)=`,
	// One dash starts a flag only at the start of a word: Get-Token is a
	// command.
	`(?:--|(?:^|[\s;&|({])-)([A-Za-z][A-Za-z0-9_-]*)(?:[ \t]+|:[ \t]*)`,
	// "name": value of JSON, also within a string of JSON, and what Python and
	// Ruby print.
	`\\*["']([A-Za-z_][A-Za-z0-9_.-]*)\\*["'][ \t]*(?::|=>)[ \t]*`,
	// name: "value" of JavaScript. Without quotes it may be any sentence.
	`\b([A-Za-z_][A-Za-z0-9_]*):[ \t]*\\*["']`,
}, "|"))

const (
	formCall  = 2 // SetEnvironmentVariable(name, value
	formEqual = 3 // name=value
	formSpace = 5 // --flag value
	formJSON  = 6 // "name": value
	formQuote = 7 // name: "value", found with the quote
)

// closingQuote is the length of the value in quotes that s starts with, 0 when
// it is in none. A quote within it has more backslashes than the first: \" in
// "…", and \\\" in \"…\", a string of JSON within another. A value that is cut
// goes on to the end.
func closingQuote(s string) int {
	outer := len(s) - len(strings.TrimLeft(s, `\`))
	if outer == len(s) || s[outer] != '"' && s[outer] != '\'' {
		return 0
	}
	quote, slashes := s[outer], 0
	for i := outer + 1; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			slashes++
			continue
		case s[i] == quote && slashes < outer:
			return i - slashes // the string around it ends
		case s[i] == quote && (slashes-outer)%(2*outer+2) == 0:
			return i + 1
		}
		slashes = 0
	}
	return len(s)
}

// noSecret is a value of JSON or Python that says no more than its name, or an
// object: its values have names of their own.
var noSecret = regexp.MustCompile(`^(?i:true|false|null|none|nil)\b|^\{`)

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
	if n := closingQuote(s); n > 0 {
		if form == formCall || form >= formJSON {
			return n
		}
		return n + until(s[n:], stop)
	}
	if form == formJSON {
		return a.endJSON(s, stop+`,}]"'\`)
	}
	if s[0] == '(' && form != formCall {
		if n := a.closed(s, ")"); n > 0 {
			return n + until(s[n:], stop)
		}
	}
	// What follows a space is no value if it is a flag itself.
	if form == formSpace && s[0] == '-' {
		return 0
	}
	return until(s, stop)
}

func (a *arguments) endJSON(s, stop string) int {
	if noSecret.MatchString(s) {
		return 0
	}
	if s[0] == '[' {
		if n := a.closed(s, "]"); n > 0 {
			return n
		}
		return len(s) // a list that is cut
	}
	return until(s, stop)
}

// closed is the length of s up to its first closer, 0 when there is none.
func (a *arguments) closed(s, closer string) int {
	if a.gone[closer] {
		return 0
	}
	n := strings.Index(s, closer)
	a.gone[closer] = n < 0
	return n + 1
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
	// builtin is how many of the first patterns are the default ones. Only
	// those have exceptions.
	builtin int
	// parts has of each pattern what a name must have, "" where that is unclear.
	parts []string
	// names has what was found of names: logs have the same ones in each line.
	names  map[string]hiding
	masked int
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
		if n := len(DefaultRedactPatterns); len(src) >= n && slices.Equal(src[:n], DefaultRedactPatterns) {
			r.builtin = n
		}
		r.names = map[string]hiding{}
		r.patterns = make([]string, len(src))
		for i, p := range src {
			r.patterns[i] = strings.ToUpper(p)
			r.parts = append(r.parts, separators.Replace(longestPart(r.patterns[i])))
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

// hiding says which values of a name are secret.
type hiding int

const (
	hideNone  hiding = iota
	hidePass         // not short numbers, true and false
	hideCount        // not numbers
	hideAll
)

// maxNames is how many names a Redactor remembers.
const maxNames = 1000

// hides says whether value is a secret, by its name.
func (r *Redactor) hides(name, value string) bool {
	how, known := r.names[name]
	if !known {
		how = r.hiding(name)
		if len(r.names) < maxNames {
			r.names[name] = how
		}
	}
	return how == hideAll || how == hidePass && !passed.MatchString(value) || how == hideCount && !count.MatchString(value)
}

var (
	// countName is a name of tokens that are counted. reset_tokens may be codes.
	countName = regexp.MustCompile(`^(?:.*\.)?(?:TOTAL|MAX|MIN|INPUT|OUTPUT|PROMPT|COMPLETION|CACHED)*TOKENS$|TOKENCOUNT$`)
	// More digits may be a secret.
	count  = regexp.MustCompile(`^(?i:-?[0-9]{1,10}(?:\.[0-9]+)?|true|false|null|none|nil)?[,;)\]}"']*$`)
	passed = regexp.MustCompile(`^(?i:[0-9]{1,4}|true|false|null|none|nil)?[,;)\]}"']*$`)
)

var separators = strings.NewReplacer("_", "", "-", "")

func (r *Redactor) hiding(name string) hiding {
	how, up := hideNone, strings.ToUpper(name)
	for i, p := range r.patterns {
		builtin := i < r.builtin
		forms := []string{up, strings.ReplaceAll(up, "-", "_")}
		if !strings.ContainsAny(p, "_-") {
			forms = append(forms, separators.Replace(up))
		}
		if !slices.ContainsFunc(forms, func(form string) bool {
			if builtin && p == "*AUTH*" {
				form = withoutAuthor(form)
			}
			ok, _ := path.Match(p, form)
			return ok
		}) {
			continue
		}
		switch {
		case builtin && p == "PASS":
			how = hidePass
		case builtin && p == "*TOKEN*" && countName.MatchString(separators.Replace(up)):
			how = hideCount
		default:
			return hideAll
		}
	}
	return how
}

// withoutAuthor takes author and authority out of a name, not authorization.
func withoutAuthor(name string) string {
	const author = "AUTHOR"
	var out strings.Builder
	for {
		before, after, found := strings.Cut(name, author)
		out.WriteString(before)
		if !found {
			return out.String()
		}
		if strings.HasPrefix(after, "IZ") || strings.HasPrefix(after, "IS") {
			out.WriteString(author)
		}
		name = after
	}
}

func longestPart(pattern string) string {
	longest := ""
	if !strings.ContainsAny(pattern, `[\`) {
		for _, part := range strings.FieldsFunc(pattern, func(c rune) bool { return c == '*' || c == '?' }) {
			if len(part) > len(longest) {
				longest = part
			}
		}
	}
	return longest
}

// mayName: s can have a name that matches. Most lines of a log have none, and
// to look at each name takes long.
func (r *Redactor) mayName(s string) bool {
	joined := separators.Replace(strings.ToUpper(s))
	return slices.ContainsFunc(r.parts, func(part string) bool { return strings.Contains(joined, part) })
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
		if value != "" && r.hides(name, value) {
			r.masked++
			return Mask
		}
		return r.detect(value)
	}
	return value
}

// detect masks secrets found by shape inside s.
func (r *Redactor) detect(s string) string {
	for _, d := range secretDetectors {
		s = r.replace(d, s)
	}
	return s
}

// replace masks what d finds in s, but for its groups "keep" and "end". A
// group that it lacks is empty.
func (r *Redactor) replace(d detector, s string) string {
	if !d.may(s) {
		return s
	}
	n := len(d.re.FindAllStringIndex(s, -1))
	if n == 0 {
		return s
	}
	r.masked += n
	return d.re.ReplaceAllString(s, "${keep}"+Mask+"${end}")
}

// Command masks secrets in a command line: values of names that match the
// policy, and what looks like a secret. Under a "masked" policy that is for
// every caller. RedactAll does not apply: who may read the history sees the
// commands.
func (r *Redactor) Command(cmd string) string {
	if !r.policy {
		return cmd
	}
	// First: -pmy-password would be the name of a flag below.
	cmd = r.replace(shortFlags, cmd)
	if !r.mayName(cmd) {
		return r.detect(cmd)
	}
	var out strings.Builder
	args := arguments{gone: map[string]bool{}}
	for {
		m := assignment.FindStringSubmatchIndex(cmd)
		if m == nil {
			break
		}
		// Only the group of one form is set: a name.
		form := (slices.IndexFunc(m[2:], func(at int) bool { return at >= 0 }) + 2) / 2
		// A value that stays may have a name of its own: -e DB_PASSWORD=x.
		name, next := cmd[m[2*form]:m[2*form+1]], m[2*form+1]
		if form == formQuote {
			m[1] -= len(cmd[next:m[1]]) - len(strings.TrimRight(cmd[next:m[1]], `\"'`))
		}
		if form == formEqual {
			name = r.afterDash(name)
		}
		if r.hides(name, "x") {
			if n := args.end(cmd[m[1]:], form); n > 0 && r.hides(name, cmd[m[1]:m[1]+n]) {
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

// afterDash is what follows the last dash of a name that is no secret as a
// whole.
func (r *Redactor) afterDash(name string) string {
	if r.hides(name, "x") {
		return name
	}
	return name[strings.LastIndexByte(name, '-')+1:]
}

// keyLines is how many lines of a private key are looked for its end.
const keyLines = 250

var (
	keyBegins = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	keyEnds   = regexp.MustCompile(`^.*?-----END [A-Z ]*PRIVATE KEY-----`)
	// keyPart is a line of a key whose end is missing, perhaps behind a prefix.
	keyPart = regexp.MustCompile(`^\s*$|^\s*(?:Proc-Type|DEK-Info):|(?:^|\s)[A-Za-z0-9+/=]{16,}\s*$`)
)

// Lines masks the lines of one log as Command does, and a private key over all
// of its lines.
func (r *Redactor) Lines(lines []string) []string {
	if !r.policy {
		return lines
	}
	out := make([]string, len(lines))
	for i := 0; i < len(lines); i++ {
		out[i] = r.Command(lines[i])
		begins := keyBegins.FindAllStringIndex(lines[i], -1)
		if begins == nil || keyEnds.MatchString(lines[i][begins[len(begins)-1][0]:]) {
			continue
		}
		for n := keyLength(lines[i+1:]); n > 0; n-- {
			i++
			out[i] = Mask
			if end := keyEnds.FindStringIndex(lines[i]); end != nil {
				out[i] += r.Command(lines[i][end[1]:])
			}
		}
	}
	return out
}

// keyLength is how many lines go on with a private key. A line that only
// speaks of a key must not hide the log after it.
func keyLength(lines []string) int {
	lines = lines[:min(len(lines), keyLines)]
	for i, line := range lines {
		if keyEnds.MatchString(line) {
			return i + 1
		}
		if keyBegins.MatchString(line) {
			break
		}
	}
	for i, line := range lines {
		if !keyPart.MatchString(line) || keyBegins.MatchString(line) {
			return i
		}
	}
	return len(lines)
}

// Cmdline masks a process command line, argument by argument, as Command
// does. The value of a flag is the rest of its argument, or the whole next
// one unless that is a flag too.
func (r *Redactor) Cmdline(args []string) []string {
	if !r.policy || len(args) == 0 {
		return args
	}
	out := make([]string, len(args))
	secretNext, name := false, ""
	for i, a := range args {
		flag := flagArgument.FindStringSubmatch(a)
		switch {
		case secretNext && a != "" && !strings.HasPrefix(a, "-") && r.hides(name, a):
			out[i], secretNext = Mask, false
			r.masked++
		case flag != nil && r.hides(flag[1], "x"):
			out[i], secretNext, name = a, flag[2] == "", flag[1]
			if flag[2] != "" && r.hides(name, flag[2][1:]) {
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
