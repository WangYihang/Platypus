# Cross-platform plugin matrix

Which plugin answers an RPC on which operating system. The macOS and
Windows plugins have unit tests but no recorded run on a real host yet.

## Naming convention

OS-specific plugins use a `-<os>` suffix on the plugin id:

```
com.platypus.sys-procs-linux
com.platypus.sys-procs-darwin
com.platypus.sys-procs-windows
```

Plugins without `os_targets` are one .wasm for every system and keep
the unsuffixed id:

```
com.platypus.sys-files-read
com.platypus.sys-files-write
com.platypus.sys-process
com.platypus.sys-home-proof
com.platypus.sys-info          (reads Linux files only)
com.platypus.sys-security      (its checks read Linux paths)
com.platypus.sys-config-audit  (looks in Linux paths)
```

The last three install everywhere, but find little or nothing outside
Linux.

The reconciler (`internal/api/plugin_sync.go:platformMatches`)
filters per-OS plugins against the agent's reported runtime.GOOS
on every reconnect. Operators add OS-specific ids to their
`baseline_plugin_ids`; the reconciler installs only the matching
ones per host.

## RPC parity matrix

Each row is one operator-visible RPC. Cells show which plugin
provides it on each OS, and the underlying tool / file the
plugin reads from.

| RPC | Linux | macOS | Windows |
|---|---|---|---|
| **Process list** (`process_list`) | `sys-procs-linux` /proc | `sys-procs-darwin` `/bin/ps -axwwo` | `sys-procs-windows` Get-CimInstance Win32_Process |
| **Filesystem usage** (`list_filesystems`) | `sys-disk-linux` `df -B1 -T -P` | `sys-disk-darwin` `df -k -P` | `sys-disk-windows` Get-PSDrive |
| **Network listeners** (`list_listeners`) | `sys-net-linux` /proc/net/tcp, udp, with the process from /proc/<pid> | `sys-net-darwin` `netstat -anv -p tcp` | `sys-net-windows` Get-NetTCPConnection |
| **Network connections** (`list_connections`) | `sys-net-linux` /proc/net/tcp, with the process | `sys-net-darwin` `netstat -anv -p tcp` | `sys-net-windows` Get-NetTCPConnection |
| **Service list / control** (`list_units` / `unit_action`) | `sys-systemd-linux` `systemctl` | `sys-services-darwin` `/bin/launchctl` | `sys-services-windows` Get-Service / Start-Service / Stop-Service / Restart-Service / Suspend-Service / Resume-Service |
| **Package list** (`list_installed`) | `sys-pkg-linux` (apt/dnf/yum/zypper/pacman/apk auto-detect) | `sys-pkg-darwin` `brew list --versions` | `sys-pkg-windows` Get-Package |
| **Package upgrade list** (`list_upgradable`) | `sys-pkg-linux` (per-backend, from the lists the host has; also `pending_updates`) | `sys-pkg-darwin` `brew outdated --json=v2` | `sys-pkg-windows` `winget upgrade` (winget-only; missing → error="winget_not_installed") |
| **Firewall rules** (`list_firewall_rules`) | `sys-firewall-linux` `nft list ruleset`, `iptables-save`, else `ufw` or `firewall-cmd`. Rules of iptables-legacy are missing where `iptables-save` is the nftables variant | `sys-firewall-darwin` `pfctl` | `sys-firewall-windows` Get-NetFirewallRule |
| **Logs** (`query`) | `sys-journald-linux` `journalctl -o json` | `sys-log-darwin` `log show` | `sys-log-windows` Get-WinEvent |
| **Environment** (`collect_env` / `collect_env_files`) | `sys-env-linux` /proc, /etc/passwd, env/shell rc files | `sys-env-darwin` (in the server, not installed by default) | `sys-env-windows` (in the server, not installed by default) |
| **Command history** (`collect_history`) | `sys-command-history-linux` shell/REPL history files under /root, /home | `sys-command-history-darwin` (in the server, not installed by default) | `sys-command-history-windows` (in the server, not installed by default) |
| **SSH audit** (`collect_ssh_config` / `collect_ssh_keys`) | `sys-ssh-audit-linux` /etc/ssh, `~/.ssh`, `sshd -T` | — | — |
| **Logins** (`collect_auth_events`) | `sys-logins-linux` wtmp, btmp, utmp, `journalctl`, auth.log/secure | — | — |
| **Autostart** (`collect_autostart`) | `sys-autostart-linux` cron, at, systemd, init, shell, SSH, desktop and sudoers files | — | — |
| **Containers** (`collect_containers`) | `sys-containers-linux` `docker`, `podman`, `crictl` | — | — |
| **Credential files** (`collect_credential_files`) | `sys-credential-files-linux` owner and mode of known files | — | — |
| **Network security** (`collect_network_security`) | `sys-net-security-linux` /proc/net, resolver files, certificates; `sys-firewall-linux` `firewall_state` | — | — |
| **Home proof** (`write_proof`) | `sys-home-proof` writes `~/.platypus/proof.json` for the agent user | same | same |

