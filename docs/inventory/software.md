# Programs, containers and updates

## Autostart

*Autostart* lists what starts by itself, and what sudo allows, as of the last
collection.

| Kind | Read from |
|---|---|
| `cron` | `/etc/crontab`, `/etc/cron.d`, each user's crontab, `/etc/cron.{hourly,daily,weekly,monthly}`, `/etc/anacrontab` |
| `at` | the queues in `/var/spool/cron/atjobs` and `/var/spool/at` |
| `systemd` | unit files and drop-ins of services, timers, sockets and paths, of the system and of users |
| `init` | `/etc/rc.local`, `/etc/init.d` with the links in `/etc/rc?.d` |
| `preload` | `/etc/ld.so.preload`: libraries that glibc loads into every program |
| `shell` | the startup files of bash and zsh and of X sessions, in `/etc` and in each home |
| `ssh` | `/etc/ssh/sshrc`, `~/.ssh/rc` |
| `desktop` | `/etc/xdg/autostart`, `~/.config/autostart` |
| `sudo` | `/etc/sudoers`, `/etc/sudoers.d` |

- systemd units are listed when something starts them, or when they do not come
  from a package. The others are only counted.
- **The content of scripts and startup files stays on the host.** The server
  gets the path, owner, permissions, time and size, and the numbers of
  suspicious lines with the reason. A link opens the file in *Files*.
- Also not collected: variables of at jobs, units and crontabs, and the values
  of `Defaults` in sudoers.
- Commands are masked without `inventory:secrets`. The search then looks only
  at names, paths and users.

| Check (`autostart.…`) | Severity |
|---|---|
| A command that starts by itself opens a shell to another machine `reverse_shell` | critical |
| Any user can change what starts by itself `writable_by_everyone` | high |
| Another user owns what starts by itself `owned_by_other` | high |
| A command that starts by itself downloads and runs code `download_and_run` | high |
| A command that starts by itself hides what it runs `encoded_command` | high |
| Something starts by itself from a temporary directory `runs_from_temp` | high |
| A library is loaded into every program that is started `preload` | high |
| sudo gives all of root without a password `sudo_all_without_password` | high |
| sudo allows every user `sudo_everyone` | high |
| A group can change what starts by itself `writable_by_group` | medium |
| root runs a program from a user's home `root_runs_from_home` | medium |
| Something starts by itself from a hidden directory `hidden_path` | medium |
| sudo does not ask for a password `sudo_no_authentication` | medium |
| sudo allows some commands without a password `sudo_command_without_password` | low |
| sudo forbids single commands `sudo_negated_command` | low |
| The collector flagged something this server does not know `other` | low |

What is concluded from a command or script has `medium` confidence: it can do
something else than it seems. `/etc/cron.d/platypus-agent` starts the agent and
is `info`. `owned_by_other` needs a recent agent.

**Not looked at**: PAM, udev rules, kernel modules, `inittab`, transient
systemd units, and hooks of package managers, network managers and git.

## Containers

*Containers* lists containers and images as of the last collection.

| Runtime | Asked with | Tested with |
|---|---|---|
| Docker | `docker`, over `/var/run/docker.sock` | 29.10 |
| Podman | `podman` | 4.9 |
| containerd and CRI-O in Kubernetes | `crictl` | containerd 2.4; CRI-O not |

