//go:build linux

package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/pkg/options"
)

// legacyAgentPID finds an agent of a release without the instance lock
// (up to v2.0.0-rc.1) that runs with the identity dir, for an upgrade by
// hand that starts the new binary beside the old one. It returns 0 when
// there is none, or when /proc does not say. Delete this file, its test
// and instance_legacy_other.go once no such agents are left.
func legacyAgentPID(dir string) int {
	want, err := os.Stat(dir) //nolint:gosec // G703: the operator's own data dir
	if err != nil {
		return 0
	}
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	for _, p := range procs {
		pid, err := strconv.Atoi(p.Name())
		if err == nil && pid != os.Getpid() && isLegacyAgent(filepath.Join("/proc", p.Name()), want) {
			return pid
		}
	}
	return 0
}

// isLegacyAgent reports whether the process at proc (/proc/<pid>) is an
// agent of this user that runs with the directory want and does not know
// the lock. What cannot be read counts as no.
func isLegacyAgent(proc string, want os.FileInfo) bool {
	exe, err := os.Readlink(filepath.Join(proc, "exe"))
	if err != nil || !strings.HasPrefix(filepath.Base(exe), "platypus-agent") {
		return false
	}
	// Written by the kernel with the process's own user, unlike the
	// owner of /proc/<pid>, which is root's for some processes.
	if uid, ok := procUID(proc); !ok || uid != strconv.Itoa(os.Geteuid()) {
		return false
	}
	dir, ok := procDataDir(proc)
	if !ok {
		return false
	}
	// As the process sees it: in a container the same path is another
	// directory.
	base := "root"
	if !filepath.IsAbs(dir) {
		base = "cwd"
	}
	got, err := os.Stat(filepath.Join(proc, base, dir))
	return err == nil && os.SameFile(got, want) && !knowsInstanceLock(proc)
}

// procUID is the effective uid of the process at proc.
func procUID(proc string) (string, bool) {
	status, err := os.ReadFile(filepath.Join(proc, "status"))
	if err != nil {
		return "", false
	}
	_, rest, _ := strings.Cut(string(status), "\nUid:")
	f := strings.Fields(rest)
	if len(f) < 2 {
		return "", false
	}
	return f[1], true
}

// procDataDir resolves the data dir of the agent at proc as the agent
// does: its --data-dir, else PLATYPUS_DATA_DIR, else the default in its
// HOME (agent.ResolveIdentityDir).
func procDataDir(proc string) (string, bool) {
	args, err := procStrings(proc, "cmdline")
	if err != nil {
		return "", false
	}
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, "--data-dir="); ok {
			return v, true
		}
		if a == "--data-dir" && i+1 < len(args) {
			return args[i+1], true
		}
	}
	environ, err := procStrings(proc, "environ")
	if err != nil {
		return "", false
	}
	env := map[string]string{}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if v := env[options.EnvDataDir]; v != "" {
		return v, true
	}
	home := env["HOME"]
	return filepath.Join(home, ".platypus", "agent"), home != ""
}

func procStrings(proc, name string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(proc, name))
	if err != nil {
		return nil, err
	}
	return strings.Split(string(bytes.TrimRight(b, "\x00")), "\x00"), nil
}

// knowsInstanceLock reports whether the process has the lock file open:
// it waits for the lock, or gave it up on purpose.
func knowsInstanceLock(proc string) bool {
	fds, err := os.ReadDir(filepath.Join(proc, "fd"))
	if err != nil {
		return true // gone, or not ours to judge
	}
	for _, fd := range fds {
		if target, err := os.Readlink(filepath.Join(proc, "fd", fd.Name())); err == nil && filepath.Base(target) == instanceLockFile {
			return true
		}
	}
	return false
}
