# Rootkit indicators (#476)

**No plugin of its own.** Few checks are left that say something
and stay quiet on a healthy host. Each belongs to a plugin that already has the
data, and most need no new right. A plugin named "rootkit" would also promise
what it cannot do: its empty result would read as "no rootkit".

## What can be seen from user space

The agent asks the kernel, so a kernel that lies can hide anything from it.

| Intruder | Seen? |
|---|---|
| Hides with a library in `/etc/ld.so.preload` | Yes. The agent is a static program, so the library is not loaded into it and it reads the real files. Commands it runs (`rpm`, `getcap`) do load it and can be lied to |
| Replaced a program or library | Yes, by its checksum, unless the package database was changed too |
| Kernel module that hides itself or a process in one place and forgets another | Yes, by comparing two places |
| Kernel module that hides everywhere, eBPF, firmware, hypervisor | **No** |

A finding is therefore a reason to look. No finding proves nothing, and the
view says so. Whoever has a real suspicion starts the host from other media.

## What exists already

| From the issue | Where |
|---|---|
| SUID and SGID files | Security scan, `fs.suid_outliers`; capabilities in `sys-file-caps-linux` |
| `LD_PRELOAD` in cron, units and startup files | Autostart, `preload` |
| Loaded modules, unsigned ones | Hardware (#449), `module_unsigned` |
| Secrets, SSH keys, who can read what | Config audit, SSH audit, credential files |
| Changed files of packages | **Nowhere.** #451 checks who signs repositories, not what is installed |
| Known file and process names of rootkits | Left out: a list of known malware is old on the day it ships, and renaming beats it |

## Measured

With a static test program that only reads, on the seven distributions of the
platform run (Debian 13, Ubuntu 24.04, Rocky Linux 9, Fedora 43, openSUSE
Leap 15.6, Arch, Alpine 3.22): the image as it is, then with nginx, sshd, cron,
sudo, Postfix, at and more. Containers share one kernel, so each distribution's
own kernel was also started in QEMU, with 68 to 105 modules loaded.

| Check | False alarms | Verdict |
|---|---|---|
| `/etc/ld.so.preload` exists | 0 of 7 | finding |
| Mount on `/proc/<pid>` | 0 of 7; a test mount is found | finding |
| Module in `/sys/module/*/initstate`, not in `/proc/modules`, or the reverse | 0 of 7 kernels | finding |
| Process in a `cgroup.procs`, not in the list of `/proc` | asked once: 260 of 300 runs while short processes start all the time; asked again after 0.2 s: 0 of 300 | finding, asked twice |
| Every process number tried (4 million) | 0 of 7, but 15 s even without the plugin layer | no: too slow |
| Program or library differs from its package | 0 of 7, a changed file is found on all; but 20 files on a customised Ubuntu image with 838 packages | finding, medium |
| Running program was deleted or is only in memory | after a reinstall on 5 of 7; also a monitoring service of the test machine | no |
| SUID file outside the usual directories; regular file in `/dev` | 0 of 7 | only SUID, see below |
| SUID list of today's scan | **3 to 5 on each of 7** with server packages | list fixed |
| Taint of the kernel | set on Rocky Linux by its own `wireguard` | no |

## Where each goes

| Rule | Severity | Plugin | New right |
|---|---|---|---|
| `autostart.preload`, new kind `preload`: one entry per library in `/etc/ld.so.preload` | high (exists) | `sys-autostart-linux` | that one file |
| `integrity.hidden_process`, `integrity.hidden_module`, `integrity.mount_over_process` | high | `sys-security`, three more checks | none: it may read `/proc` and `/sys` |
| Later, with #451: `package_audit.files_changed`: programs and libraries whose content differs, up to 200 paths | medium | `sys-pkg-linux`, method `changed_files`, into the kind of #451 | `dpkg`, where missing |

- **Evidence** names the process, module or file. The text names harmless
  causes, says what to do next, and does not claim a rootkit.
- **Asked twice.** A process that ran before the second list was read, and is
  the same one (number and start time) after it, has to be in that list. So no
  waiting is needed. Modules are asked twice the same way.
- **Skipped** when there is nothing to compare: no control groups, or no
  `/proc/modules`, as in many containers.
- **Changed files** come from `dpkg --verify`, `rpm -Va`, `pacman -Qkk` and
  `apk audit --system`. Only content counts: configuration, documentation,
  modes, times and missing files do not (Ubuntu's image lacks 2 948 on
  purpose). It reads every installed file: under 1 s in the containers, 21 s with
  838 packages, so only on demand. If time runs out, the answer is "not known".
  Medium, because high opens an alert.
- **Storage.** Autostart and #451 store theirs as today; scan findings go to
  Security. No migration, no new kind in `host_audits`, no page, no policy
  switch. If the owner wants a page all the same, a kind `integrity` in
  `host_audits` can hold these rules later.
- **SUID list.** `at`, `postdrop` and nine more are known now, each only with
  the modes that the distributions give it and not in `/usr/local` or `/opt`.
  The scan cannot ask the package manager: dpkg does not store modes, and the
  scan has no right to run commands. SUID files in `/tmp` and the like stay
  out, because the scan may not look there and this change adds no such right.
- **Weakness of this place.** The scan runs only when someone starts it, so its
  three checks do not watch. Only `ld.so.preload` is collected every day.

## Checked after building

The built plugins in the agent's runtime, on the same seven distributions: no
finding on the image as it is, with server packages, or in 200 scans each while
processes started all the time. On their seven kernels: none at rest, while a
module was loaded and unloaded over and over, or (without Alpine) as a user
under `hidepid=2`. A covered process, a changed SUID bit, a library in
`ld.so.preload` and a wrong `/proc/modules` were found.

## Not verified

No real rootkit was run, so how many the comparisons catch is unknown. A hidden
process was only tested with a made-up `/proc`.
Not measured: desktops, months of use, third-party drivers, monitoring agents.
