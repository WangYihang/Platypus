package ending

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/agent"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// maxLeft bounds the answer: the data directory may be somebody's home.
const maxLeft = 50

var identity = strings.Repeat("[0-9a-f]", 16)

// made is every file that the agent makes in its data directory, as patterns
// of path.Match, also with ".tmp" at its end. A file that is missing here
// stays on the host and is reported as not the agent's: whoever adds a file
// to the agent adds it here.
var made = []string{
	"active", "server", "servers", "new-server", "join-key", "reboot-command", "reboot-ca.crt", "relay-hosts.json", "relay-hosts.json.new",
	// The identity. The first versions had it in the data directory itself; it
	// is moved before the agent connects, so what is there now is not ours.
	identity + "/client.key", identity + "/client.crt", identity + "/project_ca.crt",
	identity + "/server_keys", identity + "/tls_ca.crt",
	"bin/platypus-agent", "bin/platypus-agent.bak", "bin/platypus-agent.new", "bin/platypus-agent.[0-9]*.new",
	"bin/platypus-agent.exe", "bin/platypus-agent.exe.bak", "bin/platypus-agent.exe.new", "bin/platypus-agent.exe.[0-9]*.new",
	"ssh/sshd.exe", // see sshserve
	"plugins/catalog.json", "plugins/publishers/*.pub",
	"plugins/installed/*/*/plugin.yaml", "plugins/installed/*/*/*.wasm", "plugins/installed/*/*/*.wasm.minisig",
	"plugins/installed/*/state/kv/*", "plugins/quarantine/*/*",
	"plugins/uploads/*.json", "plugins/uploads/new-*",
}

// inUse are those that the agent needs until it ends.
var inUse = logs(StoppedFile, LockFile)

// logs adds the logs to files. Only the service of Windows has a folder for them.
func logs(files ...string) []string {
	if runtime.GOOS == "windows" {
		return append(files, "logs/agent.log", "logs/agent.log.[0-9]", "logs/stderr.log")
	}
	return append(files, "agent.log")
}

func matches(patterns []string, p string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		whole, _ := path.Match(pattern, p)
		tmp, _ := path.Match(pattern, strings.TrimSuffix(p, ".tmp"))
		return whole || tmp
	})
}

// leadsTo reports whether files of the patterns can be in the directory p.
func leadsTo(patterns []string, p string) bool {
	depth := strings.Count(p, "/") + 1
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		parts := strings.Split(pattern, "/")
		if len(parts) <= depth {
			return false
		}
		ok, _ := path.Match(strings.Join(parts[:depth], "/"), p)
		return ok
	})
}

// leftovers is what is still on the host.
type leftovers struct {
	list []*v2pb.AgentLeftover
	more uint32
}

func (l *leftovers) add(path, reason, message string) {
	// The first reason counts: a directory that cannot be opened fails twice.
	if slices.ContainsFunc(l.list, func(have *v2pb.AgentLeftover) bool { return have.Path == path }) {
		return
	}
	if len(l.list) == maxLeft {
		l.more++
		return
	}
	l.list = append(l.list, &v2pb.AgentLeftover{Path: path, Reason: reason, Message: message})
}

func (l *leftovers) failed(path string, err error) {
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		l.add(path, "failed", err.Error())
	}
}

// clean deletes the agent's files; last also those it uses until it ends.
func (e *Ender) clean(left *leftovers, last bool) {
	root, err := e.openData()
	if err != nil {
		left.failed(e.Data, err)
	} else {
		defer func() { _ = root.Close() }()
		e.prepareData(left, root)
	}
	for _, name := range []string{"platypus-agent", ".platypus-agent.tmp"} {
		e.removeOurs(left, e.host.cronDir, name, e.ourJob)
	}
	own := filepath.Join(e.host.home, ".platypus")
	for _, name := range []string{"proof.json", ".proof.json.tmp"} {
		e.removeOurs(left, own, name, e.ourProof)
	}
	if root != nil {
		e.sweepDir(left, root, ".", last)
	}
	e.removeProgram(left)
	if last {
		if root != nil {
			_ = root.Close() // Windows keeps a folder that is open
		}
		removeEmpty(append(e.dirs(), own))
	}
}

// prepareData reads what clean needs from the data directory, and ends the
// uploads, whose files are elsewhere.
func (e *Ender) prepareData(left *leftovers, root *os.Root) {
	if command, err := root.ReadFile("reboot-command"); err == nil {
		e.reboot = strings.TrimSpace(string(command))
	}
	for _, file := range e.DropUploads() {
		left.add(file, "failed", "the part file of an upload")
	}
}

// removeEmpty deletes those of dirs with nothing in them.
func removeEmpty(dirs []string) {
	for _, dir := range dirs {
		if fi, err := os.Lstat(dir); err == nil && fi.IsDir() {
			_ = os.Remove(dir)
		}
	}
}

// dirs are the data directory and the folder around it, if that is ours.
func (e *Ender) dirs() []string {
	dirs := []string{e.Data}
	if parent := filepath.Dir(e.Data); filepath.Base(parent) == ".platypus" || filepath.Base(parent) == "Platypus" {
		dirs = append(dirs, parent)
	}
	return dirs
}

// removeUnit keeps systemd from starting the agent, and deletes the unit that
// docs/agent-link.md describes. A unit from elsewhere stays.
func (e *Ender) removeUnit(left *leftovers) {
	if _, err := e.host.systemctl("disable", e.sup.name); err != nil {
		left.failed(e.sup.name, err)
	}
	out, _ := e.host.systemctl("show", "--property=FragmentPath", "--value", e.sup.name)
	file := strings.TrimSpace(out)
	if file == filepath.Join(e.host.unitDir, ServiceName+".service") {
		e.removeOurs(left, e.host.unitDir, filepath.Base(file), e.ourUnit)
	} else if file != "" {
		left.add(file, "not_ours", "")
	}
}

