# Package updates and trust (#451)

One more Linux kind on the engine of
[credential files and network security](exposure-audits.md): `package_audit`.
It answers: how far behind is this host, are security updates among it, how
old is that answer, and whom does the package manager trust? Only what differs
from that page is written here.

It never refreshes lists, installs, or connects. **The numbers are as old as
the host's own lists**, so the view shows their age next to every count.

## Who collects

Two plugins, as the network security audit has with the firewall:

| | Needs | Gives |
|---|---|---|
| `sys-pkg-linux` 1.2.0, new method `pending_updates` | `exec`, which it has; adds `/usr/bin/apt-config`, `/usr/bin/apt-cache`, `/usr/bin/rpm`, `/usr/bin/setpriv`, `/sbin/apk` | updates, the keys in the RPM database, apt's settings for automatic updates and unsigned repositories |
| `com.platypus.sys-pkg-audit-linux`, new | `fs.read` only | repositories, key files, age of the lists, restart, automatic updates elsewhere |

Why not one: `sys-pkg-linux` already finds the package manager and parses
its lists, so a second plugin that runs the same commands would repeat both.
Moving the file part into it would give one plugin all commands and the
right to read files. The server joins the two with the `complete` hook. If
`sys-pkg-linux` is missing or too old, updates are "not known" and the rest is
kept.

`list_upgradable`, which the Packages view uses, **does go online today**: dnf
without `-C` refreshes lists that have expired (measured, table below). It
gets the same commands as `pending_updates`; its reply keeps its shape.

## Commands

Constant arguments, `LC_ALL=C`. Measured with strace in containers without a
network, lists refreshed before; "user" is uid 65534.

| | Command | Connects | Lock | Writes | User |
|---|---|---|---|---|---|
| apt | `apt -o Dir::Cache::pkgcache= -o Dir::Cache::srcpkgcache= list --upgradable -a` | no | none | temporary file | works |
| dnf 4 | `dnf -C -q --setopt=exit_on_lock=True list --upgrades`, `... updateinfo list --updates` | no, also with expired lists | its metadata lock, about 1 s | its logs in `/var/log` | works; logs in `/var/tmp` |
| dnf 5 | `dnf -C -q list --upgrades`, `dnf -C -q advisory list --updates --json` | no | none that others wait for: with the RPM database locked by another process it answers in 1 s, and `rpm --import` works while it runs | its log | **not run**, see below |
| zypper | as nobody: `ZYPP_READONLY_HACK=1 zypper --non-interactive --no-refresh --xmlout list-updates`, `... list-patches` | no | none with that variable; without it, one that stops every other zypper | temporary keyring | works |
| pacman | `pacman -Qu` | no | none | nothing | works |
| apk | `apk --no-network list --upgradable` | no | none | nothing | works |
| rpm | `rpm -q gpg-pubkey --qf <version, release, key>` | no | as a reader | nothing | works |
| apt | `apt-config dump`, `apt-cache policy` | no | none | nothing | works |
| yum on RHEL 7 | `yum -C -q check-update` | no | not measured | not measured | not measured |

- As root zypper asks the servers for their mirrors even with `--no-refresh`
  (30 attempts a command). As another user it does not, with the same answer.
  So root runs it through `setpriv --reuid=65534 --regid=65534
  --clear-groups`. Without `setpriv` the updates are "not known".
  `setpriv` is used for zypper only. The agent checks commands and not their
  arguments, so in the list `setpriv` could start any program. `/bin/sh` and
  the package managers, which were there before, can do that too: whoever
  grants `exec` to this plugin trusts its signed code, not the list.

- Without the two `Dir::Cache` options apt writes 110 MB of cache as root.
  `apt-get -s dist-upgrade` is not used: on Ubuntu 24.04 it replaces a log.
- dnf 5 without root copies all lists into the user's home first (109 MB),
  and fails when there is no home. Updates are then "not known".
- If dnf 4 is busy, it answers at once with `exit_on_lock`: "not known, the
  package manager is busy". While ours runs, another dnf waits about 1 s.
- yum on RHEL 7 gives updates, but does not say which are for security; from 8
  on it is dnf. Only tried without lists.

## "None" and "not known"

Each count has a state, and the view and the MCP tools show it in words.

| | Updates | Security updates |
|---|---|---|
| apt | known if there are lists | from a suite that ends in `-security`. `-a` shows versions in between, so an update whose security fix is hidden behind a newer one counts. Updates of other repositories are "not marked" |
| dnf | known if there is a cache for each repository, else dnf fails and says which | from the advisories, with severity. A repository without advisories: "not marked" |
| zypper | same | patches of category `security`, with severity |
| pacman, apk | known if there are databases | **never known**: they do not mark them |

So a host has a number, a number plus "n more are not marked", or "not
known". Zero is only shown as zero when all pending updates are marked, or
none is pending. No lists at all is "not known", not "up to date".

