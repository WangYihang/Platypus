package plugin

import (
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
)

// Look-only read-path enforcement (#710, H1.4). The request gate already limits
// a look-only host to a fixed set of (plugin, method) readers, and the second
// barrier (look_only_guard.go) refuses every host function that runs, writes or
// connects. This layer bounds what the surviving read functions — read,
// readRange (content), listdir, stat, readlink (looking) — may touch: for the
// method in flight, only the paths the agent's own table (lookonly.ReadRule)
// allows for that function class, independent of the manifest. A method with no
// row reads nothing. The sensitive parts of /proc are refused outright, whatever
// the table says.
//
// The check runs on the path the caller asked for AND on the real path it
// resolved to (symlinks followed by the openat walk in host_fs_target_unix.go),
// so a link swapped in after the allowlist check still lands on the resolved
// path here. Content vs looking lets a reader see that a private key or a
// credential file is there, and its mode, without reading the bytes.

// errLookOnlyRead refuses a read the look-only table does not allow. Its text
// starts with the look-only refuse code so the wire envelope reads as one.
var errLookOnlyRead = errors.New(lookonly.RefuseCode + ": path not readable on a look-only host for this method")

// readOp is the file host function in flight, finer-grained than the table's
// look/content split: it lets the /proc/<pid>/fd give-back (see netFDGiveBack)
// allow listing and readlink without allowing stat or content.
type readOp int

const (
	opRead     readOp = iota // read, readRange (content)
	opListDir                // listdir (look)
	opStat                   // stat (look)
	opReadlink               // readlink (look)
)

func (op readOp) class() lookonly.ReadClass {
	if op == opRead {
		return lookonly.ReadContent
	}
	return lookonly.ReadLook
}

// procAlwaysDenied matches the parts of /proc that reveal a process's memory,
// environment or filesystem view: environ, mem, cwd, root, the memory maps and
// the like, for any pid, self, thread-self or a thread under task/. These are
// never readable under look-only, whatever a method's table row says, and also
// not through anything below root/.
var procAlwaysDenied = regexp.MustCompile(
	`^/proc/(self|thread-self|[0-9]+)(/task/[0-9]+)?/` +
		`(environ|mem|cwd|root|maps|map_files|pagemap|auxv|smaps|smaps_rollup|stack|syscall)(/.*)?$`)

// procFDPath matches a process's open-file directory or an entry in it. It is
// denied like the above, except for the narrow give-back in netFDGiveBack.
var procFDPath = regexp.MustCompile(
	`^/proc/(self|thread-self|[0-9]+)(/task/[0-9]+)?/fd(/.*)?$`)

// procFDEntry matches a single open-file link, /proc/<pid>/fd/<n>. The readlink
// host function only returns such a link's target when it names a socket (see
// fsReadlink), so the give-back maps a socket to its owning process without
// disclosing the paths of a process's open files.
var procFDEntry = regexp.MustCompile(
	`^/proc/(self|thread-self|[0-9]+)(/task/[0-9]+)?/fd/[0-9]+$`)

// netFDGiveBack reports whether the method in flight may look at /proc/<pid>/fd
// under look-only. Which process listens on a port is among the first things an
// operator looks up, so the socket readers get it back, and nothing else: only
// to list the fd directory or readlink an entry (never to stat an entry or read
// its content), only for the readers that walk fd to map a socket to its owning
// process — sys-net list_listeners / list_connections and sys-net-security
// collect_network_security, which does it for the same purpose. readlink still
// answers only socket links (fdReadlinkWithheld), so no other open file leaks.
func (pctx *pluginCtx) netFDGiveBack(op readOp) bool {
	if op != opListDir && op != opReadlink {
		return false
	}
	if pctx.manifest == nil {
		return false
	}
	switch pctx.manifest.ID {
	case "com.platypus.sys-net-linux":
		return pctx.method() == "list_listeners" || pctx.method() == "list_connections"
	case "com.platypus.sys-net-security-linux":
		return pctx.method() == "collect_network_security"
	}
	return false
}

// fdReadlinkWithheld reports whether a readlink answer for a /proc/<pid>/fd
// entry must be withheld under look-only: such a link is answered only when it
// names a socket, so the net give-back cannot disclose the path of any other
// open file a process holds. It applies only to fd entries and only when
// look-only is active; every other readlink is unaffected.
func fdReadlinkWithheld(active bool, link, target string) bool {
	return active && procFDEntry.MatchString(link) && !strings.HasPrefix(target, "socket:")
}

