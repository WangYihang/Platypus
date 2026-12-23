# Known vulnerabilities (#603)

Which installed packages of the hosts have a known vulnerability, how serious
it is, and which version repairs it. For the release after v2.0.0.

- The server compares; the agents do nothing new, and **the list of packages
  never leaves the server**.
- **Off by default.** When it is on, the server downloads what the
  distributions publish, for the distributions that its hosts have. The request
  tells the other side the address of the server and the distribution, not more.
- It works without internet from copied files.
- **A wrong alarm is worse than a missing exotic package.** What cannot be
  judged is said to be so; it never counts as "none".

## Where the data is from

Read and measured in December 2026.

| Source | Download → unpacked | Covers | Backported repairs | Severity | Licence of the data |
|---|---|---|---|---|---|
| **OSV, one file per distribution** | | | the distribution's own versions | | that of the origin |
| Debian | 95 → 328 MB | 12 and newer; 7 to 11 by advisory | yes | CVSS | CC-BY 4.0 |
| Alpine | 10.5 → 50 MB | v3.2 and newer | yes | CVSS | CC-BY-SA 4.0 |
| Rocky | 6.9 → 32 MB | 8, 9, 10 | yes | advisory | BSD |
| AlmaLinux | 8.1 → 45 MB | 8, 9, 10 | yes | advisory | MIT |
| Red Hat | 32 → 310 MB | all to 10 | yes | advisory | CC-BY 4.0 |
| Ubuntu | 975 MB → 10.2 GB | 14.04 and newer | yes | Ubuntu's priority | CC-BY-SA 4.0 |
| SUSE, openSUSE | 54, 25 → 333, 139 MB | | yes | **none** | CC-BY 4.0 |
| Fedora, Arch, Oracle, Amazon | not there | | | | |
| **Canonical's own OSV file** | 73 MB → 14.1 GB (`.tar.xz`) | the same as OSV's Ubuntu | yes | priority | CC-BY-SA 4.0 |
| Debian tracker, one JSON | 18 → 104 MB | supported releases only | yes | urgency, mostly empty | |
| Ubuntu OVAL | 2 to 15 MB a release | | yes | priority | |
| Red Hat CSAF/VEX, OVAL | an archive, and changes | | yes, also "not affected" | per CVE | CC-BY 4.0 |
| Alpine secdb | 23 to 151 KB a file | | yes | none | |
| SUSE OVAL, Arch JSON | 0.9 MB for Arch | | yes | yes | |
| Trivy's database | 148 MB → 1.9 GB on disk | most | yes | mixed | of each origin |
| Grype's database | 241 MB → 3.9 GB on disk | most | yes | mixed | of each origin |

**Decision: OSV's files, and Canonical's for Ubuntu.** One format, written by the
distributions themselves, read by some 400 lines of our own. OVAL, VEX and secdb
would be a reader for each.

- OSV also has files for single releases, such as `Debian:12/all.zip`. They
  have not changed since October 2024. **They must not be used.**
- The files have an ETag, so an unchanged one is not downloaded again.
- The server's owner downloads the data; we do not pass any on. The page names
  the origin and its licence.

**Not a library.** The code of all of them is Apache-2.0, but osv-scanner needs
220 more modules, Trivy 475 and Grype 353 (we have 171), and the databases take
2 to 4 GB on disk. What we need of them is the order of versions, 200 lines. New
modules: `go-cvss` (MIT) for the score of a CVSS vector and `ulikunitz/xz`
(BSD-3-Clause), both without further ones.

What is kept of the data, for all releases (Ubuntu: 3):

| | Time to read | Memory on top | Kept, compressed |
|---|---|---|---|
| Alpine | 3 s | 10 MB | 1.6 MB |
| Rocky | 6 s | 20 MB | 1.4 MB |
| AlmaLinux | 11 s | 40 MB | 3.1 MB |
| Debian | 8 s | 67 MB | 2.1 MB |
| Red Hat | 18 s | 98 MB | 7.4 MB |
| Ubuntu, 3 releases | 60 s | 146 MB | 7.3 MB |
| Ubuntu, 1 release | 57 s | 128 MB | 3.5 MB |

