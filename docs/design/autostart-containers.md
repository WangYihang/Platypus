# Autostart (#443) and containers (#446)

Two Linux collectors, each with its server side and a host view, built
like the SSH audit (#444): a wasm plugin that pages bounded JSON, an
inventory kind on the server, rules in Go, findings that also show in the
Security results.

Status: draft. The decisions in the last section are open; capabilities
are not fixed until they are taken.

## What both have in common

- **No command is run.** `exec` limits the command, not its arguments, so
  `docker`, `podman`, `crictl` or `systemctl` would be root on the host.
  Both read files only, which also works while a daemon is down.
- **Kinds** `autostart` and `containers`: collected on connect, on the
  schedule (24 h by default) and on demand; each has a policy switch.
- **Pages** of at most 400 KB with a cursor that names the item, not its
  position. An item that is too large, malformed or unreadable becomes a
  warning with its path and reason and does not stop the rest. A file of
  size 0 is not opened (it may be a FIFO).
- **Storage**: one snapshot per host for the head (coverage, warnings),
  one row per item so lists page, filter and search in SQL. The latest
  collection replaces the host's rows. Findings of both kinds go into one
  table, `host_inventory_findings`.
- **Commands** are stored as found and masked on reading: hidden without
  `inventory:secrets`, and a `masked` policy masks the secrets in them for
  everyone. This is what the SSH audit does with `ForceCommand`.
- Permissions `inventory:read` and `inventory:refresh`; REST and MCP are
  adapters of the same operations.

## Autostart: `com.platypus.sys-autostart-linux`

### Sources

| Kind | Read from | Trigger |
|---|---|---|
| `cron` | `/etc/crontab`, `/etc/cron.d`, spool files of each user, `/etc/cron.{hourly,daily,weekly,monthly}`, `/etc/anacrontab` | schedule, or boot for `@reboot` |
| `at` | `/var/spool/cron/atjobs`, `/var/spool/at` | once, at the time in the file name |
| `systemd` | unit files and drop-ins of services, timers, sockets and paths, system and user, generated ones too | boot, login, schedule, event |
| `init` | `/etc/rc.local`, `/etc/rc.d/rc.local`, `/etc/init.d` with the links in `rc?.d` | boot |
| `shell` | `/etc/profile`, `/etc/profile.d`, bash and zsh files in `/etc`, the startup files in each home | login or shell start |
| `ssh` | `/etc/ssh/sshrc`, `~/.ssh/rc` | SSH login |
| `desktop` | `/etc/xdg/autostart`, `~/.config/autostart` | desktop login |
| `sudo` | `/etc/sudoers`, `/etc/sudoers.d` and other included files in scope | not started; what sudo allows |

A systemd unit is listed when something starts it (a `.wants`,
`.requires` or `.upholds` link, or an enabled timer, socket or path), or
when it is not from a package directory. Units installed by packages that
nothing starts are only counted. Drop-ins are applied, so the command
shown is the one systemd runs. Masked units are counted.

Not covered: PAM, udev rules, kernel modules, `ld.so.preload`, package
manager and network hooks, git hooks. The view says so.

### Item

`kind`, `scope` (system or user), `user`, `path`, `line`, `name`,
`trigger`, `schedule`, `commands` (each with the directive it comes from),
`enabled`, `mtime_unix`, `mode`, `uid`, `gid`, `drop_ins`, `flags`.

### Hidden, and why

- **Startup files and scripts** (`shell`, `init`, `ssh`): only path, owner,
  mode, time, size, and the numbers of flagged lines with the reason. No
  text: these files hold tokens and passwords.
- **at jobs**: the environment saved with the job is dropped; the commands
  are returned.
- **sudoers**: rules (who, hosts, run as, tags, commands). `Defaults` by
  name; a value only for a few settings that cannot hold a secret.
- **Units**: `Exec*`, `User` and the start conditions only, never
  `Environment`. **desktop**: `Exec`, `Name` and the switches.
- Lines that do not parse are reported by number, never by content.

### Rules (`autostart.<rule>`)

The collector flags text it sees; the server judges.

| Severity | Rules |
|---|---|
| critical | `reverse_shell` (`/dev/tcp`, `nc -e` and the like) |
| high | `writable_by_others`, `download_and_run`, `encoded_command`, `runs_from_temp`, `preload` (`LD_PRELOAD` set), `sudo_all_without_password`, `sudo_everyone` |
| medium | `writable_by_others` when only a group may write, `root_runs_from_home`, `hidden_path`, `sudo_no_authentication` (`!authenticate`) |
| low | `sudo_command_without_password`, `sudo_negated_command` (`ALL, !/bin/sh`) |

The job in `/etc/cron.d/platypus-agent` downloads and starts the agent, so
it matches; there it is `info` and says what the file is.

### Capabilities

`fs.read` only: `/etc/passwd`, `/hom?`, `/home/*`, `/roo?` (modes and
names of homes, as in the SSH audit), the sources above, and one glob per
file name for homes anywhere, for example `/**/.bashrc`.

### Next to Services and Scheduled tasks

These stay: they are live and Services can start and stop units. Autostart
is the stored answer to "what starts by itself, and is it suspicious",
readable while the host is offline. Rows of cron and systemd link to them.
The cron parser moves to a crate that both plugins use, so the two cannot
disagree about a line.

## Containers: `com.platypus.sys-containers-linux`

### Sources (if files are chosen)

| Runtime | Containers | Images |
|---|---|---|
| Docker | `config.v2.json` and `hostconfig.json` of each container under `/var/lib/docker/containers` | `image/*/repositories.json` and layer sizes. With the containerd image store (default for new installs since Docker 29) names are in a database: only images that containers use are listed, and the view says why |
| Podman, CRI-O | `containers.json`, `config.json` under `/var/lib/containers/storage`, and in homes for rootless Podman | `images.json` |
| containerd (nerdctl, Kubernetes) | `config.json` of running tasks under `/run/containerd`; stopped containers are not visible | not readable; those in use only |

`/etc/docker/daemon.json` gives another `data-root` (outside the scope, so
it is reported, not read) and whether the API listens on TCP.

### Item

Container: `runtime`, `id`, `name`, `image`, `image_id`, `state`,
`created`, `started`, `command`, `ports`, `mounts`, `networks`, `restart`,
`labels` (names; values only of a short list, such as the Compose project),
`user`, `privileged`, host namespaces, `cap_add`, `cap_drop`,
`read_only_rootfs`, security options, `devices`. Environment variables are
**dropped in the plugin**, names too; so are log options, health check
commands and registry credentials.

### Rules (`containers.<rule>`)

| Severity | Rules |
|---|---|
| critical | `docker_api_without_tls` (TCP without client certificates) |
| high | `privileged`, `runtime_socket`, `sensitive_mount` (writable `/`, `/etc`, `/root`, `/boot`, `/usr`, `/run`, runtime directories), `dangerous_capability` (`ALL`, `SYS_ADMIN`, `SYS_MODULE`, `SYS_RAWIO`) |
| medium | `sensitive_mount` read-only, `dangerous_capability` (`SYS_PTRACE`, `DAC_READ_SEARCH`, `BPF` and the like), `host_pid`, `host_network`, `confinement_off` (seccomp or AppArmor), `host_device` |
| low | `host_ipc`, `net_admin` |

A stopped container counts one level lower. Root inside the container and
a writable root file system are shown, not judged: nearly all have them.

## Limits, per collection

| | Autostart | Containers |
|---|---|---|
| Items | 20 000, 2 000 an account | 5 000 containers, 5 000 images |
| One file | 1 MiB | 4 MiB |
| One command | 4 KiB, marked when cut | 4 KiB |
| Time | no new page after 75 s | the same |

What a limit leaves out is reported in `incomplete_reasons`.

## Views

- **Autostart** (Security & network): findings, a table of entries with
  search and filters for kind, scope, user and flagged ones, a table of
  sudo rules, and what could not be read.
- **Containers** (System): findings, a table of containers with risk
  badges and details (mounts, ports, capabilities), a table of images.

Both on `DataTable` in `server` mode, state in the URL.

## Decisions

Open, sent to the owner:

1. How container data is read: files, commands, or a new agent function.
2. Whether both plugins are mandatory and collect automatically.
3. Whether cron and systemd entries show in Autostart as well as in
   Scheduled tasks and Services.
4. Whether text of shell startup files may leave the host.
5. Whether commands are hidden from callers without `inventory:secrets`.