Each runtime has a status: `ok`; `missing` (not installed); `stopped` (it did
not answer, or was not asked because that could start it); `denied` (the
agent's user may not ask it); or `error`. A runtime that does not answer has no
containers in the list, and the view says why.

**Never leaves the host**: variables, also their names; health checks; options
of the log; values of labels, except the project and service of Compose and
the pod of Kubernetes. Commands are masked as in [autostart](#autostart).

**Not covered**: containers that other users run without root; containerd
without Kubernetes (`nerdctl`); LXC; `crictl` outside `/usr/bin` and
`/usr/local/bin`, such as that of RKE2.

| Check (`containers.…`) | Severity |
|---|---|
| The Docker API can be reached over the network without client certificates `docker_api_without_tls` | critical |
| A container runs privileged `privileged` | high |
| A container can control the container runtime `runtime_socket` | high |
| A container has a sensitive directory of the host `sensitive_mount` | high when writable, medium below such a directory or when only readable |
| A container has a capability that leads out of it `dangerous_capability` | high for `ALL`, `SYS_ADMIN`, `SYS_MODULE`, `SYS_RAWIO`, else medium |
| A container sees the processes of the host `host_pid` | medium |
| A container uses the network of the host `host_network` | medium |
| A container runs without its confinement `confinement_off` | medium |
| A container has a device of the host `host_device` | medium for disks and memory, else low |
| A container shares memory with the host `host_ipc` | low |
| A container may configure its network `net_admin` | low |

A container that does not run counts one severity lower. Root in the container,
a writable root file system, named volumes and a missing seccomp profile in
Kubernetes are shown without a severity.

<a id="collecting-starts-nothing"></a>**Collecting starts nothing.** Docker is
asked only while it runs, because a question to its socket would start it and
all containers that restart always. **A Docker with a `--pidfile` of its own
shows as `stopped`**, and its containers are not listed. Where `podman` was
never used, asking it creates its storage directory.

### What the collector may run

It runs `docker`, `podman` and `crictl` with fixed commands that only read. But
the agent checks which program a plugin runs, not its arguments, so the
permission is worth as much as the runtime itself:

| The agent runs as | It sees | The capability is worth |
|---|---|---|
| root | all containers of Docker, root's of Podman, Kubernetes' | root, which the agent is anyway |
| a user in the `docker` group | Docker's; its own of Podman | root on the host |
| another user | its own of Podman, reported as incomplete; Docker is `denied` | that user |

To collect no containers, switch the kind off in the [policy](../host-inventory.md#policy). This
does not remove the plugin or its permission.

## Updates and package trust

*Updates & trust* shows how far behind the packages are, whether updates are
installed automatically, whether a restart is needed, and which repositories
and keys the package manager trusts. It works with apt, dnf, yum, zypper,
pacman and apk; for Windows see [below](#updates-of-windows).

**The view refreshes and installs nothing, and contacts nothing**; to install, see [below](#installing-updates). The numbers
are as old as the package lists of the host; the view says how old.

What is not known shows as *Not known*, with the reason, never as zero:

| | Security updates |
|---|---|
| apt | those from a suite that ends in `-security`; updates of other vendors' repositories are *not marked* |
| dnf, yum | from the advisories; a repository without any is *not marked*. yum on RHEL 7 does not say |
| zypper | the patches of the category `security` |
| pacman, apk | never known, as they do not mark them, unless no update is pending |

| Check (`package_audit.…`) | Severity |
|---|---|
| Others than root can change where packages come from `repository_writable` | high |
| Packages of a repository are installed without a check of who made them `repository_not_signed` | high over plain HTTP; medium otherwise |
| Security updates are not installed `security_updates_pending` | medium |
| The host has not looked for updates for a long time `lists_outdated` | low from 7 days; medium from 30 days |
| The host needs a restart to finish an update `restart_needed` | medium |
| Packages are fetched over plain HTTP `repository_over_http`: they are signed | low |
| Programs or libraries are not what their package installed `files_changed` | medium |

No automatic updates, and a key that is valid for all repositories, are shown
without a severity.

**Not covered**: updates that came out after the lists were refreshed; known
holes by version (CVE); services that still use an old library; Snap, Flatpak,
pip, npm and container images; whether the release still gets updates; revoked
or expired keys.

### Installing updates

For Linux hosts with apt or dnf whose agent runs as root. It takes `hosts:exec`.

1. Choose **Install updates…** on *Updates & trust* of a host, or for the hosts ticked in the list of
   [hosts](../hosts.md#bulk-actions). Take security updates or all, and press **Check**.
2. The check refreshes the package lists of each host and works out what would change. **It installs nothing.** Its
   page shows how many packages change on each host; open a host for the names and versions.
3. **Install…** installs on the hosts where the check found something, up to a day later. Each host works
   the list out again, so an update that came out since is included. The result has what really changed.

**5 hosts at a time are updated, and after one failure no further one is started.** Those already at work finish.

| | |
|---|---|
| Restart | Only with **Restart a host if it needs that** ticked, and only a host that needs it. One that is not back within 10 minutes counts as failed. Without it, the result says that a restart is needed. Whether it is needed is not known in a container or where the inventory is switched off; such a host never restarts |
| Configuration files | One that was changed on the host stays. The new version is beside it as `.dpkg-dist` or `.rpmnew`, and the result names the file |
| Packages held back (`apt-mark hold`) | Stay as they are, and are named |
| Another program installs packages, such as `unattended-upgrades` | apt waits 5 minutes for it, then the host fails as busy; dnf waits by itself |
| Removing packages | Never with apt. With dnf, *All updates* may remove what an update replaces; the check shows it |
| Services | Restart when their own package does that. Others may go on with an old library until they restart |

**A lost connection does no harm.** The update runs on the host by itself, also while the agent restarts or is upgraded; the
server asks for the result when the agent is back. If the server stops meanwhile, the host becomes *Unknown*:
**Retry…** finds the same run again and starts no second one. If the host itself went down halfway, the host fails, and a retry
repairs the packages first.

Where the repositories do not say which updates are for security, only *All updates* works. The last run of a host is in
`/var/lib/platypus-update`, with its whole log. The page shows the last 16 KiB.

**Not possible**: choosing single packages, a schedule (use `unattended-upgrades` or
`dnf-automatic`), going back to the old version, and yum, zypper, pacman, apk and Windows.

### Updates of Windows

On a Windows host, *Updates & trust* shows the updates that are missing, with
KB number and severity, when Windows last searched and last installed
something, whether it installs updates by itself, and whether it waits for a
restart. The checks are `security_updates_pending`, `lists_outdated` (by the
last search) and `restart_needed`.

**Windows is never told to search.** The view shows what Windows found by
itself. To answer, it may start its update service if that was stopped. The
updates are *Not known*, with the reason, when it has never searched, no longer
has the result, has the update service turned off, or does not answer within 80
seconds.

After 80 seconds the reason is *PowerShell took too long*, and nothing of this
collection is known, the restart included. That is no sign that the host is up
to date. Press **Collect now** when the host is less busy. If it happens every
time, look in Windows Update on the host itself.

**Not covered**: hidden and optional updates, drivers, and the daily
definitions of the antivirus.

### Changed programs and libraries

**Check files** compares each installed file with the checksums of the package
manager. It runs only when you ask, as it reads all these files: 26 seconds on
a host with 838 packages. After 80 seconds it stops and stores nothing.

- Only the **content** of files in `bin`, `sbin`, `lib*`, `opt` and `boot`
  counts, not configuration, permissions, times or missing files.
- The usual reasons are harmless: an image that was adapted, or software that
  changes files of packages. So the severity is medium and no alert opens.
- The result stays until the next check, and shows the first 200 files. An
  agent that is not root cannot read all files; the view says how many.
- **No changes prove nothing**: root can also change the package database.
  Files that no package installed are not checked.

An [inspection](../inspections.md#checks) can judge the last result with
`changed_files`.

## Developer tools

*Developer tools* lists the versions of Python, Node.js, Go, Rust, Java, .NET,
Ruby, PHP, Perl, git, docker, podman, kubectl, helm, terraform, gcc, clang,
make, cmake and ninja. *Copy list* gives them as text.

**No tool is started.** The versions come from files:

| From | Tools |
|---|---|
| packages (dpkg, apk, pacman; with RPM from `/usr/bin/rpm`, the one program it may run) | all of them |
| the directories of Go, Java and .NET, and the headers of Node.js and Python in `/usr/local` | those |
| pyenv, rbenv, goenv, nvm, fnm, Volta, rustup, SDKMAN, asdf, mise and uv, in homes, `/opt` and `/usr/local` | what each has installed |

A program that none of these explains, such as a `kubectl` copied to
`/usr/local/bin`, is listed without a version. The default is what the name
alone starts; a shell can still change that. Whether a version is still
supported is not judged.

**Not covered**: tools in project directories (virtual environments,
`node_modules`), in containers and in other places.

## Git repositories

*Repositories* lists the Git repositories in the homes, `/srv`, `/opt` and
`/var/www`, up to six levels deep: path, owner, branch, commit, upstream,
remotes, when `HEAD` last moved, and an operation that was not finished, such
as a rebase.

**Git is not run**, because a repository can name programs that git would
start. So three things are not known: whether files are changed, how many
commits a branch is ahead, and who made the last commit. Commits, messages,
stashes and files are not read.

**Credentials stay on the host**: user, password and parameters are cut from
the addresses of remotes. The view says when there were some.

| Check (`git_repositories.…`) | Severity |
|---|---|
| The configuration of a repository holds a credential `credential_in_config`: the address of a remote, or a header, has a password or token | high |
| Any user can change what git runs in a repository `writable_by_others` | high |
| A repository is where a web server reads `in_web_root`: it is in `/var/www`; nobody asked the web server | medium |

At most 3,000 directories are searched below each directory at the top of
these places. Links, network file systems, hidden directories and
`node_modules` are left out.
