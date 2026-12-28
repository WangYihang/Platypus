package cli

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
	pluginbundle.CapFSWrite:   "  fs.write:\n    paths:\n      - /tmp/scratch",
	pluginbundle.CapNetHTTP:   "  net.http:\n    hosts:\n      - example.com",
	pluginbundle.CapProcess:   "  process:\n    commands:\n      - /bin/sh",
	pluginbundle.CapNetDial:   "  net.dial:\n    targets:\n      - 127.0.0.1:8080",
	pluginbundle.CapNetListen: "  net.listen:\n    binds:\n      - 127.0.0.1:1080",
}

// capHints shows for each family how a host function is declared and called.
// CapLog has none, as the scaffold logs already.
var capHints = map[pluginbundle.CapabilityID]string{
	pluginbundle.CapLog:       "",
	pluginbundle.CapKV:        hint("host_kv_put", `"counter".into(), "1".into()`, "host_kv_get(key) reads it"),
	pluginbundle.CapSysInfo:   hint("host_uname", "", "os, arch"),
	pluginbundle.CapExec:      hint("host_exec", `r#"{"command": "/usr/bin/echo", "args": ["hello"], "timeout_ms": 5000}"#.into()`, "exit_code, stdout, stderr"),
	pluginbundle.CapCommands:  hint("host_command", `"hello".into()`, "the name of a command in plugin.yaml; answers like host_exec"),
	pluginbundle.CapFSRead:    hint("host_fs_read", `"/etc/hostname".into()`, "the text of the file"),
	pluginbundle.CapFSWrite:   hint("host_fs_write", `r#"{"path": "/tmp/scratch/x", "data": "hi"}"#.into()`, "text only; host_fs_write_range takes any bytes"),
	pluginbundle.CapNetHTTP:   "// host_http does not work yet: it always answers capability_denied.",
	pluginbundle.CapProcess:   hint("host_process_spawn", `r#"{"command": "/bin/sh", "args": ["-c", "echo hi"]}"#.into()`, "handle, for host_process_relay and host_process_kill"),
	pluginbundle.CapNetDial:   hint("host_net_dial", `r#"{"target": "127.0.0.1:8080"}"#.into()`, "handle, for host_net_relay and host_net_close"),
	pluginbundle.CapNetListen: hint("host_net_listen", `r#"{"bind": "127.0.0.1:1080"}"#.into()`, "handle, for host_net_accept and host_net_close"),
}

// hint is a commented-out declaration and call of a host function. Those with
// arguments take texts, and all of them answer with one.
func hint(name, args, about string) string {
	var params []string
	if args != "" {
		params = []string{"input: String"}
	}
	if name == "host_kv_put" {
		params = []string{"key: String", "value: String"}
	}
	return fmt.Sprintf(`// #[host_fn("platypus")]
// extern "ExtismHost" {
//     fn %s(%s) -> String;
// }
// let answer = unsafe { %[1]s(%[3]s)? }; // %[4]s`, name, strings.Join(params, ", "), args, about)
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