// removeOurs deletes the regular file name in dir if ours knows its content.
func (e *Ender) removeOurs(left *leftovers, dir, name string, ours func(content string) bool) {
	file := filepath.Join(dir, name)
	root, err := agent.OpenStateRoot(dir)
	if err != nil {
		if _, statErr := os.Stat(file); statErr == nil {
			left.failed(file, err)
		}
		return
	}
	defer func() { _ = root.Close() }()
	if fi, err := root.Lstat(name); err != nil {
		left.failed(file, err)
		return
	} else if !fi.Mode().IsRegular() {
		left.add(file, "not_ours", "")
		return
	}
	content, err := root.ReadFile(name)
	if err != nil {
		left.failed(file, err)
		return
	}
	if !ours(string(content)) {
		left.add(file, "not_ours", "")
		return
	}
	left.failed(file, root.Remove(name))
}

// ourJob reports whether content is what sys-cron-reboot-linux writes for this
// agent, to the letter: a file that somebody extended is theirs.
func (e *Ender) ourJob(content string) bool {
	return e.reboot != "" && content == "# Managed by Platypus — @reboot re-downloads the agent and starts it detached.\n"+
		"SHELL=/bin/sh\n"+
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n"+
		"@reboot root "+e.reboot+"\n"
}

// unit is that of docs/agent-link.md, for a normal user with a line User=.
var unit = regexp.MustCompile(`^\[Unit\]
Description=Platypus agent
Wants=network-online\.target
After=network-online\.target

\[Service\]
(?:User=\S+
)?Environment=HOME=\S+
(?:User=\S+
)?ExecStart=(\S+)
Restart=always
RestartSec=5

\[Install\]
WantedBy=multi-user\.target$`)

// ourUnit reports whether content is the unit of the documentation, for this
// agent.
func (e *Ender) ourUnit(content string) bool {
	m := unit.FindStringSubmatch(strings.TrimSpace(content))
	return m != nil && m[1] == e.Program
}

// ourProof reports whether content is what sys-home-proof wrote for this host.
func (e *Ender) ourProof(content string) bool {
	var proof struct {
		HostID string `json:"host_id"`
	}
	return e.hostID != "" && json.Unmarshal([]byte(content), &proof) == nil && proof.HostID == e.hostID
}

// sweepDir deletes the agent's files in dir of the data directory.
func (e *Ender) sweepDir(left *leftovers, root *os.Root, dir string, last bool) (empty bool) {
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		left.failed(filepath.Join(e.Data, dir), err)
		return false
	}
	empty = true
	for _, entry := range entries {
		if !e.sweepEntry(left, root, path.Join(dir, entry.Name()), entry, last) {
			empty = false
		}
	}
	return empty
}

// sweepEntry reports whether name is gone.
func (e *Ender) sweepEntry(left *leftovers, root *os.Root, name string, entry fs.DirEntry, last bool) bool {
	full := filepath.Join(e.Data, filepath.FromSlash(name))
	switch {
	case entry.IsDir() && (leadsTo(made, name) || leadsTo(inUse, name)):
		if !e.sweepDir(left, root, name, last) {
			return false
		}
	case entry.Type().IsRegular() && matches(inUse, name):
		if !last {
			return false
		}
	case entry.Type().IsRegular() && matches(made, name):
	default:
		left.add(full, "not_ours", "")
		return false
	}
	err := root.Remove(name)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if !sameFile(full, e.Program) {
		left.failed(full, err)
	}
	return false
}

// removeProgram deletes the agent's binary, or says why it is still there.
func (e *Ender) removeProgram(left *leftovers) {
	inside, err := filepath.Rel(e.Data, e.Program)
	inside = filepath.ToSlash(inside)
	ours := e.OwnProgram || err == nil && filepath.IsLocal(inside) && matches(made, inside)
	if !ours || e.OwnProgram {
		e.removeUpgrades(left, ours)
	}
	if !isRegular(e.Program) {
		return
	}
	if !ours {
		left.add(e.Program, "program", "")
		return
	}
	// Still there: Windows keeps a running program.
	dirs := []string{filepath.Dir(e.Program)}
	if !e.OwnProgram {
		dirs = append(dirs, e.dirs()...)
	}
	moved, err := e.host.deleteAtRestart(e.Program, dirs)
	if err != nil {
		left.failed(e.Program, err)
		return
	}
	left.add(moved, "restart", "")
}

// removeUpgrades deletes what an upgrade left beside the program, or names it:
// if the program is not ours, it may be of another agent that runs it.
func (e *Ender) removeUpgrades(left *leftovers, ours bool) {
	beside, _ := filepath.Glob(quoteGlob(e.Program) + ".[0-9]*.new")
	for _, file := range append(beside, e.Program+".bak", e.Program+".new") {
		switch {
		case !isRegular(file):
		case ours:
			left.failed(file, os.Remove(file))
		default:
			left.add(file, "program", "")
		}
	}
}

func isRegular(file string) bool {
	fi, err := os.Lstat(file) //nolint:gosec // G703: our program and what is beside it, and only looked at
	return err == nil && fi.Mode().IsRegular()
}

// quoteGlob is p as a pattern that matches only p. Windows has no quoting
// there, and these characters are rare enough in its paths.
func quoteGlob(p string) string {
	if filepath.Separator == '\\' {
		return p
	}
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(p)
}

func sameFile(a, b string) bool {
	x, errA := os.Lstat(a)
	y, errB := os.Lstat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}
