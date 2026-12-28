# fail2ban

A plugin of Platypus for Linux hosts with fail2ban. **Show report** on the host's **Plugins** page shows:

- of each jail the failures and the bans, now and in total. The totals count from the last start of fail2ban
- the addresses that are banned now, at most 200 of each jail and 1000 in all. A note says how many there are

It only reads: it neither bans nor unbans.

## What it may do

Two fixed commands, as root: `fail2ban-client status`, and a line for `/bin/sh` that asks for the `status` of each jail,
one after the other, and cuts long lists. It asks only for jails with a plain name (letters, digits, `_`, `.` and `-`);
a note names the others. Why not less:

- A fixed command has no place for the name of a jail, and `status --all` came only with fail2ban 1.1.0.
- `exec` would let the plugin run `fail2ban-client` with any arguments, and so ban, unban, and run any command as root.

The agent has to run as root, as fail2ban answers only root. After 20 seconds it ends the second command; the
jails that did not answer by then are named in a note. 150 jails took 7 seconds.

## Tried with

| System | fail2ban |
|---|---|
| Ubuntu 22.04 | 0.11.2 |
| Debian 12, Ubuntu 24.04 | 1.0.2 |
| Debian 13, AlmaLinux 9 (EPEL), Alpine 3.22 | 1.1.0 |

`fail2ban-client` has to be in `/usr/bin`, where the packages put it.

## Build

`../scripts/build.sh fail2ban`, see [the README of this repository](../README.md).
