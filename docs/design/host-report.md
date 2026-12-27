# Host report (#471)

**Status: built.** The owner chose A for [decisions](#decisions) 2, 3 and 5,
values with an option of their own for 1, and stored reports for 4. How to
use it: [host report](../host-report.md).

A report puts what the server already knows about one host into one
document, for triage, handover or review. It reads stored data only, so it
works while the host is offline, and it says how old each part is.

* [Facts that shape the design](#facts-that-shape-the-design)
* [Sections](#sections)
* [Missing and old data](#missing-and-old-data)
* [Secrets](#secrets)
* [Formats](#formats)
* [Stored, and never changed](#stored-and-never-changed)
* [Reading](#reading)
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
| Every redactor is built from a policy | `redactionPolicy` | A call can ask for strict masking, and everything it loads follows |
| Host comparison limits how many run at a time | `places` | The same code, with places of its own |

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
| `environment` | variable names, with values if asked for, each with the number of processes and files that have it | environment snapshot | `inventory:read` |
| `history` | commands recorded per user and shell, and when the last was; the last 100 commands if asked for | command history | `inventory:history` |
| `processes` | names, users and how many run | environment snapshot | `inventory:read` |
| `listeners`, `services`, `packages` | the list | last **Read now** | `rpc:invoke`, as for the comparison |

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

For an offline host the head says since when, for an archived one when it was
archived and by whom. Nothing else differs.

## Secrets

A report leaves the product, so it is stricter than the views:

- **Commands are left out by default**, also for people who may see them:
  recorded commands, process command lines, commands of autostart entries
  and containers, `ForceCommand` and the like, options of SSH keys. The
  option *Include commands* adds those its author may see.
- **Environment values are left out by default.** *Include environment
  values* adds them and needs `inventory:secrets`.
- **Secrets are always masked**, before the report is stored, also where the
  host's policy is `full`. The rules are those of the `Redactor`: the
  report's policy is the host's with mode `masked` and the built-in patterns
  added to its own. One rule for the whole document, evidence of findings
  included. The head says how many were masked, and the dialog that patterns
  can miss one.
- **Names in failed logins that may be passwords** are never in it, only
  counted.
- **Always in it:** account names, IP addresses, key fingerprints and
  comments, and the host's note. These are what a handover is about; the
  sections that have them can be left out.

**Text from hosts is untrusted.** The HTML is made with `html/template`,
which escapes by context. It has no script and no link made from host text,
and forbids both with a `Content-Security-Policy` in the file
(`default-src 'none'`, styles by hash), which the server also sends as a
header, with `sandbox`. Control characters and those that
change the reading direction are shown as `\u202e`, so a name cannot disguise
itself.

## Formats

- **JSON** is the data. Its shape is in the OpenAPI spec.
- **HTML** is made from it: one file, no external resources, no script, dark
  text on white, with table headers repeated on every printed page.
- **PDF** (#641) is what people get first: a technical report, made from the
  same blocks per section as the HTML, so neither can show more than the other.
  [Below](#pdf) is how it is made.
- **No Markdown.** Its use would be pasting into a ticket. There every
  tracker has its own rules for mentions, links, images and HTML, so host
  text cannot be escaped for all of them, and wide tables do not survive.

## PDF

Compared with a made-up report near the limits (500 findings, autostart
entries, variables and processes each, 5 000 packages), before the present
layout and its serif font:

| | Made on the server, `go-pdf/fpdf` | Made on the server, `gopdf` | Made in the browser, `pdfmake` |
|---|---|---|---|
| Adds | 2.6 MB to the server program (89.6 to 92.2 MB), of it 1.8 MB fonts | not measured; two more dependencies | 330 KB of script and a font of some MB to the page |
| Time, memory | 0.4 s, 50 MB | 0.3 s | 2.7 s, 114 MB in the tab |
| File | 0.8 MB | 0.7 MB | 1.5 MB |
| API | the same file | the same file | none |

*Chosen: fpdf.* It has no dependencies and is MIT. A browser on the server
would add hundreds of MB to the image and run host text through one.

- **Layout:** `internal/pdfbook` draws any such book; its text comes from the report.
- **Order:** `hostreport.newBook` puts the sections into chapters: what was
  found, what needs attention, the host, the state of the data, and the long
  lists as appendices. A usual host has 36 pages, 16 of them before the
  appendices.
- **References** ("Section 2.1.1, page 4") have their numbers from the outline
  and their pages from the layout, which writes them at the end. A test looks
  at every one.
- **Fonts:** text in Noto Serif CJK SC (OFL 1.1, 1.7 MB more), titles and code
  in WenQuanYi Micro Hei (Apache-2.0). The serif has the characters of GB 2312;
  a text with another one is in the sans as a whole. Each file embeds only the
  characters it uses. A character that no font has is written as its code: an
  empty box would hide that there is one.
- **Cover:** the lines and the logo are drawn, not pictures. The QR code
  (`rsc.io/qr`, BSD-3, 16 KB) has the address of the website, never that of the
  server: a report is passed on.
- **Links** lead only to places in the report, never to what a host sent.
- **One at a time** per server, from opening the stored report until its file is
  made, whatever its format; others wait. When only the drawing waited, eight
  readers of a report of 16 MB ended a server with 512 MB.
- **A limit per section**, 300 pages or 3 MB of drawing: texts full of line
  breaks took 18 700 pages and 3.4 GB. The PDF says what was cut. With
  512 MB, a host whose every text was full and three agents connected, 14
  requests at once were all answered: 1 400 pages take 2 s and the server at
  most 264 MB.
- **At most 200 characters in a row** of the Unicode table; more are written as
  codes. The library takes cubic time for them, which a hostile host could use
  to stop the server. No real text has so many.
- The same report, reader and language give the same bytes.

**Language.** The stored report is English with codes beside it: ids of
sections and findings, and the code and values of each note (`note_texts`).
Whoever asks says the language. Reports from before v2.1.0 have no such codes
for notes and findings of a scan, which stay English in them.

**When this is merged**, look at:

- `sizeLimits.json`: v2.0.0 raises the limit of `HostViewRoute.tsx` to 225 kB
  too, for something else. Measure with both (`task build -- ts`); this change
  adds about 0.1 kB.
- Texts that v2.0.0 added or changed: run
  `go test ./scripts/finding_texts -update` for the Chinese words and findings
  in `internal/translate/web-ui.zh-CN.json`, and `task --force gen --
  swagger` for the API files. Tests fail for a missing text.
- A new section of the report needs a title there, a place in `outline`
  (`book.go`), or in `inAppendix` if it is a long list, and its plugin in
  `inventory.ReportPlugin`. A new family of checks can get the section with its
  data in `sectionOf`.
- `go.mod`: `rsc.io/qr` is new, next to `codeberg.org/go-pdf/fpdf`.
- `CHANGELOG.md`: the entries are under *Unreleased*, which must stay above
  v2.0.0. With `claude/next-2.1.0` it was the only conflict on 2026-12-24:
  keep the entries of both. `website/data/changelog.yaml` gets a summary at the release only.
- The guides say *before v2.1.0* for old reports; change it if this is
  released as another version.

## Stored, and never changed

`host_reports` has one row per report: host, project, time, author (id and
name), options, the sections with data, format version, size, and the JSON,
gzipped and in base64 as the environment snapshots are. HTML and PDF are made
from the JSON when someone asks for them, as that person may see it now. A
stored PDF would keep what its first reader could see. A better page or PDF
also helps old reports.

**Format.** `schema_version` 1. Adding a field keeps it; renaming, removing or
changing one needs version 2 and code that still reads 1. `server_version` and
`collectors`, the plugins with their versions, came in v2.1.0; older reports
say that they are not stored. `id` is added when a report is read.
`testdata/host_report_v1.json` is a stored report of version 1, and a test
fails if anything in it is lost on the way out. A server refuses a report of
a version newer than its own. The JSON has a stable name per section and
stable ids where the source has them, so two reports can be compared later.

**Made by a task.** Measured on 4 cores with SQLite on the same machine, all
sections:

| Host | Make | with commands and values | Read | JSON | Stored | with both |
|---|---|---|---|---|---|---|
| Usual: 200 processes, 300 autostart entries, 1 500 packages, 5 000 commands | 27 ms | 0.10 s | 6 ms | 174 KB | 37 KB | 62 KB |
| At the limits: 3 000 processes with 40 variables, 20 000 entries, 5 000 packages, 50 000 commands | 0.24 s | 2.2 s | 13 ms | 497 KB | 121 KB | 154 KB |

The login summary comes on top: about 0.3 s with 500 000 events
([measured](performance.md#the-host-inventory-480)).

Until v2.8.0 the request made the report, because this is fast. It is not on a small
server: with 600 000 failed logins in 30 days the report took 1.4 s on 3 fast
cores, but 17 s with half a CPU, 512 MB and 500 reads a second, 13.5 s of
that for the logins, whose rows are all read. If the answer got lost on a bad
connection, the button waited for ever, and nobody knew whether there was a
report. So a [bulk task](../hosts.md#bulk-tasks) of kind `host_report` with one host
makes it. That brings the state, the end after a restart, the retry, the live
event and the list of tasks. The report has the id of its task. The caller may
choose that id, so a request that is sent twice makes one report. An index with
all that the most frequent addresses and names need would make those two of the four
login queries 1.6 and 5 times faster, for 85 MB more per million events; it is not
worth it.

**Space.** 1 000 hosts with a report a week are 52 000 a year: 1.9 GB for
usual hosts, 3.2 GB with commands and values, 8 GB if all were at the
limits. `reports.retention_days` (0, forever) works as for recordings.

## Reading

A stored report must not be a way around a permission, so it is filtered
each time, by what the reader may see at that time:

1. A section needs the permission of its view. If it has commands or values
   that its author saw with `inventory:secrets`, it is marked so and needs
   that too.
2. What the reader may not see is removed from the JSON before it is parsed.
   Only name, title and the missing permission stay.
3. Alerts are filtered by kind, and `last_login` of SSH keys goes without
   `inventory:history`.

Page, HTML and JSON all come from the result. The list has the names of the
sections, as the report has them too. A policy that becomes stricter does not
change stored reports; that would be changing a document after the fact.

## Limits

| | |
|---|---|
| Rows per list | 500; packages 5 000, which is what is collected; alerts 200; commands 100. A cut list says so itself, with the total and by which order the rows were chosen |
| Findings | the 500 most severe |
| One text | 1 KiB, evidence 4 KiB; marked when cut |
| Reports made or read at a time, per server | 1. To make one waits in its task, up to 30 minutes. To read one waits up to 10 seconds, then gets `503` and *try again*, as the comparison |
| Size | 16 MiB of JSON; more is refused with that reason, not cut in some place that nobody sees |
| Rate limit | one token of the caller's budget to make one, as the exports |

## Permissions, audit, API

Making a report needs `hosts:read`. Each section needs what its view needs;
one that the caller may not see is named as such. The task makes it with the
rights that who asked for it has then: a role, a membership or a token that is
gone meanwhile ends the task without a report.

Under `/api/v1/projects/{pid}/hosts/{hid}`: `POST reports` starts the task that makes one, `GET
reports` lists them, `GET reports/{rid}` reads one as PDF, HTML or JSON, `DELETE
reports/{rid}` deletes it: for its author and `hosts:manage`. Making,
looking, downloading and deleting are each in the activity log.

`GET report/contents` has the sections with their state and age for the
dialog. It comes from the same code as the report, so the two agree.

**MCP: no tool.** An agent already has a bounded tool for the parts, and a
whole report, or a PDF in base64, would fill its context.

## UI

**Report** in the head of the host page, for every role, opens a dialog. It
lists the sections with their age and a tick each, all on, and *Include
commands* and *Include environment values*, both off. What the person may not
have is greyed out with the reason. A stale or missing section has the
refresh action its view has, for those who may use it. **Create report**
stores it and opens it: two clicks with nothing changed.

**Reports**, a view of the host, is the list. A report opens in its place, as HTML in a
frame without scripts and without access to the page around it
(`sandbox=""`), and has a URL of its own. HTML fits a phone and works with a
screen reader; *Download PDF* is the first button above it and in the list. An archived host has its page too,
reachable from *Hosts → Archived*.

## Not in it

Scheduled reports, comparing two reports, reports over several hosts, sending by mail or webhook,
mounts, disks, firewall and scheduled tasks (read live, not stored), and
matching commands against patterns.

## Decisions

1. **May a report have commands and environment values?** *Chosen: an option
   for each, off by default, with secrets always masked.*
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
4. **Store reports on the server?** *Chosen: B, to look through past reports.*
   - **A (recommended): no**, made on request in under a second.
   - B: stored per host, as the issue suggests. Needs a table, retention and
     a way to delete, and keeps a second copy of sensitive data.
5. **Markdown and MCP?**
   - **A (recommended): neither**, for the reasons above. Both can be added
     later without changing the rest.
   - B: Markdown for tickets, with everything from the host in code blocks.
   - C: an MCP tool with counts and the most severe findings only.