Files are read one after the other, so the largest counts, not the sum. Records
are read as a stream, and what is kept of one takes 8 bytes. 64 MB of Ubuntu's are
the dictionary its file was compressed with, which no reader can avoid. The garbage
collector runs more often meanwhile: some 12 s more, for about 150 MB less.

## How it is matched

This is where such tools go wrong.

- **By source package.** Debian, Ubuntu and Alpine name the source package,
  `openssl`, while `libssl3` is installed. By equal names alone 14% of the
  vulnerabilities of a Debian 12 container are found and 11% of an Ubuntu 22.04
  one. The version of the source package counts too, as it can differ:
  `libc++1 1:14` is built from `llvm-defaults 0.55`. AlmaLinux names what is
  installed, Rocky and Red Hat some this and some that; both are looked up.
- **In the order of dpkg, rpm and apk**, three rules of our own code. 11,474
  pairs of versions from the data, given to dpkg 1.21, rpm 4.20 and apk 2.14,
  came out the same. A malformed version, such as Alpine's `3.3.3p1-r3`, is
  not judged.
- **Only the repair of the same release counts**, so a backported one does.
  Within Red Hat's family it also has to be of the same minor release:
  `7.76.1-34.el9` of 9.9 is newer than the repair `7.76.1-31.el9_6.2` of 9.6 and
  still lacks it. This finds the curl flaws that a simple comparison hides.
- **Of kernels, only the image, and the newest that is installed.** The old ones
  stay to go back to, and `linux-libc-dev` has headers only. Whether the newest
  also runs is told by "needs a restart" in the package audit.
- **Modules** of Red Hat's family (Node.js 18, 20) have a repair each. The host does not
  say its stream, so the start of the version has to do. Packages of a module with
  a version of their own, such as `npm`, are not judged.
- **Left out**: what Debian calls unimportant, CVE numbers that were rejected,
  and advisories without a CVE, such as new time zones.
- **A repair that needs Ubuntu Pro** is shown as such, not as a repair.
- **Severity** is the distribution's own word where there is one, or else
  follows from the CVSS score (3, then 4). An advisory of Red Hat's family is
  rated by the worst that it repairs.

## The plugin has to send one thing more

`list_installed` of `sys-pkg-linux` 1.3.0 gives name, version and architecture.
The server needs the source package, and must not see packages that were removed
but left their configuration (`rc` in dpkg), which are in that list today.

**1.4.0 adds `source` and, when it differs, `sourceVersion`**, and drops the
removed ones. The commands and the capabilities stay; `dpkg-query` and `rpm`
print more columns and `apk` has it already. The reply for 2,000 packages grows
from 131 to 172 KB. It is a commit of its own, for v2.0.0, because it waits for
the owner's signature (`task plugins:stage`).

Until a host has it, those with AlmaLinux are judged, Rocky and Red Hat in part, and
Debian, Ubuntu and Alpine say that their plugin is too old for it.

## Compared with Trivy and Grype

26 container images, some old and three with kernels, on the same day. A
vulnerability counts once for each source package, when there is a repair. "Only
ours" is what neither of the two finds, so what might be a wrong alarm.

