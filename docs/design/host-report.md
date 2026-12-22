# Host report (#471)

**Status: built** with answer A to every [decision](#decisions); the
owner's answer to 1 and 4 is still open. How to use it:
[host report](../host-report.md).

A report puts what the server already knows about one host into one
document, for triage, handover or review. It reads stored data only, so it
works while the host is offline, and it says how old each part is.

* [Facts that shape the design](#facts-that-shape-the-design)
* [Sections](#sections)
* [Missing and old data](#missing-and-old-data)
* [Secrets](#secrets)
* [Formats](#formats)
* [On request, nothing stored](#on-request-nothing-stored)
* [Limits](#limits)
* [Permissions, audit, API](#permissions-audit-api)
* [UI](#ui)
* [Not in it](#not-in-it)
* [Decisions](#decisions)

## Facts that shape the design

| Fact | Where | Consequence |
|---|---|---|
| Every inventory view already checks, masks and bounds its data | `internal/operations` | The report calls the same loaders. It has no queries or masking of its own |
| Packages, services and listening ports are stored after **Read now** on the comparison page | `host_package_lists` and the like (#473) | They can be in the report of an offline host, with their age. The report asks no agent |
| Processes are in the environment snapshot | `host_env_snapshots` | They need no agent either |
| A person without `inventory:secrets` gets masked values through one switch on the caller | `Caller.MaskInventoryValues` | A report without commands is made as for such a person |
| Host comparison limits how many run at a time | `startComparison` | The same code, with places of its own |

## Sections

In this order. The first two are always there, the others can be left out.

| Section | Has | From | Needs |
|---|---|---|---|
| Host | name, project, ids, OS, hardware, addresses, agent, online or last seen, tags, note; who made the report, when, and with which options | host row | `hosts:read` |
| Contents | one line per section: when its data was collected, its state, rows shown of the total | | |
| `findings` | counts, then the findings by severity with evidence and remediation; checks that failed | latest scan with the inventory findings, as the Findings view | `hosts:read` |
| `alerts` | open and acknowledged alerts | `alerts` | `hosts:read`, and per kind what its source needs |
| `config` | secrets found in configuration files: risk, title and place, without the matched text | latest config audit | `hosts:read` |
| `ssh` | sshd settings in effect, accounts, authorized keys, host keys | SSH audit | `inventory:read` |
| `logins` | last 30 days: counts, addresses and names with the most failures, last login per user, who was logged in; coverage | login events | `inventory:history` |
| `autostart` | entries | autostart inventory | `inventory:read` |
| `containers` | containers; images as a count | container inventory (#446) | `inventory:read` |
| `environment` | variable names, each with the number of processes and files that have it | environment snapshot | `inventory:read` |
| `history` | commands recorded per user and shell, and when the last was; the last 100 commands if asked for | command history | `inventory:history` |
| `processes` | names, users and how many run | environment snapshot | `inventory:read` |
| `listeners`, `services`, `packages` | the list | last **Read now** | `rpc:invoke`, as for the comparison |

Containers follow once #446 is on main.

## Missing and old data

Every section is named, whatever happened to it. Its state is one of:

| State | The report says |
|---|---|
| `included` | when the data was collected |
| `not_collected` | that nothing is stored, and why if known: no collector for this system, collector missing or held back, the last error, never read or scanned |
| `not_permitted` | which permission the person who made the report lacks |
| `left_out` | that they left it out |
| `failed` | that the server could not read it. The other sections are still there |

An included section also says, where it applies: *incomplete*, with the
collection's reasons; *cut*, with the total; *values masked*, by policy or
because commands were left out; *automatic collection is off* for a kind the
policy switches off, whose data is then from the last manual collection; and
*old*, for data collected more than 48 hours before the report (the limit
the SSH audit uses). An empty list reads "None", never nothing.

For an offline host the head says since when. Nothing else differs.

## Secrets

A report leaves the product, so it is stricter than the views:

- **Commands are left out by default**, also for people who may see them:
  recorded commands, process command lines, commands of autostart entries
  and containers, `ForceCommand` and the like, options of SSH keys. The
  option *Include commands* adds them, masked exactly as in the views of the
  person who makes the report. The head of the report says whether commands
  are in it and how they are masked.
- **Environment values are never in it**, only names. *Inventory → Export*
  has the values, for those who may see them.
- **Names in failed logins that may be passwords** are never in it, only
  counted.
- **Always in it:** account names, IP addresses, key fingerprints and
  comments, and the host's note. These are what a handover is about; the
  sections that have them can be left out.

**Text from hosts is untrusted.** The HTML is made with `html/template`,
which escapes by context. It has no script and no link made from host text,
and forbids both with a `Content-Security-Policy` in the file
(`default-src 'none'`, styles by hash). Control characters and those that
change the reading direction are shown as `\u202e`, so a name cannot disguise
itself.

## Formats

- **JSON** is the data. Its shape is in the OpenAPI spec.
- **HTML** is made from it: one file, no external resources, no script, dark
  text on white, with table headers repeated on every printed page. **PDF**
  is the browser's print dialog.
- **No Markdown.** Its use would be pasting into a ticket. There every
  tracker has its own rules for mentions, links, images and HTML, so host
  text cannot be escaped for all of them, and wide tables do not survive.

## On request, nothing stored

Measured with a prototype on 4 cores, database on the same machine:

| Host | SQLite | PostgreSQL | HTML | JSON |
|---|---|---|---|---|
| Usual: 200 processes, 300 autostart entries, 1 500 packages, 5 000 commands | 27 ms | 36 ms | 240 KB | 165 KB |
| At the collection limits: 15 MB snapshot, 20 000 entries, 5 000 packages, 50 000 commands | 0.24 s | 0.34 s | 690 KB | 570 KB |

The login summary comes on top: about 0.3 s with 500 000 events
([measured](../host-inventory.md#limits-and-scaling)). A report at the limits
allocates about 90 MB, most of it for the snapshot.

That is one request, so a background task would only add a wait, a stored
copy of sensitive data, a retention setting and a download page. Nothing is
stored. The activity log has who made which report.

## Limits

| | |
|---|---|
| Rows per list | 500; packages 5 000, which is what is collected; alerts 200; commands 100. A cut list says so itself, with the total and by which order the rows were chosen |
| Findings | the 500 most severe |
| One text | 1 KiB, evidence 4 KiB; marked when cut |
| Reports at a time, per server | 2. Another one waits up to 10 seconds, then gets `503` and *try again*, as the comparison |
| Rate limit | one token of the caller's budget, as the exports |

## Permissions, audit, API

Making a report needs `hosts:read`. Each section needs what its view needs;
one that the caller may not see is named as such.

`GET /api/v1/projects/{pid}/hosts/{hid}/report`

| Parameter | |
|---|---|
| `format` | `html` (default) or `json` |
| `section` | repeatable; all if absent |
| `commands` | `true` to include commands |

The answer is an attachment named after the host and the time. The activity
log records `host.report` with the format, sections, whether commands were
included, and the redaction.

`GET …/report/contents` has the sections with their state and age for the
dialog. It comes from the same code as the report, so the two agree.

**MCP: no tool.** An agent already has a bounded tool for the parts, and a
whole report would fill its context.

## UI

**Report** in the head of the host page, for every role, opens a dialog. It
lists the sections with their age and a tick each, all on, and *Include
commands*, off. A section without permission is greyed out with the reason.
A stale or missing one has the refresh action its view has, for those who may
use it. **Download HTML** is the main button, **JSON** the second. With
nothing changed, a report is two clicks.

## Not in it

Scheduled reports, reports over several hosts, sending by mail or webhook,
mounts, disks, firewall and scheduled tasks (read live, not stored), and
matching commands against patterns.

## Decisions

1. **May a report have commands and environment values?**
   - **A (recommended): commands if the person asks for them, environment
     values never.** Values are the likeliest secrets and say little in a
     handover; the export has them.
   - B: one option for both. Closer to the issue, but one tick then puts
     every credential in the environment into a file that gets forwarded.
   - C: neither. Safest, but a triage report then cannot show what an
     autostart entry runs.
2. **Who may make one?**
   - **A (recommended): `hosts:read`, and per section what its view needs.**
     Nobody gets anything they cannot already see. A viewer's report has no
     logins or history.
   - B: a permission of its own, such as `hosts:report`. Admins could stop
     exports, but not copying from the views. Costs a migration and one more
     permission to explain.
3. **Packages, services and ports?**
   - **A (recommended): the last list read, with its age**, and a button in
     the dialog to read it now. Until someone reads them, the report says
     *never read*.
   - B: ask the agent while the report is made, if it is online. Always
     fresh, but a request then takes up to two minutes, fails in more ways,
     and changes stored data.
   - C: leave them out. Loses the asset review the issue names.
4. **Store reports on the server?**
   - **A (recommended): no**, made on request in under a second.
   - B: stored per host, as the issue suggests. Needs a table, retention and
     a way to delete, and keeps a second copy of sensitive data.
5. **Markdown and MCP?**
   - **A (recommended): neither**, for the reasons above. Both can be added
     later without changing the rest.
   - B: Markdown for tickets, with everything from the host in code blocks.
   - C: an MCP tool with counts and the most severe findings only.
