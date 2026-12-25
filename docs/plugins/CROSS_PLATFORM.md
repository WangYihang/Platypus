# Cross-platform plugin matrix

Which plugin answers an RPC on which operating system. The macOS
plugins have unit tests but no recorded run on a real host yet.

The Windows plugins ran on 2026-12-24 on Windows Server 2022 (Core,
evaluation) in QEMU without KVM, a machine that
[`scripts/windows-vm.sh`](../../scripts/windows-vm.sh) sets up. PowerShell
alone takes 11 seconds to start on that emulated CPU, so most collectors ran
with ten times their time limit; whether the limits suit a real Windows is
not known. Windows 10 and 11, ARM and real hardware are not tested.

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

The last three find little or nothing outside Linux. The server does not
install `sys-security` and `sys-config-audit` on Windows: the first has
`sys-security-windows` in its place, the page of the second is not offered.

The reconciler (`internal/api/plugin_sync.go:platformMatches`)
filters per-OS plugins against the agent's reported runtime.GOOS
on every reconnect. Operators add OS-specific ids to their
`baseline_plugin_ids`; the reconciler installs only the matching
ones per host.

## What each plugin does

The methods of each system plugin and what it reads, by function. What was
tested where, and the limits, are on the website's platform page
([its data](../design/website.md#the-platform-matrix)).

<!-- matrix: written by `pnpm docs:matrix` in website/, do not edit -->

|  | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Open a web terminal | **sys-process**: `exec`, `open`. | the same | the same |
| Run a command | **sys-process**: `exec`, `open`. | the same | the same |
| Browse and move files | **sys-files-read**: `list_dir`, `stat`, `hash_files`, `file_contents`, `newest_files`, `read`, `scan`, `archive`.<br>**sys-files-write**: `mkdir`, `chmod`, `delete`, `rename`, `write`. | the same | the same |
| Come back after a reboot | **sys-cron-reboot-linux**: `install_reboot`. | — | — |
| See system information | **sys-info**: `sys_info`. /proc, /sys and /etc. | the same | the same |
| See hardware and kernel health | **sys-hardware-linux**: `collect_hardware`. CPU, memory, PCI and USB devices, disks with their health and arrays, kernel modules and the state of the running kernel, from /proc, /sys and the output of smartctl. | — | — |
| Look at PostgreSQL, MySQL, MariaDB and Redis | **sys-databases-linux**, not installed by default: `report`. What psql, mysql and redis-cli print for the fixed queries of its manifest, and /proc. | — | — |
| Look at Nginx and Caddy | **sys-web-servers-linux**, not installed by default: `report`. The configuration and logs of Nginx and Caddy, and the output of their own check of it. | — | — |
| See processes | **sys-procs-linux**: `process_list`. /proc. | **sys-procs-darwin**: `process_list`. The output of ps. | **sys-procs-windows**: `process_list`. Win32_Process, through PowerShell. |
| See disk usage | **sys-disk-linux**: `list_filesystems`. The output of df. | **sys-disk-darwin**: `list_filesystems`. The output of df. | **sys-disk-windows**: `list_filesystems`. Get-PSDrive, through PowerShell. |
| See mounts and volumes | **sys-mounts-linux**: `list_mounts`. /proc/mounts and /etc/fstab. | **sys-mounts-darwin**: `list_mounts`. The output of mount. | **sys-mounts-windows**: `list_mounts`. Get-Volume, through PowerShell. |
| See open ports and connections | **sys-net-linux**: `list_listeners`, `list_connections`. /proc/net/tcp, tcp6, udp and udp6, and /proc/<pid> for the process behind a socket. Connections are TCP only. | **sys-net-darwin**: `list_listeners`, `list_connections`. The output of netstat. TCP only. | **sys-net-windows**: `list_listeners`, `list_connections`. Get-NetTCPConnection, through PowerShell. TCP only. |
| See local accounts | **sys-users-linux**: `list_users`. /etc/passwd, /etc/group and the sudoers files. | **sys-users-darwin**: `list_users`. dscl and the sudoers files. | **sys-users-windows**: `list_users`. Get-LocalUser and Get-LocalGroup, through PowerShell. |
| See packages and updates | **sys-pkg-linux**: `list_installed`, `list_upgradable`, `pending_updates`, `changed_files`, `config_checksums`. The package manager of the host, one of apt, dnf, yum, zypper, pacman or apk. It never refreshes the package lists. | **sys-pkg-darwin**: `list_installed`, `list_upgradable`. Homebrew. | **sys-pkg-windows**: `list_installed`, `list_upgradable`. Get-Package and winget, through PowerShell. |
| Read system logs | **sys-journald-linux**: `query`. The systemd journal, with journalctl. | **sys-log-darwin**: `query`. The unified log, with log show. | **sys-log-windows**: `query`. The event log, with Get-WinEvent. |
| See and control services | **sys-systemd-linux**: `list_units`, `show_unit`, `unit_action`, `collect_services`. systemctl, or rc-status on OpenRC. Says which services failed or keep restarting. Starts, stops, restarts, enables and disables units. | **sys-services-darwin**: `list_units`, `unit_action`. launchctl. Starts, stops, enables and disables jobs. | **sys-services-windows**: `list_units`, `unit_action`. Get-Service, through PowerShell. Starts, stops, restarts, pauses and resumes services. |
| See scheduled jobs | **sys-cron-linux**: `list_cron_jobs`. The crontab files of the system and of each user. | — | **sys-tasks-windows**: `list_tasks`. Get-ScheduledTask, through PowerShell. |
| See firewall rules | **sys-firewall-linux**: `list_firewall_rules`, `firewall_state`. nft, iptables-save, ufw or firewall-cmd, the first one there is. | **sys-firewall-darwin**: `list_firewall_rules`. The rules of pf, with pfctl. | **sys-firewall-windows**: `list_firewall_rules`. Get-NetFirewallRule, through PowerShell. |
| Scan for security problems | **sys-security**: `security_scan`, `list_security_checks`. /proc, /sys, /etc and the usual program directories. | the same | **sys-security**: `security_scan`, `list_security_checks`. /proc, /sys, /etc and the usual program directories.<br>**sys-security-windows**: `security_scan`, `list_security_checks`. Settings of Defender, the firewall, remote desktop, file sharing, accounts and BitLocker, from the registry and Windows itself. |
| Find secrets in configuration files | **sys-config-audit**: `config_audit`, `list_config_auditors`. Homes, /etc, /srv, /opt, /var/www and the directories of running programs. | the same | the same |
| Audit SSH settings and keys | **sys-ssh-audit-linux**: `collect_ssh_config`, `collect_ssh_keys`. The sshd configuration, host keys and authorized keys, and sshd -T. | — | — |
| Follow logins and sudo | **sys-logins-linux**: `collect_auth_events`. wtmp, btmp, utmp, the journal, and auth.log or secure. | — | — |
| See what starts by itself | **sys-autostart-linux**: `collect_autostart`. cron, at, systemd units, init scripts, /etc/ld.so.preload, shell startup files, desktop autostart and sudoers. | — | — |
| See who can read credential files | **sys-credential-files-linux**: `collect_credential_files`. owner and mode of the files that tools keep credentials in. No content. | — | — |
| See missing updates and trusted package sources | **sys-pkg-audit-linux**: `collect_package_audit`. The repositories and keys of apt, dnf, yum, zypper, pacman and apk, and how old their package lists are. | — | **sys-pkg-audit-windows**: `collect_package_audit`. The updates Windows found and did not install, when it last searched, and whether it waits for a restart. |
| See what can be reached and which certificates expire | **sys-net-security-linux**: `collect_network_security`. /proc, the resolver's files and certificates in the usual places of servers. It looks nothing up and connects to nothing. | — | — |
| Collect environment variables | **sys-env-linux**: `collect_env`, `collect_env_files`. /proc for each process, and the environment and shell startup files. | **sys-env-darwin**, not installed by default: `collect_env`, `collect_env_files`. The output of ps, launchd files and shell startup files. | **sys-env-windows**, not installed by default: `collect_env`, `collect_env_files`. The environment of the machine and of users who are logged in, and PowerShell profiles. |
| Collect command history | **sys-command-history-linux**: `collect_history`. The history files of shells, databases and language prompts in each home. | **sys-command-history-darwin**, not installed by default: `collect_history`. The history files of shells, databases and language prompts in each home. | **sys-command-history-windows**, not installed by default: `collect_history`. The PowerShell history (PSReadLine) of each user. |
| Find files with extra capabilities | **sys-file-caps-linux**: `list_file_caps`. getcap on the program directories. | — | — |
| See containers and their risks | **sys-containers-linux**: `collect_containers`. docker, podman, or crictl for containerd and CRI-O. | — | — |
| See developer tools and their versions | **sys-devtools-linux**: `collect_devtools`. package data and the directories of version managers. It starts no tool. | — | — |
| See Git repositories and their remotes | **sys-git-repos-linux**: `collect_git_repos`. HEAD, references and the configuration of repositories. It does not run git. | — | — |
| Prove control of a host | **sys-home-proof**: `write_proof`. Nothing. It writes a token to ~/.platypus/proof.json, so that you can check that a host is the one you think. | the same | the same |

<!-- /matrix -->

Rules of iptables-legacy are missing where `iptables-save` is the nftables
variant.

The environment, history, SSH audit, logins, autostart, containers, credential files, network security, updates, hardware, developer tools and Git repositories rows are the [host inventory](../host-inventory.md)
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

The call needs `rpc:invoke` and what the method's own operation needs
([permissions](../permissions.md#calling-a-plugin-by-id-and-method)).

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

### Checklist for a real host

The collectors of the environment and the command history were not tried on a
real Mac or Windows host yet. Their parsers are tested on files that zsh, bash,
fish and PowerShell wrote, and the plugins ran in the agent's runtime on Linux
with stand-ins for `ps` and PowerShell. What is left:

On a Mac, then on Windows, with an agent as root or SYSTEM:

1. Open *Environment* on the host's page and install the offered plugin; the
   same in *Command history*.
2. In a new terminal (zsh; PowerShell on Windows) run `echo één 日本語`, then
   type a command over several lines: `for i in 1 2; do`, `echo $i`, `done`,
   or `1..2 | % {`, `$_`, `}`. Close the terminal.
3. *Collect now* in *Command history*. Both commands are there once, letters
   intact, the second one as one entry, with the right user.
4. *Collect now* again. The number of entries has not grown.
5. The status names nothing under *Not collected* that the agent should be
   able to read.
6. Set a variable: `export CHECK_TOKEN="a b"` in `~/.zshrc`, or `setx
   CHECK_TOKEN "a b"`. *Collect now* in *Environment*: *Files* has it, with
   the right user.
7. macOS: start `CHECK_TOKEN=1 sleep 600` with a `sleep` that is not
   Apple's (Homebrew's `gsleep`), collect, and look for it under
   *Processes*. Note how many processes have variables and whether those of
   other users do. Windows: the agent is the one process, with its `Path`.
8. Set the project's inventory policy to `masked`: `CHECK_TOKEN` reads
   `[redacted]`.
9. Note how long *Collect now* takes in *Environment*, and any message in
   the notes above the table.
10. Remove the variable, and write down the system's version and the result.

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
