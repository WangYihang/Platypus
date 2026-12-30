# A host that can only be looked at (#710)

**Status: proposed.** Nothing is built. The pictures are of the real web UI with made-up data and a throwaway change.

**In short.** Whoever runs a host can set it to *look only*, on the host itself. The agent then answers what looks, and refuses all that runs,
writes, connects or installs. The server cannot change that, so whoever takes over the server cannot run anything there either.
It is one switch, off by default. Nothing changes for hosts that do not set it.

## What a person sees

| Picture | Shows |
|---|---|
| Host: [wide](look-only/1-host-1440.webp), [narrow](look-only/1-host-390.webp) | The mark *仅查看*, a sentence, and no button for a terminal. The views that would be refused are not in the menu |
| Refused view: [wide](look-only/2-refused-1440.webp), [narrow](look-only/2-refused-390.webp) | An old link to such a view: why, and the command that lifts it on the host |
| Many hosts: [wide](look-only/3-bulk-1440.webp), [narrow](look-only/3-bulk-390.webp) | They cannot be ticked, and are counted. The list of hosts behind has the mark too |
| Installing: [wide](look-only/4-install-1440.webp), [narrow](look-only/4-install-390.webp) | A switch above the install command, which puts the option into it |

The rest follows the same rule: do not offer it, and say why where one would look for it.

| Place | What it does |
|---|---|
| Scripts, by hand and on a schedule | Leave such hosts out, and count them beside those with another system |
| Repair of a vulnerability, installing updates | The host is in the list, cannot be ticked: *仅允许查看，请在主机上安装更新* |
| Alerts and findings | Work as before. What they offer to do on the host is not offered; a text that says what to do stays |
| Search in logs, logs of a container, SSH keys on many hosts | Not available, as the server runs a command for them today. The page *Logs* of the host works |
| API, command line, AI clients | The error `host_look_only`. The server does not ask the agent first. If it asks all the same, the agent refuses with the same reason |

## Every request to the agent

From the code: `dispatchStream` in `internal/agent/serve_link.go`, and what stands behind it.
A request that is not in the list of allowed ones is refused, also one that a later version adds.
**?** marks what the owner decides; the word is my recommendation.

