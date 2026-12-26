# Inspections

An inspection is a named set of checks for some hosts of a project (#470).
Each run stores the result of every check on every host, so you can show how
the hosts were in March, and see what got worse since the run before.
[Alerts](alerts.md) tell of single things as they happen.

They are under **Security → Inspections**, and in the [API](#api). A new
inspection starts with every check but `allowed_ports`, which needs your list
of ports, and `changed_files`, for which someone must check the files first. **Run now** starts it and opens the run. The page of a run has the
number of hosts per result and check, each a link that filters the results
below; **Export CSV** writes all results that match the filters.

A run judges what the server has stored already. It collects nothing and asks
no host, so it also covers hosts that are offline, and takes seconds. It takes
the approved hosts that are not archived, all or those with or without a
[tag](hosts.md#notes-and-tags), as an alert rule does.

## Results

| Result | Meaning |
|---|---|
| `passed` | The data is fresh and complete, and nothing was found |
| `failed` | A finding of the check's severity or above, or a limit is passed |
| `warning` | Only findings below that severity |
| `unknown` | The data does not say. The reason is one of: never collected, older than `max_age_hours`, the last collection was incomplete. **Not the same as passed** |
| `not_applicable` | Nothing collects this on the operating system of the host |

What was found counts also in old or incomplete data: such a host fails, with
the reason next to it. A result keeps the first 5 findings and says how many
there are; evidence and remediation are on the page of the host.

## Checks

| Check | Fails on | Parameters |
|---|---|---|
| `ssh_logins` | login as root, with a password or with an empty one | `severity` |
| `ssh_keys` | weak, unrestricted, shared or badly protected SSH keys | `severity` |
| `ssh_server` | the other findings of the SSH audit, such as weak ciphers | `severity` |
| `sudo` | sudo rules without password or for everyone | `severity` |
| `persistence` | the other findings on what starts by itself | `severity` |
| `containers` | findings on containers, such as privileged ones | `severity` |
| `credential_files` | files with credentials that others can read or write | `severity` |
| `exposed_services` | databases and cleartext services others can reach, no firewall | `severity` |
| `certificates` | certificates that expired, expire soon or are weak | `severity` |
| `allowed_ports` | a port that others can reach and that is not in `ports` | `ports`, such as `22`, `8000-8100`, `53/udp` |
| `disk` | a file system that was at least `percent` full when last measured | `percent`, default 90 |
| `hardware` | findings on the hardware and the kernel, such as a degraded RAID or memory errors | `severity` |
| `updates` | pending security updates, package lists that are too old, and a restart that an update needs | `severity` |
| `package_sources` | repositories whose packages are not checked for who made them, that others than root can change, or that use plain HTTP | `severity` |
| `changed_files` | programs or libraries that differ from their package | `severity` |

`severity` is `medium` unless you give another. Each check also takes
`max_age_hours`, default 48, and 720 (30 days) for `changed_files`.

`updates` passes only when it is known that no security update is pending. It
is `unknown` when the package manager does not say which updates fix a
security flaw (pacman), when pending updates of other repositories do not say
so, or when nobody knows how old the package lists are. It does not look up
known vulnerabilities (CVE), and a restart that cannot be told, as in a
container, does not count.

`changed_files` judges the last
[check of the files](inventory/software.md#changed-programs-and-libraries), which
runs only when someone asks for it on the page of the host. Its age counts, not
that of the collection. It is `unknown` when nobody has asked yet, when the
last check is too old, or when it could not read some of the programs.

**Not covered:** a change in what starts by itself
that no rule objects to, kernel settings, SUID files, and findings on
Git repositories.

## Compared with the run before

Each result has a `change` against the last run that finished:
`newly_failed`, `still_failing`, `fixed`, `no_longer_known`, or `first` when
that run had not this check or this host. The run names the checks and up to
20 of the hosts that were in the run before and are gone.

A run keeps the checks, parameters and hosts it had. Changing the inspection
does not change old results.

## Schedule

`schedule` runs an inspection by itself; without one it runs only by hand.

| Field | |
|---|---|
| `every` | `day` or `week` |
| `weekday` | For `week`: `monday` to `sunday` |
| `at` | The time of the day, such as `03:00` |
| `time_zone` | A name such as `Europe/Berlin`; `UTC` when left out |

- To turn it off, send `"schedule": {}`. `next_run_at_ms` says when the next
  run is due.
- If the server was down, one run makes up for all it missed.
- If a run is still going when the next one is due, that one is left out.
- When the clocks change, a time that does not exist that day moves by the
  change, and one that comes twice counts once.
- Hosts are not asked for new data: a run judges the last collection. The
  best time is after the nightly collection, if you have one.

## Telling channels

A [channel](alerts.md#other-events) can be told when an inspection ends
(`inspection.ended`): how many hosts were looked at and failed, and how many
checks newly failed or were fixed, but no host names. With
`"only_new_failures": true` channels hear of a run only if

- something fails that did not fail in the run before, or that the run
  before did not look at, or
- the run was given up.

## Permissions

| To | Needs |
|---|---|
| read inspections, runs and results | `hosts:read`; for `allowed_ports`, `hardware`, `updates`, `package_sources` and `changed_files` also `inventory:read` |
| start a run | `hosts:scan` |
| create, change and delete | `alerts:manage`, and for each check what reading its results needs |

Checks that you may not read are left out of runs and results, and
`hidden_checks` says how many. All of this is in the activity log.

## How long runs are kept

Forever, unless *Admin → Server settings → Inspection run retention*
(`inspections.retention_days`) says otherwise. A run stores a row per host
and one more per check that did not pass: a daily run on 1,000 hosts with two
such checks each adds about 1.1 million rows a year. Deleting an inspection
deletes its runs. A project has at most 20 inspections.

## API

Under `/api/v1/projects/{project_id}`, described in full in
[swagger.yaml](swagger.yaml):

| Request | |
|---|---|
| `GET /inspections` | With the last run of each |
| `POST /inspections` | `name`, `checks` and optionally `scope` (`tag`, `not_tag`), `schedule` and `only_new_failures` |
| `PATCH /inspections/{id}` | The same fields. `checks`, `scope` and `schedule` are replaced as a whole |
| `DELETE /inspections/{id}` | With its runs |
| `POST /inspections/{id}/run` | Starts a run, rate limited as collections are. 409 while one is running |
| `GET /inspections/{id}/runs` | The latest first, with the number of hosts by result |
| `GET /inspection_runs/{id}` | One run, with what is gone since the one before |
| `GET /inspection_runs/{id}/results` | By host and check; filter by `result`, `check`, `change`, `host_id` and `q` (name of the host) |
| `GET /inspection_runs/{id}/results/export` | All that match, as CSV with a row per finding kept |

```sh
api -X POST "$SERVER/api/v1/projects/$PROJECT/inspections" -d '{
  "name": "Baseline",
  "checks": [{"check": "ssh_logins"}, {"check": "sudo", "severity": "high"},
             {"check": "allowed_ports", "ports": ["22", "443"]}, {"check": "disk"}]}'
```

`api` is the function of [Using the REST API](api.md#first-calls).

The `/notify` WebSocket sends `inspections_changed` with the `project_id`
when an inspection changes and when a run begins or ends.

Over [MCP](mcp.md#tools): `list_inspections`, `list_inspection_runs` and
`list_inspection_results`, read-only.

How it works inside: [design](design/inspections.md).
