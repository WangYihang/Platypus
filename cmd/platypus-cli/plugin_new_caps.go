package main

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Four registries by CapabilityID render the capabilities. init() at the end
// of this file panics when one of them lacks an entry of
// pluginbundle.AllCapabilityIDs, so a new capability cannot be forgotten here.

// capYAMLEntries renders the YAML fragment for one family inside
// the manifest's `capabilities:` block. CapLog is the empty string
// because log is implicit (every plugin gets it without a
// manifest entry); the renderer drops empty entries before
// joining.
var capYAMLEntries = map[pluginbundle.CapabilityID]string{
	pluginbundle.CapLog:       "",
	pluginbundle.CapKV:        "  kv: true",
	pluginbundle.CapSysInfo:   "  sysinfo: true",
	pluginbundle.CapExec:      "  exec:\n    commands:\n      - /usr/bin/echo",
	pluginbundle.CapCommands:  "  commands:\n    - name: hello\n      program: [/usr/bin/echo]\n      args: [hello]\n      timeout_seconds: 5\n      max_output_kb: 64",
	pluginbundle.CapFSRead:    "  fs.read:\n    paths:\n      - /etc",
	pluginbundle.CapFSWrite:   "  fs.write:\n    paths:\n      - /tmp/{{.ID}}-scratch",
	pluginbundle.CapNetHTTP:   "  net.http:\n    hosts:\n      - example.com",
	pluginbundle.CapProcess:   "  process:\n    commands:\n      - /bin/sh",
	pluginbundle.CapNetDial:   "  net.dial:\n    targets:\n      - 127.0.0.1:8080",
	pluginbundle.CapNetListen: "  net.listen:\n    binds:\n      - 127.0.0.1:1080",
}

// capHints is the per-family commented-out example snippet the
// Rust scaffold drops into lib.rs so authors have a one-line lift
// from "I picked fs.read" to "here's how to call it". CapLog has
// no hint — the scaffold's main RPC already calls info!() so log
// is exercised by default.
var capHints = map[pluginbundle.CapabilityID]string{
	pluginbundle.CapLog:       "",
	pluginbundle.CapKV:        "// kv: var::set(\"counter\", 1)?;  let v: Option<i64> = var::get(\"counter\")?;",
	pluginbundle.CapSysInfo:   "// sysinfo: let info = host::get_sys_info()?;  // os, arch fields",
	pluginbundle.CapExec:      "// exec: let out = host::exec(\"/usr/bin/echo\", &[\"hello\"])?;",
	pluginbundle.CapCommands:  "// commands: let out = host::command(\"hello\")?;  // the whole command line is in plugin.yaml",
	pluginbundle.CapFSRead:    "// fs.read: let bytes = host::fs_read(\"/etc/hostname\")?;",
	pluginbundle.CapFSWrite:   "// fs.write: host::fs_write(\"/tmp/scratch/x\", b\"hi\")?;",
	pluginbundle.CapNetHTTP:   "// net.http: let req = HttpRequest::new(\"https://example.com/\");\n// let resp = http::request::<()>(&req, None)?;",
	pluginbundle.CapProcess:   "// process: let pid = host::process_spawn(\"/bin/sh\", &[\"-c\", \"echo hi\"])?;",
	pluginbundle.CapNetDial:   "// net.dial: let conn = host::net_dial(\"127.0.0.1:8080\")?;",
	pluginbundle.CapNetListen: "// net.listen: let lst = host::net_listen(\"127.0.0.1:1080\")?;",
}

// capDescriptions has the same texts as
// desktop/frontend/src/i18n/locales/en-US/plugins.json, which the install
// dialog shows. Change both; init below only finds a family without a text.
var capDescriptions = map[pluginbundle.CapabilityID]string{
	pluginbundle.CapLog:       "structured log output to the agent's per-plugin ring buffer",
	pluginbundle.CapKV:        "namespaced key-value store (the plugin's own scope only)",
	pluginbundle.CapSysInfo:   "read-only host snapshot (os/arch/hostname)",
	pluginbundle.CapExec:      "execute commands from a host-side allowlist",
	pluginbundle.CapCommands:  "run the command lines of the manifest, exactly as they are listed",
	pluginbundle.CapFSRead:    "read files from a host-side path allowlist",
	pluginbundle.CapFSWrite:   "write files inside a host-side path allowlist",
	pluginbundle.CapNetHTTP:   "make outbound HTTP requests to a host-side allowlist",
	pluginbundle.CapProcess:   "spawn an interactive PTY process (operator approval required)",
	pluginbundle.CapNetDial:   "open outbound TCP connections to a host-side target allowlist",
	pluginbundle.CapNetListen: "bind a TCP listener at a host-side bind allowlist",
}

// init panics when a capability of pluginbundle.AllCapabilityIDs has no entry
// in one of the tables, so that a new one is not forgotten.
func init() {
	registries := []struct {
		name string
		m    map[pluginbundle.CapabilityID]string
	}{
		{"capYAMLEntries", capYAMLEntries},
		{"capHints", capHints},
		{"capDescriptions", capDescriptions},
	}
	var missing []string
	for _, r := range registries {
		for _, c := range pluginbundle.AllCapabilityIDs {
			if _, ok := r.m[c]; !ok {
				missing = append(missing, fmt.Sprintf("%s missing %q", r.name, c))
			}
		}
	}
	if len(missing) > 0 {
		panic("plugin_new_caps: capability registries out of sync with pluginbundle.AllCapabilityIDs:\n  " +
			strings.Join(missing, "\n  "))
	}
}

// renderCapabilitiesYAML returns the body of the `capabilities:` block, empty
// for no families; the template then leaves the block out.
func renderCapabilitiesYAML(families []pluginbundle.CapabilityID) string {
	var parts []string
	for _, f := range families {
		entry := capYAMLEntries[f]
		if entry != "" {
			parts = append(parts, entry)
		}
	}
	return strings.Join(parts, "\n")
}

// renderCapHints joins the per-family hint snippets, prefixed
// with the family name as a comment so the author can scan to the
// one they're implementing.
func renderCapHints(families []pluginbundle.CapabilityID) string {
	var parts []string
	for _, f := range families {
		snippet := capHints[f]
		if snippet == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("// --- %s ---\n%s", f, snippet))
	}
	return strings.Join(parts, "\n\n")
}

// renderCapabilityList renders the README's bulleted capability
// list. log is annotated as "(implicit)" when present so the
// operator-facing description matches what they'll actually see
// in the install dialog.
func renderCapabilityList(families []pluginbundle.CapabilityID) string {
	if len(families) == 0 {
		return "- (none — only the implicit `log` capability)"
	}
	var parts []string
	for _, f := range families {
		descr := capDescriptions[f]
		if f == pluginbundle.CapLog {
			parts = append(parts, fmt.Sprintf("- `%s` — %s (implicit, every plugin)", f, descr))
		} else {
			parts = append(parts, fmt.Sprintf("- `%s` — %s", f, descr))
		}
	}
	return strings.Join(parts, "\n")
}
