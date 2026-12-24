package sshaudit

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

const mainConfig = "/etc/ssh/sshd_config"

// view is one set of sshd settings to judge: the global ones, those for
// root, or those inside a Match block.
type view struct {
	// block is the Match block's own settings, nil outside of one.
	block []Setting
	base  Effective
	files []Setting
}

// get is the keyword's value, "" when it is not known.
func (v *view) get(keyword string) string {
	if s := findSetting(v.block, keyword); s != nil {
		return strings.ToLower(s.Value)
	}
	if s := v.effective(keyword); s != nil {
		return strings.ToLower(s.Value)
	}
	return ""
}

func (v *view) effective(keyword string) *EffectiveSetting {
	for i := range v.base.Settings {
		if v.base.Settings[i].Keyword == keyword {
			return &v.base.Settings[i]
		}
	}
	return nil
}

func findSetting(settings []Setting, keyword string) *Setting {
	for i := range settings {
		if settings[i].Keyword == keyword && !settings[i].Shadowed {
			return &settings[i]
		}
	}
	return nil
}

// where says which line sets the keyword, and how sure that is what
// sshd uses.
func (v *view) where(keyword string) (evidence, confidence string) {
	if s := findSetting(v.block, keyword); s != nil {
		return fmt.Sprintf("%s:%d: %s %s (in Match %s)", s.File, s.Line, keyword, s.Value, strings.Join(s.Match, " / ")), ConfidenceMedium
	}
	eff := v.effective(keyword)
	if eff == nil {
		return keyword, ConfidenceLow
	}
	confidence = ConfidenceHigh
	if v.base.Source != SourceSSHD {
		confidence = ConfidenceMedium
	}
	for _, s := range v.files {
		if s.Keyword == keyword && !s.Shadowed && strings.EqualFold(s.Value, eff.Value) {
			in := ""
			if len(s.Match) > 0 {
				in = " (in Match " + strings.Join(s.Match, " / ") + ")"
			}
			return fmt.Sprintf("%s:%d: %s %s%s", s.File, s.Line, keyword, s.Value, in), confidence
		}
	}
	if eff.Origin == "default" {
		return fmt.Sprintf("%s: %s %s (not set, the documented default)", mainConfig, keyword, eff.Value), ConfidenceLow
	}
	return fmt.Sprintf("%s: %s %s (as sshd -T prints it)", mainConfig, keyword, eff.Value), confidence
}

// settingRule judges settings. judge returns the severity, "" for
// none. keywords are what it looks at and, when it applies, the
// evidence; a Match block is judged when it sets one of them.
type settingRule struct {
	rule     string
	keywords []string
	// root judges the settings for root instead of the global ones.
	root  bool
	judge func(v *view) string
}

// when is a judge for one keyword.
func when(keyword, severity string, bad func(value string) bool) func(v *view) string {
	return func(v *view) string {
		if value := v.get(keyword); value != "" && bad(value) {
			return severity
		}
		return ""
	}
}

func is(values ...string) func(string) bool {
	return func(v string) bool { return slices.Contains(values, v) }
}

func isNot(value string) func(string) bool { return func(v string) bool { return v != value } }

func single(rule, keyword, severity string, bad func(string) bool) settingRule {
	return settingRule{rule: rule, keywords: []string{keyword}, judge: when(keyword, severity, bad)}
}

var settingRules = []settingRule{
	{rule: "permit_empty_passwords", keywords: []string{"permitemptypasswords", "passwordauthentication"}, judge: func(v *view) string {
		switch {
		case v.get("permitemptypasswords") != "yes":
			return ""
		case v.get("passwordauthentication") == "yes":
			return storage.SeverityCritical
		}
		return storage.SeverityMedium
	}},
	{rule: "root_password_login", root: true, keywords: []string{"permitrootlogin", "passwordauthentication"}, judge: func(v *view) string {
		if v.get("permitrootlogin") == "yes" && v.get("passwordauthentication") == "yes" {
			return storage.SeverityHigh
		}
		return ""
	}},
	{rule: "root_login", root: true, keywords: []string{"permitrootlogin"}, judge: func(v *view) string {
		switch v.get("permitrootlogin") {
		case "yes":
			if v.get("passwordauthentication") == "yes" {
				return "" // root_password_login
			}
			return storage.SeverityMedium
		case "prohibit-password", "without-password", "forced-commands-only":
			return storage.SeverityInfo
		}
		return ""
	}},
	single("password_authentication", "passwordauthentication", storage.SeverityMedium, is("yes")),
	{rule: "keyboard_interactive", keywords: []string{"kbdinteractiveauthentication", "usepam"}, judge: func(v *view) string {
		if v.get("kbdinteractiveauthentication") == "yes" && v.get("usepam") == "yes" {
			return storage.SeverityLow
		}
		return ""
	}},
	single("protocol_1", "protocol", storage.SeverityCritical, func(v string) bool {
		return slices.Contains(strings.Split(v, ","), "1")
	}),
	single("strict_modes_off", "strictmodes", storage.SeverityHigh, is("no")),
	single("hostbased_authentication", "hostbasedauthentication", storage.SeverityMedium, is("yes")),
	single("permit_user_environment", "permituserenvironment", storage.SeverityMedium, isNot("no")),
	single("gateway_ports", "gatewayports", storage.SeverityMedium, isNot("no")),
	single("login_grace_time_unlimited", "logingracetime", storage.SeverityMedium, is("0", "0s", "0m")),
	single("max_auth_tries", "maxauthtries", storage.SeverityLow, func(v string) bool {
		n, err := strconv.Atoi(v)
		return err == nil && n > 6
	}),
	single("permit_tunnel", "permittunnel", storage.SeverityLow, isNot("no")),
	single("x11_forwarding", "x11forwarding", storage.SeverityLow, is("yes")),
	single("log_level_quiet", "loglevel", storage.SeverityLow, is("quiet", "fatal", "error")),
}

