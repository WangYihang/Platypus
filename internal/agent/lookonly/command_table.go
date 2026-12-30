package lookonly

import (
	"regexp"
	"slices"
	"strings"
)

// The command gate (#710 (c)). Even for an allowed (plugin, method), a wasm
// plugin that reaches host_exec or host_command while the host is look-only may
// run only a command this table names: an absolute program path and an exact
// argument list, with a constrained pattern only where a value must vary (a
// unit name, a number, a time, a host-discovered id). Everything else is
// refused — any other program, any extra or altered argument, any shell or
// interpreter — except a Windows PowerShell call whose script text is one the
// agent ships, matched by SHA-256.
//
// This is the barrier the manifest cannot be: the manifest pins the program a
// plugin may exec, but not its arguments, which the plugin builds and could set
// to `systemctl stop`, `rpm -e`, `docker exec` and the like. The command gate
// pins the arguments too, so a plugin on the look-only list that is replaced or
// subverted still cannot act on the host through a program it is allowed to run.
//
// CheckCommand is also where a call the agent cannot attribute to a method is
// refused (method == ""), so a command started off a background goroutine the
// plugin spawned, with no method in flight, cannot slip through.

// The host functions a command rule can be bound to. A rule counts only for the
// function named in it, so an entry for a host_command method (whose argv is
// pinned in the manifest, not built by the plugin) can never let the same
// program through host_exec, where the plugin does build the argv.
const (
	ViaExec    = "host_exec"
	ViaCommand = "host_command"
)

// argMatcher decides whether an argument list is one its (plugin, method) may
// run. The program is matched separately, against the rule's program set.
type argMatcher interface {
	match(args []string) bool
}

// commandRule is one allowed shape: any of programs (absolute paths), reached
// through the host function via, with arguments the matcher accepts. A method
// may have several rules (a package reader runs a different program per package
// manager, say).
type commandRule struct {
	via      string   // ViaExec or ViaCommand: the host function this rule is for
	programs []string // absolute paths; the resolved program must equal one
	args     argMatcher
}

func (r commandRule) allowsProgram(program string) bool {
	for _, p := range r.programs {
		if p == program {
			return true
		}
	}
	return false
}

// fixedArgs matches one exact argument list and nothing else.
type fixedArgs []string

func (f fixedArgs) match(args []string) bool {
	if len(args) != len(f) {
		return false
	}
	for i := range f {
		if args[i] != f[i] {
			return false
		}
	}
	return true
}

// fixedThenEach matches a fixed prefix followed by zero or more trailing
// arguments that each match tail — for commands whose trailing operands are
// host-discovered ids (container ids, /dev names) validated by a pattern. At
// least min trailing arguments are required (0 to allow an empty run).
type fixedThenEach struct {
	prefix []string
	tail   *regexp.Regexp
	min    int
}

func (f fixedThenEach) match(args []string) bool {
	if len(args) < len(f.prefix)+f.min {
		return false
	}
	for i := range f.prefix {
		if args[i] != f.prefix[i] {
			return false
		}
	}
	for _, a := range args[len(f.prefix):] {
		if !f.tail.MatchString(a) {
			return false
		}
	}
	return true
}

// matcherFunc adapts a function to argMatcher, for the few methods whose
// argument shape is irregular (optional flags in varying order, a validated
// free value): the function spells out exactly which arguments are allowed.
type matcherFunc func(args []string) bool

func (m matcherFunc) match(args []string) bool { return m(args) }

// CheckExecCommand reports why a host_exec command is refused for an allowed
// (plugin, method) on a look-only host, or "" when it is allowed. program is
// the single resolved absolute path the plugin asked to run (the manifest pins
// which programs it may name); args is the argument list the plugin built,
// after argv[0]. A method with no host_exec rule, an unattributed call
// (method == ""), an unlisted program, or arguments outside every rule is
// refused.
func CheckExecCommand(pluginID, method, program string, args []string) string {
	return check(ViaExec, pluginID, method, program, args, func(r commandRule) bool {
		return r.allowsProgram(program) && r.args.match(args)
	})
}

// CheckFixedCommand reports why a host_command (named manifest command) is
// refused, or "" when allowed. Unlike host_exec, the plugin builds neither part:
// programs is the manifest command's candidate path list (the first that exists
// runs) and args its fixed arguments. The rule must name the same candidate
// list and accept the arguments, so an edit to the plugin's manifest that the
// table does not mirror is refused (and TestCommandTable_MatchesManifests fails).
func CheckFixedCommand(pluginID, method string, programs, args []string) string {
	return check(ViaCommand, pluginID, method, strings.Join(programs, "|"), args, func(r commandRule) bool {
		return slices.Equal(r.programs, programs) && r.args.match(args)
	})
}

// check is the shared body: it refuses an unattributed call and a method with no
// rule for via, then returns "" if any such rule satisfies ok. shown names the
// program (or candidate list) in the refusal.
func check(via, pluginID, method, shown string, args []string, ok func(commandRule) bool) string {
	if method == "" {
		return RefuseCode + ": a command with no method in flight is refused on a look-only host"
	}
	rules, found := commandTable[pluginID][method]
	if !found {
		return RefuseCode + ": " + pluginID + " " + method + " may run no command on a look-only host"
	}
	for _, r := range rules {
		if r.via == via && ok(r) {
			return ""
		}
	}
	return RefuseCode + ": " + shown + " " + strings.Join(args, " ") +
		" is not a command " + pluginID + " " + method + " may run through " + via + " on a look-only host"
}

// CommandGated reports whether a (plugin, method) has any command-table entry —
// whether it is expected to run a command at all. Methods that only read files
// have none, so a command from one of them is refused by CheckCommand.
func CommandGated(pluginID, method string) bool {
	_, ok := commandTable[pluginID][method]
	return ok
}
