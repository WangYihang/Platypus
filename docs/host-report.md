# Host report

**Report** on the page of a host makes one document with what the server has
stored about it (#471): for triage, a handover or a review. Nothing is asked
of the host, so it works while the host is offline, and for an
[archived](#offline-and-archived-hosts) one.

A report is stored and never changes. **Reports** on the page of the host
lists them: when each was made, by whom, what is in it and how much space it
takes. There you can open, download and delete them.

* **Download PDF**, also in the list, gives a [technical report](#the-pdf) to
  pass on or to print on A4. Its text can be selected and searched.
* **Download HTML** gives the same as a page that needs nothing else: no
  script, no image, no request.
* **Download JSON** gives the data for a program.

The page, the PDF and the HTML are in the language of your web UI, English or
Chinese. What comes from the host stays as it is. In reports made before
v2.1.0 the notes on sections, and most findings, are in English.

## While it is made

The server makes the report in the background, as a [task](hosts.md#bulk-tasks).
**Reports** shows it as *Being made*. You can leave the page or close the
browser; who stays on it gets the report opened when it is ready.

A report takes a second or two, and longer on a slow server when many logins
failed on the host. One is made at a time; the next ones wait for it.

If no report came out of it, the list says why, and **Try again** starts it
again with the same choice. That is so when the server stopped meanwhile, when
the report would be too large, or when who asked for it has lost the permission:
what counts are the permissions at the time it is made.

## The PDF

It has a cover, a table of contents and numbered chapters:

1. **Summary**: how many problems of each severity there are, and the most
   urgent ones.
2. **What needs attention**: findings, alerts, and secrets in files.
3. **The host**: the system, SSH, logins, containers and listening ports.
4. **State of the data**: when each kind of data was collected, what is
   missing, and the versions of the server, the agent and the plugins. The
   server does not store which version of a plugin collected the data, so these
   are the versions when the report was made.

The long lists follow as appendices. A finding refers to the list that it is
about, and the list to its findings, with the page. A usual host takes about 35
pages, half of them appendices.

A section has room for 300 pages. One that is longer is cut in the PDF; the
cover, the table of contents and the place itself say so. The HTML and JSON
files have all of it. Facts that the agent could not find out are only in those
too.

The QR code on the cover leads to the website of Platypus. The PDF does not
have the address of your server, unless it is in the data of the host.

## What is in it

The host itself with its tags and note, a list of the sections, and then:

| Section | Has | Needs |
|---|---|---|
| Security findings | the current findings, the most severe first, with evidence and remediation | `hosts:read` |
| Alerts | open and acknowledged [alerts](alerts.md) | `hosts:read`, and [per kind](alerts.md#permissions) what its data needs |
| Secrets in configuration files | what the latest config audit found and where, without the secret | `hosts:read` |
| SSH | accounts that can log in, authorized keys and host keys, sshd settings | `inventory:read` |
| Logins | the last 30 days: counts, who was logged in, last logins, most failures | `inventory:history` |
| Autostart | what starts by itself, and sudo rules | `inventory:read` |
| Containers | containers with image, state, ports and what is risky about them; images as a count | `inventory:read` |
| Environment variables | names, and how many processes and files have each; with values if included | `inventory:read` |
| Command history | how many commands each user ran; the last 100 if commands are included | `inventory:history` |
| Processes | names, users and how many run | `inventory:read` |
| Listening ports, services, packages | the lists last read with *Collect … now* here or *Read now* in [Compare](inventory/changes.md#comparing-hosts) | `rpc:invoke` |

The page, the PDF and the HTML have the long lists at the end, as appendices:
autostart, environment variables, command history, processes, services and
packages. A secret found in many places is there once, with all of them.

Making a report needs `hosts:read`. A section the author may not see is named
in the report, with the permission. So is one that was left out, has no data
or could not be read.

The dialog says how old the data of each section is. For operators a button
beside it gets the data from the host now.

Data from more than 48 hours before the report is marked *old*, and data that
does not cover everything on the host *incomplete*, with the reasons. Lists
are cut at 500 rows, packages at 5 000 and alerts at 200. A cut list says so,
with its total and by which order the rows were chosen. A text is cut at
1 KiB, the evidence of a finding at 4 KiB, and then ends in `...[cut]`.

## Secrets

A report leaves the product, so it has less than the views:

* **Commands are left out** unless the author ticks *Include commands*, and
  then only what the author may see: most need `inventory:secrets`. This is
  about recorded commands, command lines of processes, commands of
  containers and autostart entries, sudo rules, `ForceCommand` and the like,
  and options of SSH keys.
* **Values of environment variables are left out** unless the author ticks
  *Include environment values*, which needs `inventory:secrets`. Processes
  and files with the same name and value share a row. Names are always in
  it.
* **Secrets in both are masked** as `[redacted]` before the report is
  stored, also where the host's [policy](host-inventory.md#policy) shows
  them in full: by the built-in name patterns and those of the policy
  together, and by the shape of known tokens and keys. The report says how
  many were masked. **Masking goes by patterns and can miss a secret**, such
  as a password given as a plain argument. Read a report before you pass it
  on.
* **Names in failed logins that may be passwords** are never in it, only
  counted.

Account names, addresses, the fingerprints and comments of keys, and the
host's note are always in the sections that have them. Leave those out for
readers who should not see them.

What comes from the host is shown as text. Characters that would hide or
reorder it are written out, as in `\u202e`. So are those that the fonts of the
PDF do not have, such as emoji and Arabic; they have Chinese and Japanese.

## Who may read a report

Everyone who may read the host, but never more than the views show them.
What counts is what the reader may see now, not who made the report:

* Each section needs the permission in the table above.
* A section with commands or values that its author saw with
  `inventory:secrets` needs that too.
* Alerts of a kind the reader may not see are left out, and so is when an SSH
  key last logged in without `inventory:history`.

A section the reader may not see is named as *not permitted*. One that the
author could not see stays so for everybody. This is the same for the page,
the PDF, the HTML file and the JSON. A file that was downloaded has what the one who
downloaded it could see.

A policy that becomes stricter does not change reports that are stored.
Delete those that should no longer be there.

A report of more than 16 MiB is not made, and the list says so; leave out some
sections then. Lists and texts are cut long before.

## How long reports are kept

Forever, unless a server administrator sets `reports.retention_days` (Admin
→ Settings, default 0). Older reports are then deleted, checked every hour.
A report can be deleted by its author and by those with `hosts:manage`. All
go with the record of their host, but not when the host is archived.

A report of a usual host takes about 40 KB in the database, 60 KB with
commands and values, and at most about 150 KB. **1 000 hosts with a report
a week each are 2 to 3 GB a year.**

## Offline and archived hosts

A report has the last known state, however old, and says how old. The head
says since when the host is offline, or when it was archived and by whom.
*Hosts → Archived* links to the page of an archived host.

A new report cannot show an earlier state than the last known one. For that,
make reports at the time and compare them by eye.

## API

All under `/api/v1/projects/{pid}/hosts/{hid}`:

| Route | |
|---|---|
| `GET report/contents` | what a report made now would have: the sections with their state, age and what is missing |
| `POST reports` | makes a report: `{"sections": [...], "commands": true, "values": true}`, all optional. Answers `202` with a [task](api.md#tasks-that-take-long) of kind `host_report`. The report has the id of the task, and is there once the host of the task is `succeeded` |
| `GET reports` | the list, the newest first, [paged](api.md#lists-and-paging) |
| `GET reports/{rid}` | the report; `format` is `html` (the default), `pdf` or `json`; `lang` is `en-US` (the default) or `zh-CN`, for PDF and HTML. `download=true` records it as a download |
| `DELETE reports/{rid}` | deletes it |

`POST reports` also takes `"id"`, a UUID of your choice, for the task and the
report. If the answer got lost, send the same request with the same id again: it
answers with the same task and makes no second report. `GET
/api/v1/projects/{pid}/bulk_tasks?kind=host_report&host_id={hid}` lists the
tasks of a host. One that made no report has the code `report_too_large`,
`report_timeout` (30 minutes), `report_failed`, `server_stopped` or `forbidden`.

The sections are `findings`, `alerts`, `config`, `ssh`, `logins`,
`autostart`, `containers`, `environment`, `history`, `processes`,
`listeners`, `services` and `packages`. The shape of the JSON is in the
OpenAPI spec (`docs/swagger.yaml`); `schema_version` is its version.

The activity log has `host.report.request` when somebody asks for a report, and
`host.report.create` when it is made, with the sections, the options
and how many secrets were masked. It also has `host.report.view`,
`host.report.download` and `host.report.delete`. Making reports is rate
limited like exports. A server makes or opens one at a time. Opening one waits
up to 10 seconds and then gets `503`.

Why it is made this way: [design](design/host-report.md).
