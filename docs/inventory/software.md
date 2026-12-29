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

*Containers* lists containers and images as of the last collection. Opening the page
collects them again if that was over a minute ago and you have `inventory:refresh`.
Containers of Docker and Podman also have their [log](#container-logs), a
[terminal](#container-terminal) and
[buttons to start and stop them](#container-actions).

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

<a id="container-logs"></a>
### The log of a container

**Logs** shows the last 200, 1000 or 5000 lines, read from the host now and stored
nowhere. It needs `files:read` and the plugin `sys-process`. **Live** asks for new lines
every 2 seconds. A mark at the side: the program wrote the line to standard error, which
many programs use for everything.

**A log can hold passwords and keys**, and everyone with `files:read` sees them. With a
[policy](../host-inventory.md#policy) that masks values, what looks like a secret in a line
is masked, such as `password=…`, and a private key in all its lines. Others stay: a secret without
a name before it, another one over several lines, the rest of a private key whose first line is not
among the lines read or that has a forged last line within it, or one the policy does not know. Masking is no reason to log secrets.

A line is cut at 8 KiB, and all together have 2 MiB at most; older ones are then left
out, and the page says so. It says so too when a busy container writes over 1000 lines
between two questions. Colours and control characters are removed. A container whose log
goes elsewhere (such as `--log-driver none`) has none to read; the page shows what Docker or Podman says.

<a id="container-terminal"></a>
### A terminal in a container

The terminal button beside **Logs** opens a shell in a running container: `bash`, or else `sh`. It
is a [terminal](../terminal.md) as on the host, with the same permission, `hosts:exec`, and is recorded
like it. The recording and the [activity log](../permissions.md) name the container and its image.

- **An image without a shell**, such as one that holds a single program, has no terminal. The page says so.
- **Closing the terminal ends what runs in it.** What you started with `nohup` goes on, as on a host.
  While a terminal is open, the container has one more small `sh` process, which sees to that.
- **Containers that another user runs with Podman without root** are not listed, so they have no
  terminal. Open one on the host, become that user and run `podman exec -it NAME sh`.

From the command line: [`platypus-cli terminal web-1 --container shop-web`](../command-line.md#open-a-terminal).

<a id="container-actions"></a>
### Start, stop and restart

They need `hosts:exec` and `sys-process`. Stop and restart ask first.

- **A container made with `--rm` is deleted when it stops.** The page asks a second time then.
- One container is meant, not what depends on it, nor the whole Compose project.
- systemd may start a container again that it runs (Quadlet). Stop it under *Services*.
- Docker and Podman kill a container that does not stop by itself, usually after 10 seconds. After 2
  minutes the page says that it is still not done.
- Containers of Kubernetes have no buttons: use `kubectl`.
- An agent without root reaches only the containers that it lists: with Podman its own user's.

The [activity log](../permissions.md) has each start, stop and restart, and who read a log: one
entry in 5 minutes per person and container, without the lines.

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

**Not covered**: updates that came out after the lists were refreshed; [known
vulnerabilities](#known-vulnerabilities) by version; services that still use an old library; Snap, Flatpak,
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

Installing and the restart were tried on virtual machines with Debian 12 and Rocky Linux 9. Try it on one host of your own first.

**Not possible**: choosing single packages, other than [for a vulnerability](#fix-a-vulnerability), a schedule (use `unattended-upgrades` or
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
a host with 838 packages, 83 on a desktop. After 4 minutes it stops and stores
nothing. It goes on when you leave the page, which says since when it runs, and
a host has only one at a time.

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

## Known vulnerabilities

*Vulnerabilities*, on a host's page and for all hosts under *Inventory*, lists the
installed packages that have a known vulnerability according to their
distribution, how serious it is, and the version that repairs it. It is **off**
until an admin turns it on under *Admin → Server settings → Known vulnerabilities*.

**The lists of packages never leave the server.** It gets the data of the
distributions and compares by itself. Once a day it asks for a new file, only for
distributions that your hosts have, through the [proxy](../configuration.md) that the server
uses for everything. The other side sees the address of the server and which file
it wants. The first comparison follows within minutes; after that a host is
compared again when its packages or the data changed.

- **The list starts with what an update repairs**, the worst first. Two boxes add
  what has no repair yet and the Linux kernel, which has more than all the rest.
- **A repair that the distribution took over into its older version counts.**
  `openssl 3.0.18-1~deb12u2` is compared with what Debian 12 says about it, not
  with the newest OpenSSL.
- A repair that needs **Ubuntu Pro** is named, but does not count as a repair.
- Of several kernels only the newest installed one counts. If the host still runs
  an older one, [*Updates & trust*](#updates-and-package-trust) says that it needs a restart.
- **Mark as expected** what does not matter to you, on one host or on all. It
  leaves the list and opens no alert.
- **Turning it off** deletes the results, the data in the database and the downloaded
  files, and ends the alerts. The marks and the files that you copied stay.
- A new serious one that has a repair opens an [alert](../alerts.md), what the first
  comparison finds does not.
- **To repair one**, open it and choose [**Fix…**](#fix-a-vulnerability).

| System | Releases | Data from |
|---|---|---|
| Debian | 12 and newer; 7 to 11 only what has a security advisory | Debian (CC-BY 4.0) |
| Ubuntu | 14.04 and newer | Canonical (CC-BY-SA 4.0) |
| Alpine Linux | 3.2 and newer | Alpine (CC-BY-SA 4.0) |
| Rocky Linux, AlmaLinux | 8, 9, 10 | Rocky (BSD), AlmaLinux (MIT) |
| Red Hat Enterprise Linux | to 10, without extended support | Red Hat (CC-BY 4.0) |

All but Ubuntu's come from the collection of [OSV](https://osv.dev).

**An empty list means something only where a host was compared.** The page says how
many hosts were not, and why. For Debian, Ubuntu and Alpine the packages plugin
(`com.platypus.sys-pkg-linux`) has to be 1.4.0 or newer: an older one does not say
what a package was built from. For Rocky and Red Hat an older one finds only a part.

**Not covered**: other systems; packages that are not from the distribution; Snap,
Flatpak, pip, npm and container images; whether a flaw can be used on your host.
Rocky publishes some repairs late, and Red Hat's modules, such as Node.js, are
compared by the start of their version, so a few are missing.

### Fix a vulnerability

For Linux hosts with apt or dnf whose agent runs as root. It takes `hosts:exec`.

1. Open a vulnerability, on the page of a host or for all hosts, and choose **Fix…**. All hosts that have a repair are ticked.
   Take only this package and what it needs, or all security updates, and press **Check**.
2. The check **installs nothing**. It shows the version that each host gets, and names the hosts that cannot be updated with the
   reason.
3. **Install…** installs after your confirmation, 5 hosts at a time, and begins no further host after a failure. It works as for
   [all updates](#installing-updates), but **removes nothing**, also with dnf, except the oldest kernel when the host has its limit of them.
4. Then the packages are read and compared again. The result is one of these:

| Result | |
|---|---|
| Repaired | The host does not have the vulnerability any more |
| Needs a restart | The new version is installed, but the host runs the old one until it restarts. A new kernel always needs that |
| Services need a restart | The same, but only for the services named. Restart these; the host may go on |
| Still there | The new version has it too |
| Not known | The packages could not be read or compared after the install |

**A host or service that waits for a restart still has the vulnerability**, so it stays in the list, marked. A restart of the
host ends that; after a restart of the services press **Fix…** and check again. Platypus restarts no service by itself. With **Restart a host if it needs that**, the host
restarts for them too. `systemd` among the names is the one that runs everything: `systemctl daemon-reexec` is enough for it.

A host cannot be updated when

- the package is held back on it (`apt-mark hold`, `versionlock` or `exclude` of dnf). Release it there.
- another package is in the way: it would have to be removed, or the new version replaces it.
- its repositories do not have the repair, for example an old mirror.
- the repair needs Ubuntu Pro. A host with Ubuntu Pro is updated like any other, but this was **not tried yet**.
- no kernel package on it follows the updates, such as `linux-image-amd64`.
- it uses something else than apt and dnf, or its agent does not run as root.

Services that use an old library are found by the files that they have open. A program that runs in a container is not found.

### Without internet

Turn *Download the data* off, and copy the files into the directory
`vulnerabilities` of the server's [data directory](../configuration.md). The server reads a file
within a minute after it changed. Copy it under another name first and then
rename it, so that no half of a file is read.

| Name | From |
|---|---|
| `debian.zip` | `https://osv-vulnerabilities.storage.googleapis.com/Debian/all.zip` |
| `alpine.zip` | the same with `Alpine` |
| `rocky.zip` | the same with `Rocky%20Linux` |
| `almalinux.zip` | the same with `AlmaLinux` |
| `redhat.zip` | the same with `Red%20Hat` |
| `ubuntu.tar.xz` | `https://security-metadata.canonical.com/osv/osv-all.tar.xz` |

With several servers, copy them to each. The files take up to 95 MB each. To read
that of Ubuntu takes about a minute of one core and up to 150 MB of memory more, the
others up to 20 seconds and 100 MB. A whole small server had 236 MB at most meanwhile.

What the server downloads is in `vulnerabilities/downloaded`. Copy nothing into it:
it is deleted when you turn the feature off. A download never replaces your copy.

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
