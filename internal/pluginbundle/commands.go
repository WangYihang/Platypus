package pluginbundle

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// CapCommandsSpec is a list of whole command lines; the plugin picks one by
// its name and can add nothing (docs/design/fixed-commands.md).
type CapCommandsSpec []FixedCommand

type FixedCommand struct {
	Name string `yaml:"name"`
	// Program: the first that exists is started.
	Program []string `yaml:"program"`
	Args    []string `yaml:"args,omitempty"`
	// User is the system user it runs as; empty is that of the agent.
	User           string `yaml:"user,omitempty"`
	TimeoutSeconds int    `yaml:"timeout_seconds"`
	// MaxOutputKB limits stdout and stderr, each.
	MaxOutputKB int `yaml:"max_output_kb"`
}

const maxFixedCommands = 64

var (
	commandNameRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	userNameRegexp    = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	printableRegexp   = regexp.MustCompile(`^[ -~]*$`)
	plainWordRegexp   = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)
)

// Line is what the administrator approves. Two commands that run something
// different have different lines, as an upgrade is compared by them. The agent
// writes the old ones and the server the new: another format would ask for an
// approval of every command once.
func (c FixedCommand) Line() string {
	user := "user " + c.User
	if c.User == "" {
		user = "the user of the agent"
	}
	words := make([]string, 0, len(c.Program)+len(c.Args))
	for i, p := range c.Program {
		if w := shellQuote(p); i == 0 {
			words = append(words, w)
		} else {
			// A quoted word has no bare bracket, so it cannot look like this.
			words = append(words, "(or "+w+")")
		}
	}
	for _, a := range c.Args {
		words = append(words, shellQuote(a))
	}
	return fmt.Sprintf("%s, as %s, up to %d s: %s", c.Name, user, c.TimeoutSeconds, strings.Join(words, " "))
}

// shellQuote prefers double quotes for a text with single ones, such as SQL:
// whoever approves it has to be able to read it.
func shellQuote(s string) string {
	switch {
	case plainWordRegexp.MatchString(s):
		return s
	case strings.Contains(s, "'") && !strings.ContainsAny(s, "\"$`\\"):
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Lines are the lines of all commands.
func (s CapCommandsSpec) Lines() []string {
	out := make([]string, len(s))
	for i, c := range s {
		out[i] = c.Line()
	}
	return out
}

// Find is the command with that name.
func (s CapCommandsSpec) Find(name string) (FixedCommand, bool) {
	i := slices.IndexFunc(s, func(c FixedCommand) bool { return c.Name == name })
	if i < 0 {
		return FixedCommand{}, false
	}
	return s[i], true
}

// validateCommands also asks for what keeps an agent without this capability
// from installing the plugin: such an agent skips the field.
func (m *Manifest) validateCommands() error {
	commands := m.Capabilities.Commands
	if commands == nil {
		return nil
	}
	var errs []error
	if len(commands) == 0 || len(commands) > maxFixedCommands {
		errs = append(errs, fmt.Errorf("capabilities.commands needs 1 to %d commands", maxFixedCommands))
	}
	if !slices.Contains(m.RequiresFeatures, plugincompat.FeatureFixedCommands) {
		errs = append(errs, fmt.Errorf("capabilities.commands needs %q in requires_features", plugincompat.FeatureFixedCommands))
	}
	if !slices.Equal(m.Runtime.OSTargets, []string{"linux"}) {
		errs = append(errs, errors.New("capabilities.commands works on Linux only: set runtime.os_targets to [linux]"))
	}
	seen := map[string]bool{}
	for i, c := range commands {
		if err := c.validate(); err != nil {
			errs = append(errs, fmt.Errorf("capabilities.commands[%d]: %w", i, err))
		}
		if seen[c.Name] {
			errs = append(errs, fmt.Errorf("capabilities.commands[%d]: the name %q is used twice", i, c.Name))
		}
		seen[c.Name] = true
	}
	return errors.Join(errs...)
}

func (c FixedCommand) validate() error {
	var errs []error
	if !commandNameRegexp.MatchString(c.Name) {
		errs = append(errs, fmt.Errorf("name=%q must be of a-z, 0-9 and -", c.Name))
	}
	if len(c.Program) == 0 {
		errs = append(errs, errors.New("program is required"))
	}
	for _, p := range c.Program {
		if !path.IsAbs(p) || path.Clean(p) != p || p == "/" || !printableRegexp.MatchString(p) {
			errs = append(errs, fmt.Errorf("program %q must be a plain absolute path", p))
		}
	}
	for i, a := range c.Args {
		if !printableRegexp.MatchString(a) {
			errs = append(errs, fmt.Errorf("args[%d] may have printable ASCII only", i))
		}
	}
	if c.User != "" && !userNameRegexp.MatchString(c.User) {
		errs = append(errs, fmt.Errorf("user=%q is not the name of a system user", c.User))
	}
	return errors.Join(append(errs, within("timeout_seconds", c.TimeoutSeconds, 60), within("max_output_kb", c.MaxOutputKB, 4096))...)
}

func within(field string, value, most int) error {
	if value < 1 || value > most {
		return fmt.Errorf("%s must be 1 to %d", field, most)
	}
	return nil
}