The environment, history, SSH audit, logins, autostart, containers, credential files and network security rows are the [host inventory](../host-inventory.md)
collectors; their paging pattern is described in [COLLECTORS.md](COLLECTORS.md).

## Bulk RPC interaction

The bulk-RPC endpoints (Sprint 1's K-phase) don't auto-route by
OS. An operator running

```
POST /api/v1/projects/:pid/agents/bulk/exec
{"agent_ids": ["..."], "command": "systemctl", "args": ["status"]}
```

against a fleet that mixes Linux + macOS will see the darwin
agents return per-row `exit_code != 0` with "command not found"
in stderr. The bulk endpoint reports these as per-row failures
correctly; the operator UI surfaces them. Its limits (500 agents, the
timeout, 16 KiB of output per stream) are in [hosts](../hosts.md#run-a-command).

For OS-aware fleet operations, prefer the typed
`/bulk/plugin_call` endpoint with the per-OS plugin id:

```
POST /api/v1/projects/:pid/agents/bulk/plugin_call
{
  "agent_ids": ["...windows-host..."],
  "plugin_id": "com.platypus.sys-services-windows",
  "method": "list_units",
  "payload": {}
}
```

A future operator UI may auto-pick the per-OS plugin from a
unified "list services on all hosts" button by partitioning the
agent_ids by their host.OS column.

## Test coverage caveat

CI mostly runs Linux. Per-OS integration tests skip on the
wrong runtime.GOOS (existing pattern in
`sys_systemd_linux_integration_test.go`). The Rust parser
unit tests run on the host build target and cover the bulk of
the format-handling logic; coverage of the actual subprocess
round-trip on darwin / windows depends on operators running
`go test ./internal/agent/plugin/` on those platforms or a
future GitHub Actions matrix.

The `Manifest` integration tests work everywhere (they only
read the staged plugin.yaml + .wasm and verify parsing) — so
each per-OS plugin still has a guaranteed-Linux-CI safety net.

## Adding a new cross-platform plugin

1. Pick whether the plugin is OS-specific or multi-platform.
   Multi-platform is preferred when `host_uname` branching
   keeps the source readable; OS-specific is preferred when
   the implementations diverge sharply (different tool,
   different output format).
2. For OS-specific:
   - Use `-<os>` suffix on the plugin id.
   - Set `runtime.os_targets: [<os>]` in plugin.yaml.
   - Manifest's `capabilities.exec.commands` may include
     windows-style backslash paths; the validator's
     `isAbsCrossPlatform` accepts them on any host (M1b).
3. Mirror `sys-pkg-linux` for any multi-backend dispatch
   pattern (probe via `command -v`, dispatch into per-backend
   parser, surface the detected backend in every response).
4. Mirror `sys-services-windows`'s injection-safe script
   builder pattern when constructing PowerShell strings:
   validate the user-supplied name against a closed allowlist
   of safe characters before string interpolation.

See `docs/plugins/AUTHORS.md` for the broader plugin-authoring
guide. M5a (`sys-pkg-linux/src/lib.rs`) is the exemplar for
multi-backend dispatch; M4a (`sys-services-darwin/src/lib.rs`)
is the exemplar for `host_exec` shell-out + tab-delimited
column parser; M3a (`sys-net-linux/src/lib.rs`) is the
exemplar for `host_fs_read` + structured-text parsing.