| Image | Ours | Trivy | Grype | Only ours |
|---|---|---|---|---|
| debian:10 (no longer supported) | 4 | 4 | 0 | 0 |
| debian:11 / debian:12 | 0 / 0 | 0 / 0 | 0 / 0 | 0 |
| debian:bullseye-20211220 | 112 | 140 | 135 | 0 |
| debian:bookworm-20230612 | 107 | 112 | 107 | 0 |
| debian 12 with a kernel of March 2024 | 10,128 | 10,135 | 176 | 0 |
| node:18.0.0-buster | 377 | 972 | 387 | 0 |
| python:3.9.16-bullseye | 469 | 4,430 | 524 | 1 |
| python:3.11.4-bookworm | 831 | 11,560 | 831 | 0 |
| ubuntu:18.04 / 22.04 / 24.04 | 0 / 14 / 9 | 0 / 15 / 10 | 0 / 14 / 9 | 0 |
| ubuntu:jammy-20220428 | 279 | 280 | 279 | 0 |
| ubuntu:noble-20240423 | 187 | 188 | 187 | 0 |
| ubuntu with two kernels | 17,330 | 17,331 | 17,333 | 0 |
| alpine:3.10.0 | 14 | 16 | 16 | 0 |
| alpine:3.14.0 | 25 | 26 | 26 | 0 |
| alpine:3.18.0 / 3.22 | 22 / 19 | 22 / 19 | 22 / 19 | 0 |
| rockylinux:8.5 | 415 | 491 | 444 | 0 |
| rockylinux:9.1 | 414 | 448 | 494 | 0 |
| rockylinux:9 | 68 | 68 | 71 | 0 |
| almalinux:9.1 | 472 | 470 | 482 | 0 |
| almalinux 9 with a kernel and nodejs:18 | 382 | 383 | 391 | 0 |
| ubi8:8.6 | 409 | 390 | 400 | 0 |
| ubi9:9.1 | 492 | 474 | 494 | 0 |

The one that only we have is right: CVE-2025-9086 of curl, which Debian's
advisory DLA-4432-1 repairs. The other differences:

| Difference | Reason |
|---|---|
| Trivy has thousands more in the Python and Node.js images | flaws of the kernel, counted for the headers `linux-libc-dev`: wrong alarms |
| Grype has 9,952 fewer for the Debian kernel | it does not know `linux-signed-amd64` as the kernel |
| Both have more in Alpine 3.10 | OpenSSL flaws that came with a later version than the installed: wrong alarms |
| Trivy has 5 more in Debian 12 | time zones and other advisories without a CVE |
| Both have more in Debian 10 and 11 | **we miss some**: repairs that came without an advisory. Debian's tracker drops them when support ends |
| Both have more in Rocky | **we miss some**: advisories that Rocky publishes late or not. Grype takes Red Hat's, which can be wrong for Rocky |
| We have 18 to 21 more than Trivy in Red Hat's images | vim and glib2, all in Red Hat's own data |

The severity is the same as Grype's for 97% on Debian and Ubuntu and for all on
Alpine. It is the same as Trivy's for 96% on Rocky and AlmaLinux and 94% on
Ubuntu; Grype rates those of Red Hat's family per CVE, we per advisory.

For Fedora, Arch and openSUSE the two find next to nothing either (0 to 8 on
images that are years old).

## How it is built

- **One job on one server** (`internal/vulnerabilities`), every minute: it reads
  files that changed, asks for new ones once a day, and compares the hosts whose
  packages, system or data changed. With nothing to do it takes some 20 ms.
- **The files** are in `<data-dir>/vulnerabilities`, the downloaded ones in
  `downloaded` below it, so that a copied one is never replaced or deleted. Both are
  read in the same way: with downloads on the downloaded one first, else the copied one.
- **Downloads** go through the server's HTTP client for the outside, so its proxy
  and address rules hold. There are two hosts, `osv-vulnerabilities.storage.googleapis.com`
  and `security-metadata.canonical.com`, and only the distributions of
  existing hosts are asked for.
- **Tables** (migration 000112): the data by release and package, compressed; the
  results once for each version of a package, not once for each host, as
  hosts share most of them; and the state of each host. 1,000 hosts have 242,000 links to
  4,500 vulnerable versions with 699,000 rows.
- **State of a host:** compared, plugin too old, no data for its system, data not
  there yet, turned off by its policy, or no package list yet. Only the first can
  say "none". The page shows the others.
