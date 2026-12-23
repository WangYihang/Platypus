# Windows: missing updates and security checks

A proposal, not built yet. Both only read, with fixed PowerShell scripts that
take no input. Times are from Windows Server 2022 in an emulator, where
PowerShell alone takes 11 seconds to start; real hardware is much faster.

## Updates

**Where.** The kind `package_audit` ([packages](package-audit.md)) and its view
*System → Updates & trust*. Its items `updates`, `update`, `automatic_updates`
and `restart` fit; repositories and keys stay empty and are left out on
Windows. The collector is a new method `collect_package_audit` in
`sys-pkg-windows`, which may run PowerShell already. No new plugin, view,
route, permission or migration; the plugin needs a new signature. New fields:
`kb` of an update and `last_installed` of the numbers. *Packages* stays as it is.

**Source.** The Windows Update Agent (WUA), as COM objects:

| | From | Measured |
|---|---|---|
| Missing updates: title, KB, severity, type | `Search("IsInstalled=0 and IsHidden=0")` with `Online = false` | see below |
| Last search, last installation | `AutoUpdate.Results` | 2.6 s |
| Restart waiting | `SystemInfo.RebootRequired`, and the key `RebootPending` of the component store | 1.1 s |
| Updates by itself; from Microsoft or an own server (WSUS) | policy keys, `NotificationLevel` | 0.5 s |

**Never online.** Windows searches by itself about once a day; we read what it
found. With `Online = false` WUA answers from its own store, **but not on a
machine that has never searched**: there it asked `slscr.update.microsoft.com`
(seen in the DNS cache). So the script reads the last search first, and
without one it does not search: "not known, Windows has not searched for
updates yet". The same if the service `wuauserv` is disabled. As on Linux, the
view shows the age of the answer next to the numbers, and "none" differs from
"not known".

**Language.** Security updates are found by the category's GUID, severity is
`MsrcSeverity` (always English), times are sent as UTC. Titles come in the
language of Windows and are only shown. Definitions of Defender are not counted as
missing updates; they come several times a day and have a check below.

**Rules**, the same as on Linux with a remedy for Windows:
`security_updates_pending`, `lists_outdated` (last search older than 7 or 30
days), `restart_needed`. Severity stays medium, as there.

**How often, limits.** With the inventory schedule (24 h) and the refresh button of
the view. 80 s for the script, 500 updates listed, counted beyond. One that takes
longer is "not known". A search on a machine with many updates is
**not measured**: the test machine cannot reach Microsoft. I would test with
Microsoft's offline catalogue (`wsusscn2.cab`), which WUA can search without
a network.

## Security checks

**Where.** The view *Security* and its scan, which Linux has: findings with
severity, evidence and remedy, stored, and in the host report. A
plugin `sys-security-windows` with the two methods of `sys-security`; the agent
picks it by the system, as it does for packages. A plugin of its own because
`sys-security` may only read files and must not get PowerShell on Linux. No
migration. It needs a signature. Chinese texts by ID in `findings.json`.

**Checks.** One script for all; each part fails alone, and a part that cannot
be read is reported as "could not be checked", never as fine.

| ID | Finding | Severity | Read from |
|---|---|---|---|
| `defender.off` | no real-time protection, unless another antivirus is registered or Defender is passive | high | `Get-MpComputerStatus`, 7.5 s |
| `defender.signatures_old` | older than 7 days | medium | same |
| `firewall.profile_off` | a profile is off | high | registry with policy, 0.4 s (`Get-NetFirewallProfile` takes 11 s) |
| `rdp.no_nla` | remote desktop on without network level authentication | high | registry with policy, 0.2 s |
| `rdp.on` | remote desktop on | info | same |
| `accounts.admins_broad` | a group such as Users or Everyone is in Administrators | high | the group by its SID, 1.1 s |
| `accounts.admins` | the members, to look at | info | same |
| `accounts.guest_on` | the guest account is on | medium | the account by its SID (`-501`), 0.4 s |
| `smb.v1_on` | the server accepts SMBv1 | high | `Get-SmbServerConfiguration`, 5.5 s |
| `bitlocker.off` | the system drive is not protected | medium on a desktop, info on a server | WMI, 2.2 s; without its namespace BitLocker is not installed |
| `uac.off` | UAC is off | high | registry, 0.1 s |
| `uac.no_prompt` | administrators are not asked | medium | same |
| `autologon.password` | Windows logs on by itself with a password in the registry | high | registry: **the names of the values only**, so the password is never read |

Groups, accounts and states are compared by SID and number, never by name.
Third-party antivirus is only registered on desktops; on a server without
Defender the finding says that another product may be there.

**How often, limits.** As on Linux: when somebody runs the scan, with the
permission for scans (`hosts:scan`). About 20 s of work plus the start in the
emulator; 80 s at most.

## Not covered, and said in the documentation

Domain and Intune policies other than those that end in the registry; members
of domain groups; drivers and firmware; updates of other programs (`winget`,
shown in *Packages*). To be tested on Windows Server 2022 only: Windows 10 and
11, ARM, domain members and other languages stay unverified.

## Tests

Parsers on Linux with recorded output, also with foreign titles and with parts
missing. On the machine: each check once good and once bad, as SYSTEM through
the agent, and a machine that never searched must not ask the network.
