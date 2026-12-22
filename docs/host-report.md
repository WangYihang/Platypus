# Host report

**Report** on the page of a host makes one file with what the server has
stored about it (#471): for triage, a handover or a review. Nothing is asked
of the host, so it works while the host is offline, and no copy is kept.

* **Download HTML** gives a page that needs nothing else: no script, no
  image, no request. It is made for white paper; for a PDF open it and print
  it to a file.
* **Download JSON** gives the same data for a program.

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
| Environment variables | names, and how many processes and files have each | `inventory:read` |
| Command history | how many commands each user ran; the last 100 if commands are included | `inventory:history` |
| Processes | names, users and how many run | `inventory:read` |
| Listening ports, services, packages | the lists last read with *Refresh* here or *Read now* in [Compare](host-inventory.md#comparing-hosts) | `rpc:invoke` |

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

* **Commands are left out** unless the author ticks *Include commands*. Then
  they are masked as in the author's own views: in full without
  `inventory:secrets`, and by the host's
  [policy](host-inventory.md#policy) for everybody. This is about recorded
  commands, command lines of processes, commands of autostart entries and
  sudo rules, `ForceCommand` and the like, and options of SSH keys.
* **Values of environment variables are never in it**, only their names.
* **Names in failed logins that may be passwords** are never in it, only
  counted.

Account names, addresses, the fingerprints and comments of keys, and the
host's note are always in the sections that have them. Leave those out for
readers who should not see them.

What comes from the host is shown as text. Characters that would hide or
reorder it are written out, as in `\u202e`.

## API

All under `/api/v1/projects/{pid}/hosts/{hid}`:

| Route | |
|---|---|
| `GET report` | `format` (`html`, the default, or `json`), `section` (repeatable; all if absent), `commands=true`. Answers with an attachment |
| `GET report/contents` | the sections with their state, age and what is missing |

The sections are `findings`, `alerts`, `config`, `ssh`, `logins`,
`autostart`, `environment`, `history`, `processes`, `listeners`, `services`
and `packages`. The shape of the JSON is in the OpenAPI spec
(`docs/swagger.yaml`).

Every report is in the activity log as `host.report`, with its format,
sections, whether it has commands, and how they were masked. Reports are rate
limited like exports. A server makes 2 at a time; another one waits up to 10
seconds and then gets `503`.

Why it is made this way: [design](design/host-report.md).