// sshdSettings judges the global settings, those for root and every
// Match block.
func (e *evaluation) sshdSettings() {
	c := &e.audit.Config
	global := &view{base: c.Effective, files: blockSettings(c.Settings, nil)}
	root := global
	if len(c.EffectiveRoot.Settings) > 0 {
		root = &view{base: c.EffectiveRoot, files: c.Settings}
	}
	views := []*view{nil} // the first is global or root, by rule
	for _, b := range c.MatchBlocks {
		if block := blockSettings(c.Settings, b.Match); len(block) > 0 {
			views = append(views, &view{block: block, base: c.Effective, files: global.files})
		}
	}
	for _, r := range settingRules {
		for i, v := range views {
			switch {
			case i > 0 && !slices.ContainsFunc(r.keywords, func(k string) bool { return findSetting(v.block, k) != nil }):
				continue
			case i == 0 && r.root:
				v = root
			case i == 0:
				v = global
			}
			if severity := r.judge(v); severity != "" {
				e.settingHit(r, v, severity)
			}
		}
	}
}

// blockSettings are the settings of a Match block that sshd uses there,
// or those outside of any for a nil match.
// Blocks with the same criteria read as one, as the collector marks
// what is shadowed.
func blockSettings(settings []Setting, match []string) []Setting {
	var out []Setting
	for _, s := range settings {
		if !s.Shadowed && slices.Equal(s.Match, match) {
			out = append(out, s)
		}
	}
	return out
}

// settingHit gives the finding the confidence of its weakest part.
func (e *evaluation) settingHit(r settingRule, v *view, severity string) {
	confidence := ConfidenceHigh
	parts := make([]string, 0, len(r.keywords))
	for _, k := range r.keywords {
		if v.get(k) == "" {
			continue
		}
		where, sure := v.where(k)
		parts = append(parts, where)
		if hostaudit.ConfidenceRank(sure) < hostaudit.ConfidenceRank(confidence) {
			confidence = sure
		}
	}
	line := strings.Join(parts, "; ")
	if slices.ContainsFunc(e.hits[r.rule], func(h hostaudit.Hit) bool { return h.Evidence == hostaudit.OneLine(line) }) {
		return // root's settings, or two blocks alike
	}
	e.hit(r.rule, severity, confidence, "%s", line)
}

// weakAlgorithm is an algorithm worth a finding, by the start of its
// name.
type weakAlgorithm struct{ prefix, severity string }

// weakAlgorithms are those of each list; the first match counts.
var weakAlgorithms = []struct {
	rule     string
	keywords []string
	weak     []weakAlgorithm
}{
	{"weak_ciphers", []string{"ciphers"}, []weakAlgorithm{
		{"aes", storage.SeverityLow}, // the CBC modes, see weakIn
		{"3des", storage.SeverityMedium}, {"blowfish", storage.SeverityMedium}, {"cast128", storage.SeverityMedium},
		{"arcfour", storage.SeverityMedium}, {"des", storage.SeverityMedium}, {"rijndael", storage.SeverityLow},
	}},
	{"weak_kex", []string{"kexalgorithms"}, []weakAlgorithm{
		{"diffie-hellman-group1-sha1", storage.SeverityMedium}, {"gss-group1-sha1", storage.SeverityMedium},
		{"rsa1024-sha1", storage.SeverityMedium},
		{"diffie-hellman-group14-sha1", storage.SeverityLow}, {"gss-group14-sha1", storage.SeverityLow},
		{"diffie-hellman-group-exchange-sha1", storage.SeverityLow}, {"gss-gex-sha1", storage.SeverityLow},
	}},
	{"weak_macs", []string{"macs"}, []weakAlgorithm{
		{"hmac-md5", storage.SeverityMedium}, {"hmac-sha1-96", storage.SeverityMedium}, {"hmac-ripemd160", storage.SeverityLow},
		{"hmac-sha1", storage.SeverityInfo}, {"umac-64", storage.SeverityInfo},
	}},
	{"weak_signature_algorithms", []string{"hostkeyalgorithms", "pubkeyacceptedalgorithms", "pubkeyacceptedkeytypes"}, []weakAlgorithm{
		{"ssh-dss", storage.SeverityMedium}, {"ssh-rsa", storage.SeverityLow},
	}},
}

