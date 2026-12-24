package changes

import (
	"cmp"
	"context"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The environment of a host: the programs that run, the files that set
// variables, and the variables of both. A program is every process of an
// executable and a user, so that a restart is no change. The value of a
// variable is secret: it may be a password.

const (
	itemProgram  = "program"
	itemFile     = "file"
	itemVariable = "variable"
)

// passing are variables of programs that differ with each login or start.
var passing = func() map[string]bool {
	out := map[string]bool{}
	for name := range strings.FieldsSeq(`
		SSH_CONNECTION SSH_CLIENT SSH_TTY SSH_AUTH_SOCK SSH_AGENT_PID GPG_AGENT_INFO GPG_TTY
		PWD OLDPWD SHLVL _ TERM COLUMNS LINES HOSTNAME WINDOWID TMUX TMUX_PANE STY WINDOW
		XDG_SESSION_ID XDG_VTNR XDG_ACTIVATION_TOKEN DESKTOP_STARTUP_ID SESSION_MANAGER DBUS_SESSION_BUS_ADDRESS
		INVOCATION_ID JOURNAL_STREAM SYSTEMD_EXEC_PID MAINPID WATCHDOG_PID LISTEN_PID LISTEN_FDS LISTEN_FDNAMES NOTIFY_SOCKET
		MONITOR_INVOCATION_ID TRIGGER_TIMER_REALTIME_USEC TRIGGER_TIMER_MONOTONIC_USEC SUDO_COMMAND
		TERM_SESSION_ID ITERM_SESSION_ID SECURITYSESSIONID SESSIONNAME CLIENTNAME WT_SESSION`) {
		out[name] = true
	}
	return out
}()

func readEnvironment(ctx context.Context, db *storage.DB, key Key, hostID string) (*Collection, error) {
	snap, err := head[inventory.Snapshot](ctx, db.EnvSnapshots().Get, hostID)
	if err != nil {
		return nil, err
	}
	return environmentItems(key, snap), nil
}

func environmentItems(key Key, snap *inventory.Snapshot) *Collection {
	out := &Collection{Unread: Unread{All: snap.Truncated}}
	for _, note := range snap.Errors {
		if file, _, ok := strings.Cut(note, ": "); ok && path.IsAbs(file) {
			out.Unread.Paths = append(out.Unread.Paths, file)
		}
	}
	var variables []Item
	for _, p := range programsOf(snap.Processes) {
		it := p.item()
		out.Items = append(out.Items, it)
		if p.unread {
			out.Unread.Sources = append(out.Unread.Sources, it.Source)
		}
		for name, values := range p.variables {
			variables = append(variables, variableItem(&it, name, values))
		}
	}
	for i := range snap.Files {
		f := &snap.Files[i]
		it := Item{Type: itemFile, Key: f.Path, Title: "File " + f.Path, User: f.User, Place: f.Path}
		it.Source = ref(it.Type, it.Key)
		out.Items = append(out.Items, it)
		if f.Truncated {
			out.Unread.Sources = append(out.Unread.Sources, it.Source)
		}
		for name, value := range f.Variables {
			variables = append(variables, variableItem(&it, name, []string{value}))
		}
	}
	// The same ones are left out each time.
	slices.SortFunc(variables, func(a, b Item) int { return strings.Compare(a.Key, b.Key) })
	if room := max(maxItems-len(out.Items), 0); len(variables) > room {
		variables, out.Full = variables[:room], true
	}
	out.Items = append(out.Items, variables...)
	return out
}

// variableItem is a variable of a program or file. With several values,
// after some of its processes were started again for example, the value is
// not known.
func variableItem(of *Item, name string, values []string) Item {
	it := Item{
		Type: itemVariable, Key: joinKey(of.Type, of.Key, name), Parent: ref(of.Type, of.Key), Comes: of.Comes,
		Title: "Variable " + name + " of " + strings.ToLower(of.Title[:1]) + of.Title[1:], User: of.User, Place: of.Place, Source: of.Source,
	}
	if len(values) == 1 {
		it.Fields = []Field{{Name: "value", Value: values[0], Secret: true}}
	}
	return it
}

// program is the processes of an executable, or of the script that an
// interpreter runs, and a user.
type program struct {
	executable, script, user string
	command                  string
	directories              []string
	variables                map[string][]string
	// unread: not every variable of every process is known.
	unread bool
}

// programsOf groups processes, in their order. Threads of the kernel have
// neither an executable nor arguments.
func programsOf(processes []inventory.EnvProcess) []*program {
	var out []*program
	at := map[[3]string]*program{}
	for i := range processes {
		proc := &processes[i]
		if proc.Executable == "" && len(proc.Cmdline) == 0 {
			continue
		}
		// An executable that was replaced by an update is the same program. One
		// that is not known goes by its first argument, unless the process
		// wrote something else there.
		executable := cmp.Or(strings.TrimSuffix(proc.Executable, " (deleted)"), plain(first(proc.Cmdline)), proc.Name)
		id := [3]string{executable, script(executable, proc), cmp.Or(proc.User, "uid "+strconv.Itoa(proc.UID))}
		p := at[id]
		if p == nil {
			p = &program{executable: id[0], script: id[1], user: id[2], command: strings.Join(proc.Cmdline, " "), variables: map[string][]string{}}
			at[id] = p
			out = append(out, p)
		}
		p.add(proc)
	}
	return out
}

func (p *program) add(proc *inventory.EnvProcess) {
	environment := proc.Environment
	if overwritten(environment) {
		environment, p.unread = nil, true
	}
	p.unread = p.unread || proc.EnvironmentError != "" || proc.EnvironmentTruncated
	for name, value := range environment {
		if !passing[strings.ToUpper(name)] {
			p.variables[name] = with(p.variables[name], value)
		}
	}
	// Whoever starts it from a terminal does so from anywhere.
	if _, terminal := proc.Environment["TERM"]; !terminal && proc.Cwd != "" {
		p.directories = with(p.directories, proc.Cwd)
	}
}

// variableName leaves room for ProgramFiles(x86) and BASH_FUNC_x%%.
var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.()%]*$`)

// overwritten: the process wrote its title over its environment, as Chromium
// does, so that pieces of its arguments look like variables.
func overwritten(environment map[string]string) bool {
	for name := range environment {
		if !variableName.MatchString(name) {
			return true
		}
	}
	return false
}

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func with(values []string, v string) []string {
	if slices.Contains(values, v) {
		return values
	}
	return append(values, v)
}

func (p *program) item() Item {
	title := "Program " + p.executable
	if p.script != "" {
		title += " running " + p.script
	}
	it := Item{
		Type: itemProgram, Key: joinKey(p.executable, p.script, p.user), Comes: true, Title: title, User: p.user, Place: p.executable,
		Fields: []Field{{Name: "command", Value: p.command, Private: true, Info: true}},
	}
	it.Source = ref(it.Type, it.Key)
	if len(p.directories) == 1 {
		it.Fields = append(it.Fields, Field{Name: "working_directory", Value: p.directories[0]})
	}
	return it
}

// interpreters are programs that are told apart by what they run. The
// value lists the options with a separate value.
var interpreters = map[string]string{
	"python": "-W -X", "pypy": "-W -X", "node": "-r --require --import --loader --env-file", "bun": "", "deno": "", "ruby": "-r -I", "perl": "-I",
	"php": "-c -d", "lua": "-l", "java": "-cp -classpath --class-path -p --module-path --add-modules", "Rscript": "",
	"bash": "-o -O --rcfile --init-file", "sh": "-o", "dash": "-o", "ash": "-o", "zsh": "-o", "ksh": "-o", "fish": "", "pwsh": "", "powershell": "",
}

var (
	versionSuffix = regexp.MustCompile(`[-.0-9]*(\.exe)?$`)
	// inlineCode matches the options whose value is the program itself:
	// -c, -lc, -e, -ne. In a shell -e is something else.
	inlineCode      = regexp.MustCompile(`^(-[A-Za-z]*[ceE]|--eval|--print|-Command|-EncodedCommand)$`)
	inlineShellCode = regexp.MustCompile(`^-[A-Za-z]*c$`)
	shell           = regexp.MustCompile(`^(ba|da|a|z|k|fi)?sh$`)
	drive           = regexp.MustCompile(`^([A-Za-z]:|\\\\)`)
	// multicall are one executable with many programs, named by the first
	// argument.
	multicall = regexp.MustCompile(`^(busybox|toybox|coreutils)`)
)

// script is what an interpreter runs: a file, a module or a class; "" when
// it is not known or its code is an argument, which may hold a secret.
func script(executable string, proc *inventory.EnvProcess) string {
	name := base(executable)
	args := proc.Cmdline
	if multicall.MatchString(name) {
		if len(args) > 1 && base(args[0]) == name {
			args = args[1:]
		}
		return plain(base(first(args)))
	}
	name = versionSuffix.ReplaceAllString(name, "")
	withValue, ok := interpreters[name]
	if !ok || len(args) < 2 {
		return ""
	}
	java, code := name == "java", inlineCode
	if shell.MatchString(name) {
		code = inlineShellCode
	}
	return scriptIn(args[1:], strings.Fields(withValue), proc.Cwd, func(a string) bool { return !java && code.MatchString(a) }, !java)
}

// scriptIn finds what the arguments of an interpreter name. isFile: an
// argument without an option is a file, not a class.
func scriptIn(args, withValue []string, cwd string, isCode func(string) bool, isFile bool) string {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case slices.Contains(withValue, a):
			i++
		case slices.Contains([]string{"-m", "-jar", "-f", "-File"}, a):
			return plain(inDirectory(first(args[i+1:]), cwd, a != "-m"))
		case isCode(a):
			return ""
		case strings.HasPrefix(a, "-") || a == "run":
		default:
			return plain(inDirectory(a, cwd, isFile))
		}
	}
	return ""
}

func base(file string) string { return file[strings.LastIndexAny(file, `/\\`)+1:] }

// inDirectory is the path of a file that is named from cwd.
func inDirectory(name, cwd string, file bool) string {
	if name == "" || !file || !path.IsAbs(cwd) || path.IsAbs(name) || drive.MatchString(name) || strings.Contains(name, "://") {
		return name
	}
	return path.Join(cwd, name)
}

// plain is text if it can be a name; an argument may be anything.
func plain(text string) string {
	if len(text) > 256 || strings.ContainsAny(text, " \t\r\n=@") || strings.Contains(text, "://") {
		return ""
	}
	return text
}