| Request | | Why |
|---|---|---|
| `PROCESS_OPEN`: terminal, container terminal, container logs | refused | Runs anything |
| `RPC` `exec`: command, script, package updates, container actions | refused | Runs anything |
| `SSH` | refused | Terminal, commands and files |
| `AS_USER` | refused | Only wraps the three above and files. Another user is no smaller danger here |
| `FILE_WRITE`, `FILE_UPLOAD`; `RPC` `delete`, `rename`, `mkdir`, `chmod` | refused | Writes |
| `FILE_READ`, `FILE_SCAN`, `FILE_ARCHIVE`: contents of files | refused **?** | The agent is root. SSH keys, passwords and its own key are files, and lead to other hosts |
| `RPC` `list_dir`, `stat`; `DISK_SPACE` | allowed **?** | Names, sizes and owners |
| `TCP_CONNECT`: ports, VPN, remote desktop | refused | Reaches services that trust the host. A desktop is a terminal |
| `RPC` `connect_check` | refused | The host would try any address for the server |
| `RELAY_HOSTS` | refused | Opens a port. As with `--no-relay`; the host may still connect through others |
| `DIRECT` | refused | Only for copying files |
| `DROP_PLACE` | refused | Only for a terminal or a desktop |
| `PLUGIN_STREAM` | refused | No plugin on the list has one |
| `RPC` `sys_info`, `process_list`, `security_scan`, `list_security_checks`, `list_config_auditors` | allowed | What looking is for. Command lines of processes are in it |
| `RPC` `config_audit` | refused | Its `match` field returns the first and last four characters of every secret it finds |
| `RPC` `neighbours` | allowed | Reads a table of the kernel, sends nothing |
| `RPC` `plugin_call` | by the list below | |
| `PLUGIN_MGMT` install | only the plugins of the list below | Without them there is nothing to see |
| `PLUGIN_MGMT` list, get logs | allowed | |
| `PLUGIN_MGMT` uninstall, enable, configure | refused | Not needed. Settings could change what a plugin does |
| `AGENT_UPGRADE` | allowed **?** | See [upgrades](#upgrades) |
| `AGENT_END`: stop, remove | refused **?** | Removing would lift the option. The host is archived in the web UI, and the agent removed on the host |
| `LINK_DRAIN`, `LINK_ARRIVALS`, `SERVER_ADDRESSES` | allowed | About the connection only. The key of the server stays pinned |
| Answers of the server to `HOST_METRICS`, `LOG_FORWARD`, `CERT_RENEW` | allowed | An interval of at least 10 s, a level, a certificate for the key that the agent has |

### The plugins

A list **in the agent**: plugin, method, lowest version. All others are refused, with whatever permissions they were installed.

| | Methods |
|---|---|
| Allowed | Of the plugins of Platypus: `sys_info`, processes, services (lists only), packages, disks, mounts (not Linux: see below), users, network, firewall, containers, hardware, scheduled tasks, logins, autostart, databases, web servers, SSH and security audits, credential files (where, not what), development tools, repositories |
| Allowed **?** | Logs of the system (`journald`, `log-darwin`, `log-windows`): they often hold more than one expects, but are the first thing one looks at. Their `message` is the verbatim log body, so it can carry whatever an application logged |
| Refused **?** | Environment variables and command history: the agent sends them as they are, and only the server masks them |
| Refused | `config_audit` (`sys-config-audit`): its `match` field returns fragments of the secrets it finds. `list_config_auditors` stays |
| Refused | `list_mounts` on Linux (`sys-mounts-linux`): its fstab options are returned verbatim, and a CIFS/SMB line carries `password=` there. darwin and windows have no fstab, so they stay |
| Refused | `sys-process`, `sys-files-write`, `unit_action`, `show_unit`, `write_proof`, `install_reboot`, `file_contents` of `sys-files-read`. *File integrity* is therefore not collected at all, and its page is not offered |
| Refused | Every plugin of somebody else, and every plugin of one's own |

Ways around it, and what stops them:

| Way | Stop |
|---|---|
| A plugin of one's own that runs commands | Only the key of Platypus that is built into the agent counts. A new publisher is not accepted, nor one accepted earlier |
| An old, signed version of a plugin with a hole | Never older than the installed one, nor than the lowest version on the list |
| A plugin on the list that can do more than it should | A second barrier where plugins call the agent (`host_funcs.go`): no writing, no processes, no connections. Starting a program (`host_exec`/`host_command`) is checked against a per-(plugin, method) command table (`internal/agent/lookonly/command_table*.go`): the program (absolute path) and the arguments must match an entry for the plugin and the method in flight, or the command is refused. The child's environment and working directory are the agent's, not the plugin's |
| A value in a request that ends up in a command | The command table above is where a parameter that reaches a command is checked, not only the request gate. An entry gives the exact arguments, with a constrained pattern only where a value must vary (a unit glob that cannot begin with `-`, a 64-hex container id, a journald `--since` of the forms the UI sends). The patterns follow what the web UI and the server's inventory collector actually send, so real traffic passes and the rest is refused. Alongside it, the answer audit: each method on the list was read to confirm its answer carries no file contents, environment values or secrets whatever its parameters, and the methods whose answer could were refused |
| A reader with a wide `fs.read` that reads more than its one job needs | A per-(plugin, method) readable-path table in the agent (`internal/agent/lookonly/read_paths*.go`), independent of the plugin's manifest, bounds the file host functions under look-only: a fixed list of paths split by what the function does — looking (`listdir`, `stat`, `readlink`) versus content (`read`, `readRange`). A method with no row reads nothing; a method reads only its listed paths, resolved through symlinks first (`look_only_read.go`). The lists are a subset of each reader's manifest, so a wider manifest grants no more. The sensitive parts of `/proc` (`environ`, `mem`, `cwd`, `root`, memory maps) are never readable, whatever the table says. `/proc/<pid>/fd` is refused too, with one narrow give-back: `sys-net` `list_listeners` and `list_connections` may list it and `readlink` an entry — and `readlink` answers only when the entry names a socket — so which process holds a port is answered again, without disclosing the paths of a process's open files. Credential files are looked at but their contents are not read; SSH private keys are seen but not read |
| An old plugin whose commands differ from the audited ones | Each listed plugin has a version floor (`version_floor.go`); a call to, or install of, a plugin below it is refused on a look-only host, naming the version. The table was audited against the floor version |
| Plugins installed before | The same list applies to calls. They stay on the disk and are not started |

The command table is filled in one operating system at a time. Linux and macOS readers are in it. The Windows readers run a PowerShell script as their command, and that script is the whole command line: until each one is pinned in the table the way the others are, a Windows look-only host refuses the readers that run PowerShell (it still refuses nothing less than before). `sys-log-windows` `query`, whose script is built from the request, is refused for now for the same reason.

### Upgrades

The agent takes only a version that is signed with the key built into it and is newer than its own. A server that was taken over can choose when,
not what. Without upgrades a hole in the agent would stay open on just the hosts that need care. So: allowed.
Every later version has to keep the option; a test upgrades a host that has it.

Who builds the agent with a key of their own trusts whoever holds that key.

## Where it is kept

A file `look-only` in the data directory of the agent, which only root (on Windows: administrators and SYSTEM) can write.
**No request of the server writes there while it is set**, because none writes at all. If the file is there but cannot be read, it counts as set.

| | Linux, macOS | Windows |
|---|---|---|
| When installing | The switch in the web UI puts `PLATYPUS_LOOK_ONLY=1` into the command | `$env:PLATYPUS_LOOK_ONLY = '1'` |
| In an image or container | `PLATYPUS_LOOK_ONLY=1` in the environment is the switch there, or `platypus-agent look-only on` before the first start | The same |
| Later | `sudo -H sh -c '~root/.platypus/agent/bin/platypus-agent look-only on'`, or without `sudo` as the user who runs the agent | `& "$env:ProgramFiles\Platypus\platypus-agent.exe" look-only on; Restart-Service platypus-agent`, *as administrator* |
| Lifting it | The same with `off` | The same with `off` |
| Asking | The same without `on` says which it is, and since when | The same |

- The install command puts the agent in the home of its user, not in the `PATH`, so the pages show the whole path. Without `--data-dir` the command means the agent of its user, or else that of root or the Windows service.
- `on` takes effect at once: `platypus-agent look-only on` restarts the agent in place, and a running agent that was started normal also notices the mark within a few seconds and enters the mode itself (for a foreground agent, where there is no service to restart it). Either way open terminals, commands and forwarded ports end. `off` lifts the mark and restarts the agent; it is the only way out, and it still needs that restart.
- The install switch (`PLATYPUS_LOOK_ONLY`) writes the mark on the first start, and the mark **records that the variable set it**. The record is re-derived at every start: still set while the variable is present, cleared once it is gone. No installer (the shell script, the Windows installer, the offline package) leaves the variable in the service — the persisted `/etc/cron.d` entry and any service unit carry no such variable — so a restart goes by the mark, not the variable, and `off` sticks once the variable is removed. A container or image is the exception: there the variable in the environment *is* the switch, since the container's environment is its configuration. The variable of an install command is gone with that command, so its mark does not name it, and `off` works there at once.
- Because the variable would otherwise re-write the mark at every start, `look-only off` refuses, changes nothing and exits with a code of its own while the mark records that the variable set the mode (or `PLATYPUS_LOOK_ONLY` is set in `off`'s own environment), and says to remove the variable from the service unit or launch command and restart first. `off` is a separate process from the service-launched agent, so the mark — not the live environment, which a re-exec may no longer show — is what carries the fact across.
- It is kept through restarts, upgrades and a new install command. An install command without the option does not lift it.
- **After a restart of a Linux host** the agent comes back through an entry in `/etc/cron.d`, which a plugin writes on request of the server today.
  With the option the agent writes it itself, each time it starts.
- Where the agent has a data directory of its own (`--data-dir`), the command takes the same option.
- There is no command line option as `--no-forwarding` is one: it would have to be repeated wherever the agent starts, and be forgotten once.
- The agent says at each connection that it is look only. The server shows it, and writes a change into the activity log.

An older server does not know the mark. The agent refuses all the same, and the page shows the reason as an error.
On an older agent the command does not exist, so nobody believes it is set.

## What it does not protect from

Goes into the guide, as plainly as here:

- **Looking shows a lot**: software with its holes, users, open ports, command lines, logs. That helps an attack from elsewhere. System logs stay allowed because they are the first thing one looks at, but their body is whatever an application wrote, which can include a password or a token. The command lines of processes, scheduled tasks and containers are shown word for word, with any password given as an argument. The guide and the page where look-only is turned on say both.
- **A malicious version signed with our key**, of the agent or a plugin. The host trusts the maintainers, not the server.
- **What was there before.** Who controlled the server before could have left something. Set it when installing.
- **The install command itself** comes from the server. Who has taken it over gives out one without the option, or another program.
  Check with `platypus-agent look-only` on the host, or put the agent there by other means first.
- Other ways to the host: SSH, a host beside it, root on the host itself.
- Wrong or missing answers in the web UI. A server that was taken over can show anything.
- Load: the server can ask often. The limits of today stay.

## One switch, no step in between

A middle step would be a list on the host of commands that the server may run. It needs an editor or a file format, checks for parameters, and
pages for "may run some". People would put `systemctl restart *` on it and believe they are safe.
[Fixed commands](fixed-commands.md) of plugins exist already, for hosts without this option.
If somebody asks, the list of methods in the agent is the place where a step could be added. Not now.

`--no-forwarding`, `--no-relay` and `--no-direct` stay as they are. Look only includes all three.

## Tests

- For **each** row of the tables: the request goes to a real agent with the option, and is refused or answered. The test takes the kinds of
  requests and the methods of the plugins from the code and fails for one that nobody has put into the table.
- The refusal comes from the agent: the test speaks to it as a server that does not know the option.
- Upgrade, install command, restart of the host and restart of the service keep it, on Linux and Windows.
- The pages: nothing is offered that is refused, at 1440 and 390, in both languages.

## Size

| Part | Days |
|---|---|
| Agent: option, command, list, second barrier, entry for the restart | 3 |
| Reading the parameters of about 45 methods, with tests | 2 |
| Server: mark, errors, leaving hosts out | 2 |
| Web UI in both languages | 2 |
| Tests on Linux, Windows and macOS; guide | 2 |

## Questions for the owner

| | Recommendation |
|---|---|
| 1. Contents of files | Refuse. Names and sizes stay |
| 2. Environment variables and command history | Refuse |
| 3. Logs of the system | Allow |
| 4. Upgrades of the agent | Allow, signed and newer only |
| 5. Stop and remove from the web UI | Refuse |
| 6. A middle step | No |