**Age of the lists**: the time of `/var/lib/apt/lists/partial` (it moves with
every `apt update`, also without news; a failed one moves it too), of
`repomd.xml` per repository (dnf, zypper), of the directory
`/var/lib/pacman/sync` and of `/var/cache/apk/APKINDEX.*`. The files of apt
and pacman carry the time of the server, so they are not used.

## Items

- `update`: `name`, `installed`, `available`, `repository`, `security`
  (`yes`, `no`, `not_marked`), `severity`, `advisory`. Held packages count.
- `repository`: `name`, `url`, `enabled`, `transport`, `signed` (`yes`, `no`,
  `not_known`), `keys`, `path`, `line`. **The plugin removes credentials**:
  user info and the query of a URL, and it never returns the values of
  `username`, `password`, `proxy_*` or `sslclientkey`, only that a login is
  set. `/etc/apt/auth.conf` is not in the scopes.
- `key`: `fingerprint`, `name`, `path`, `scope` (`all repositories` for
  `trusted.gpg.d`). The plugin sends the public key, as the certificates of
  #477; the server computes the fingerprint with the standard library, so no
  new library. pacman: the list `archlinux-trusted`; apk: name and SHA-256.
- `automatic_updates`: `on`, `lists_only`, `off`, `not_known`, with what says
  so: `APT::Periodic` and its timer; `/etc/dnf/automatic.conf` and its timers;
  openSUSE's `transactional-update.timer` and online update job.
- `restart`: `needed`, `not_needed`, `not_known`, with the reason.
  `/run/reboot-required` says yes, but its absence says nothing, as not every
  system writes it. Then the newest kernel in `/lib/modules` is compared with
  the running one. Without `/lib/modules`, as in a container: not known.

Exact paths go into the manifest: the repository and key directories of the
five package managers, the times above, `/run/reboot-required`,
`/lib/modules` (names only), `/proc/sys/kernel/osrelease` and the timer links.
A directory such as `/etc/yum.repos.d` may hold a password in a file, so this
scope would allow reading one; the plugin does not report it.

## Rules (`package_audit.<rule>`)

| Severity | Rule | When |
|---|---|---|
| medium | `security_updates_pending` | at least one; number and worst severity as evidence |
| medium | `lists_outdated` | older than 30 days (low from 7): the counts mean little |
| high; medium over HTTPS | `repository_not_signed` | `[trusted=yes]`, `allow-insecure`, `gpgcheck=0` without `repo_gpgcheck=1`, `SigLevel = Never` or `TrustAll` |
| high | `repository_writable` | others can write a repository or key file |
| medium | `restart_needed` | a newer kernel is installed, or the system says so |
| low | `repository_over_http` | signed but plain `http`: packages are safe, but someone on the way sees them and can hold updates back |

Pending security updates are not high: nearly every host has some for a day or
two, and high findings open alerts. No automatic updates, many keys and a key
for all repositories are shown, not judged. Findings name the command, e.g.
`apt upgrade`.

## Limits

2 000 updates listed, counted beyond; 500 repositories, 500 keys, 256 KiB a
key file; 4 MiB of output and 25 s a command, 60 s together; then "not known",
never a partial count shown as whole. Slowest measured, with strace: zypper
6.8 s a command, 12.9 s for both.

## Storage, API, view

The two tables of #478. Migration 000088 for the switch
`collect_package_audit` and the alert trigger. Routes
`.../hosts/{hid}/package-audit`, `/items`, `/refresh`; MCP
`get_/list_/refresh_host_package_audit`. The view **Updates & trust** is
under *System* next to Packages, which keeps the list of what is installed and
links to it. The findings are in the host report, as those of the other
audits; there is no section of its own.

## Not covered, and said in the view

What was published after the lists were refreshed; services that still run an
old library; snap, flatpak, pip, npm and containers; whether the release still
gets updates; keys that were revoked or have expired.

## Known vulnerabilities (CVE), not built

- **Source.** Upstream version numbers do not work: distributions fix old
  versions. It takes each distribution's own data: Debian security tracker,
  Ubuntu and Red Hat (OVAL or CSAF/VEX), SUSE, Alpine secdb, Arch tracker; or
  OSV, which collects most of them in one format.
- **Who downloads.** The server, once a day, never the hosts; servers without
  internet need an import from a file. This would be the server's first
  regular download from a third party, so it needs a switch that is off.
- **Size.** Not measured; tens to hundreds of MB per distribution family are
  likely. It takes tables of its own and all installed packages of each host,
  which are not stored today.
- **Errors.** Source and binary package names differ, version order differs
  per package manager (three algorithms), and third-party repositories have no
  data. "No data" must again differ from "none".
- What the advisories of dnf and zypper already say, without any download, is
  in this design.

## Tests

Parsers with recorded output, also of 5 000 packages, and with a foreign
locale. The built plugins in Debian, Ubuntu, Fedora, Rocky Linux, openSUSE,
Arch and Alpine, offline, as root and as a user, with lists, with expired
lists and without; strace checks that nothing connects. A repository URL with
a password must not leave the plugin.