- **"Expected"** uses the marks of the problems, with the same dialog.
- **Off** deletes the data and the results from the database and the downloaded files,
  and ends the alerts. The copied files and the marks stay. Turning it on again downloads again.

### Alerts

`vulnerability_new`: on in every project, but silent while the feature is off. It
opens for "high" or worse **with a repair**, one for each package of a host, so
that an OpenSSL with six flaws is one message. The first comparison of a host is the
start and opens none; a vulnerable package that is installed later does. More than
ten at once are one alert. It ends with the update, or with the mark.

### Load

1,000 hosts with 2,000 packages each, eight releases of all six
distributions, a tenth of the packages behind, on four cores. The data was made
from the versions in the real files.

| | SQLite | PostgreSQL |
|---|---|---|
| Read all files, Ubuntu's among them | 85 s | 87 s |
| First comparison of all hosts | 37 s | 51 s |
| Again, after new data | 36 s | 27 s |
| Nothing to do | 24 ms | 22 ms |
| List and count, serious with a repair, no kernel | 1.2 s, 0.7 s | 0.4 s, 0.2 s |
| List and count, everything | 3.7 s, 2.6 s | 3.3 s, 2.4 s |
| One host | 1.0 s, 0.5 s | 0.1 s, 0.08 s |
| The hosts of one vulnerability | 6 to 180 ms | 11 to 111 ms |

The whole process of the test had 41 MB before, 170 MB at the peak, while it read
Ubuntu's file, and 50 to 60 MB afterwards. A whole server with hosts of five
distributions, Ubuntu among them, had 236 MB at most. The hosts are compared release by
release, so that only the data of one is in memory.

## Decisions, and their price

| Decision | Price |
|---|---|
| No Fedora, Arch, openSUSE, SUSE, Oracle, Amazon, CentOS | those hosts say "no data for this system" |
| No Windows, macOS, snap, pip, npm, containers | said in the guide |
| Debian 10 and 11 by advisory only | misses a few repairs; the view says that support has ended |
| Red Hat without extended support (EUS) | a host that is held at 9.4 with EUS repairs may show some that are repaired |
| Ubuntu's file is unpacked in full to find a few releases | a minute of one core and 150 MB of memory, on days when it changed |
| Module streams by the start of the version | misses repairs of modules that jump, such as `container-tools` |
| Files are copied into a directory, no upload in the page | needs access to the server; each of several servers needs them |
| Turning off deletes the downloads of the leading server only | a server that led before keeps up to 230 MB until it leads again |
| *Read packages now* reads them, the comparison follows | up to a minute later; the view looks again by itself |
| The list starts without the kernel and without what has no repair | two boxes to tick for the full picture; they are always in sight |
| No filter by severity from the start, the worst are first | |
| The mark in the list is for all hosts, that for one host is in the opened row | one click more |
| The preview of the alert rule ignores marks for single hosts | it can name one that would not alert |
| Page and view stay in the navigation while off, and say how to turn it on | one entry more for those who do not want it |
| The metrics of stored inventory rows do not count these tables | their size is only seen in the database |
| Links to osv.dev | on a click, that site learns the number of the vulnerability |

## For the changelog

Added after v2.0.0, so not in `CHANGELOG.md` yet:

> - (inventory) **Known vulnerabilities of installed packages** (#603):
>   *Inventory → Vulnerabilities* and *Vulnerabilities* on a host's page show which
>   packages have one according to the distribution, how serious it is and which
>   version repairs it, for Debian, Ubuntu, Alpine, Rocky Linux, AlmaLinux and Red
>   Hat. The server compares; the lists of packages never leave it. Off by default:
>   *Admin → Settings → Known vulnerabilities*. It downloads up to 230 MB from
>   osv.dev and Canonical, or takes copied files; turning it off deletes the results
>   and the downloads. New alert rule `vulnerability_new`,
>   MCP tools `list_vulnerabilities`, `list_vulnerability_hosts` and
>   `refresh_host_vulnerabilities`. Migration 000112.
