package lookonly

import (
	"strings"
	"testing"
)

// Windows readers are on the method allowlist, but look-only enforcement for
// Windows is not built yet: there are no command-table rows for them, so any
// command a Windows reader runs is refused, and the readers read nothing (they
// have no read-path rows either). These guards keep that fail-closed state
// honest — a Windows reader must not gain the ability to run a command under
// look-only without an audited command-table row and a deliberate update here.

func TestWindowsReadersHaveNoCommandRowsYet(t *testing.T) {
	for id, methods := range allowedPluginMethods {
		if !strings.HasSuffix(id, "-windows") {
			continue
		}
		for method := range methods {
			if CommandGated(id, method) {
				t.Errorf("%s %s has a command-table row: a Windows reader gained the ability to "+
					"run a command under look-only. Audit its program and arguments against the "+
					"look-only rules, add the matcher tests, then update this guard deliberately.",
					id, method)
			}
		}
	}
}

// With no command-table row, a Windows reader's command is refused on a
// look-only host — the reader is allowed to answer but can run nothing.
func TestWindowsReaderCommandIsRefused(t *testing.T) {
	// A representative Windows reader and a plausible command it might build.
	const id, method = "com.platypus.sys-procs-windows", "process_list"
	if _, ok := allowedPluginMethods[id][method]; !ok {
		t.Skipf("%s %s is no longer on the allowlist; update this guard", id, method)
	}
	reason := CheckExecCommand(id, method, `C:\Windows\System32\tasklist.exe`, []string{"/fo", "csv"})
	if reason == "" {
		t.Fatalf("%s %s with no command-table row must be refused on a look-only host", id, method)
	}
	if !strings.Contains(reason, "may run no command") {
		t.Errorf("the refusal should say the reader may run no command: %q", reason)
	}
}