// algorithms judges the algorithm lists, which only sshd -T can tell:
// they depend on the version and the build.
func (e *evaluation) algorithms() {
	if e.audit.Config.Effective.Source != SourceSSHD {
		return
	}
	v := &view{base: e.audit.Config.Effective, files: e.audit.Config.Settings}
	for _, w := range weakAlgorithms {
		for _, keyword := range w.keywords {
			if names, severity := weakIn(v.get(keyword), w.weak); len(names) > 0 {
				e.hit(w.rule, severity, ConfidenceHigh, "%s allows %s", e.algorithmsAt(keyword), strings.Join(names, ", "))
			}
		}
	}
}

// weakIn returns the weak names in an algorithm list and the highest of
// their severities.
func weakIn(list string, weak []weakAlgorithm) (names []string, severity string) {
	for name := range strings.SplitSeq(list, ",") {
		i := slices.IndexFunc(weak, func(w weakAlgorithm) bool {
			return strings.HasPrefix(name, w.prefix) && (w.prefix != "aes" || strings.HasSuffix(name, "-cbc"))
		})
		if i < 0 {
			continue
		}
		names = append(names, name)
		if slices.Index(hostaudit.Severities, weak[i].severity) > slices.Index(hostaudit.Severities, severity) {
			severity = weak[i].severity
		}
	}
	return names, severity
}

// algorithmsAt is the line that sets an algorithm list. sshd prints the
// list expanded, so it is not compared.
func (e *evaluation) algorithmsAt(keyword string) string {
	for _, s := range e.audit.Config.Settings {
		if s.Keyword == keyword && !s.Shadowed && len(s.Match) == 0 {
			return fmt.Sprintf("%s:%d: %s", s.File, s.Line, keyword)
		}
	}
	return fmt.Sprintf("%s: %s (not set, sshd's default)", mainConfig, keyword)
}

// sshdFiles judges who can change the configuration, and where else
// keys come from.
func (e *evaluation) sshdFiles() {
	c := &e.audit.Config
	for _, f := range c.Files {
		if problem, _ := f.writableByOthers(0); problem != "" {
			e.hit("config_file_permissions", storage.SeverityHigh, ConfidenceHigh, "%s: %s", f.Path, problem)
		}
	}
	for _, s := range c.ExternalKeySources {
		where := mainConfig
		for _, f := range c.Settings {
			if f.Keyword == s.Keyword && f.Value == s.Value && !f.Shadowed && slices.Equal(f.Match, s.Match) {
				where = fmt.Sprintf("%s:%d", f.File, f.Line)
				break
			}
		}
		// The value may be a command: it is not repeated here.
		e.hit("external_key_sources", storage.SeverityInfo, ConfidenceHigh, "%s: %s is set", where, s.Keyword)
	}
	e.privateKeyWarnings("", c.Warnings)
}

// privateKeyWarnings reports configuration files that hold a private
// key; the collector does not read further.
func (e *evaluation) privateKeyWarnings(user string, warnings []Warning) {
	for _, w := range warnings {
		if w.Code == "private_key_in_config" {
			e.hit("private_key_in_config", storage.SeverityHigh, ConfidenceHigh, "%s%s", userPrefix(user), w.Path)
		}
	}
}

func (e *evaluation) hostKeys() {
	c := &e.audit.Config
	for _, f := range c.PrivateHostKeys {
		if problem, group := f.readableByOthers(0); problem != "" {
			severity := storage.SeverityHigh
			if group { // Fedora's ssh_keys group
				severity = storage.SeverityInfo
			}
			e.hit("host_private_key_permissions", severity, ConfidenceHigh, "%s: %s", f.Path, problem)
		}
	}
	for _, k := range c.HostKeys {
		bits := int64(0)
		if k.Bits != nil {
			bits = *k.Bits
		}
		if weakKey(k.Type, bits) {
			e.hit("weak_host_key", storage.SeverityHigh, ConfidenceHigh, "%s: %s %d bits %s", k.Path, k.Type, bits, k.Fingerprint)
		}
	}
}

// weakKey: DSA, and RSA under 2048 bits. bits 0 is unknown.
func weakKey(keyType string, bits int64) bool {
	return keyType == "ssh-dss" || (keyType == "ssh-rsa" && bits > 0 && bits < 2048)
}