// lookOnlyReadCheck refuses a read on a look-only host that the agent's table
// does not allow for the method in flight. requested is the path the plugin
// asked for; resolved is the real path the openat walk reached (empty when
// there is none yet). It returns nil when the host is not look-only.
func (pctx *pluginCtx) lookOnlyReadCheck(requested, resolved string, op readOp) error {
	if !lookonly.Active() {
		return nil
	}
	cleanReq := filepath.Clean(requested)
	if pctx.lookOnlyReadPermits(cleanReq, resolved, op) {
		return nil
	}
	if readRefused != nil { // tests only; observe-only, never changes the decision
		p := resolved
		if p == "" {
			p = cleanReq
		}
		readRefused(pctx.id, pctx.method(), p, op.class())
	}
	return errLookOnlyRead
}

// readRefused, when non-nil, is called with each look-only read the agent
// refuses — the plugin, the method, the path reached (the resolved path, or the
// requested one when nothing resolved) and the op's class. It only observes and
// cannot change the decision; it is nil in production and set by tests.
var readRefused func(plugin, method, path string, class lookonly.ReadClass)

// lookOnlyReadPermits reports whether the agent's table allows this read for the
// method in flight: the always-denied /proc rules first, then the method's row
// (no row refuses everything) and its look/content globs.
func (pctx *pluginCtx) lookOnlyReadPermits(cleanReq, resolved string, op readOp) bool {
	if pctx.procReadDenied(cleanReq, resolved, op) {
		return false
	}
	id := ""
	if pctx.manifest != nil {
		id = pctx.manifest.ID
	}
	look, content, anyLook, hasRow := lookonly.ReadRule(id, pctx.method())
	if !hasRow {
		return false
	}
	return pctx.readRuleAllows(op, resolved, look, content, anyLook)
}

// procReadDenied reports whether the always-denied /proc rules refuse this read:
// the sensitive /proc entries are never readable, and /proc/<pid>/fd only
// through the narrow socket-lookup give-back (and even then the table row must
// still list the fd globs, which lookOnlyReadCheck checks afterwards).
func (pctx *pluginCtx) procReadDenied(cleanReq, resolved string, op readOp) bool {
	if procAlwaysDenied.MatchString(cleanReq) || (resolved != "" && procAlwaysDenied.MatchString(resolved)) {
		return true
	}
	if procFDPath.MatchString(cleanReq) || (resolved != "" && procFDPath.MatchString(resolved)) {
		return !pctx.netFDGiveBack(op)
	}
	return false
}

// readRuleAllows reports whether the method's table row allows this read: a look
// op against the look globs (or an any-look row), a content op against the
// content globs.
func (pctx *pluginCtx) readRuleAllows(op readOp, resolved string, look, content []string, anyLook bool) bool {
	switch op.class() {
	case lookonly.ReadLook:
		return anyLook || pctx.matchesReadGlob(resolved, look)
	case lookonly.ReadContent:
		return pctx.matchesReadGlob(resolved, content)
	}
	return false
}

// matchesReadGlob reports whether resolved is covered by any of the table
// globs, matched the same way an fs.read allowlist entry is (so "~" and the
// glob forms behave as they do for the manifest). On macOS the real path the
// openat walk reaches is under /private (/private/etc, /private/var, ...); the
// table is written with the everyday names, so the firmlink alias is tried too.
func (pctx *pluginCtx) matchesReadGlob(resolved string, globs []string) bool {
	if resolved == "" {
		return false
	}
	candidates := []string{resolved}
	if alias := firmlinkAliasFor(runtime.GOOS, resolved); alias != "" {
		candidates = append(candidates, alias)
	}
	for _, g := range globs {
		for _, c := range candidates {
			if pctx.fsReadAllowedEntry(c, g) {
				return true
			}
		}
	}
	return false
}

// firmlinkAliasFor maps a resolved real path back to the everyday name it has
// through a macOS firmlink (/private/etc → /etc), so a table entry written with
// /etc matches the /private/etc path the walk reaches. Empty on other systems
// and for paths not under a firmlink. goos is a parameter so the mapping is
// testable off macOS.
func firmlinkAliasFor(goos, resolved string) string {
	if goos != "darwin" {
		return ""
	}
	for _, d := range []string{"/etc", "/var", "/tmp"} {
		if p := "/private" + d; resolved == p || strings.HasPrefix(resolved, p+"/") {
			return d + resolved[len(p):]
		}
	}
	return ""
}
