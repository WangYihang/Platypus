# Scripts

A saved script is written once and run again: by hand, or by itself every day
or week. You say on which hosts it runs, with which interpreter and for how
long at most. Scripts are under **Activity → Scripts**, for those with
`hosts:exec` (operators and admins), and in the [API](#api).

**A script runs with the rights of the agent, often root, on every host you
choose.** Who may run commands may also change every script of the project.

## Write a script

| Field | |
|---|---|
| Name | Unique in the project |
| Text | Up to 64 KiB, for PowerShell up to 12,000 characters |
| Interpreter | `bash`, `sh`, `python3` or `powershell`. It has to be on the host. PowerShell scripts run on Windows only, the others everywhere else |
| Time limit | For each host, 5 minutes unless you change it, at most 60. The script is ended then |
| Hosts | All, or those with or without a [tag](hosts.md#notes-and-tags). The form shows how many that are now; each run looks again |
| Schedule | None, or a day, time and time zone |

- **Do not write passwords into a script.** While it runs, its text is in the
  list of processes of the host. The [activity log](permissions.md#commands-in-the-activity-log)
  keeps it as well. Read secrets from a file on the host.
- `bash` goes on after a command that failed. Begin with `set -euo pipefail`
  so that the run fails there.
- When somebody else saves the script while you edit it, your change is not
  saved over theirs. Copy yours and open the script again.
- The server keeps the text encrypted with its
  [KEK](configuration.md#the-ca-key-encryption-key). Without one there are no scripts.

## Ready-made scripts

**Ready-made scripts** has ten for common work: find large files, check certificates,
clean old logs, downloaded packages and Docker, install common tools or Docker, set up daily
security updates, add a user or swap. **Add** makes a copy in the project, which is yours
to change and run. An upgrade of the server does not change copies.

- Each says what it changes and on which systems it was tried. They were tried as root in containers.
- **What deletes only shows it at first.** Run it, read the output, then change
  `DELETE=no` to `DELETE=yes` in its first lines.
- What can be set is in the first lines as well, for example the days or the size.
- They need only `sh`. On a system that a script does not know, it changes nothing and fails.

## Run it

**Run now…** shows the hosts and asks for their number. It runs the text
that you see: if somebody changed it meanwhile, nothing starts. To run a script on
other hosts, tick them in the list of hosts, choose **Run command…** and then
the script.

A run is a [bulk task](hosts.md#bulk-tasks): it goes on without the page, keeps
the first 16 KiB of what each host prints, and can be cancelled and retried.
A retry runs the text of that run, not the present one.

## Schedule

- A scheduled run has **the present right of who saved the script last**. The
  page names them. When they lose `hosts:exec` in the project, or are deleted, the
  schedule stops, and [an alert](alerts.md#rules) says so. Whoever saves the script
  again starts it with their own right.
- **A host that is offline at that time is left out** and does not run it later.
- If the run before has not ended, the new one is left out. The page
  says so.
- If the server was down, it makes up for a run up to an hour late, once. A
  run that is later than that is left out.
- When the clocks change, a time that does not exist that day moves by the
  change, and one that comes twice counts once.
- The last 30 scheduled runs of a script are kept. Runs by hand are kept as
  other tasks are.

When a scheduled run fails on a host, or nobody knows how it ended there, the rule
**Scheduled script failed** opens [an alert](alerts.md#rules), one for each script. It ends with
the next scheduled run without failures.

## What is recorded

The activity log has every run with its full text, also the scheduled ones, and
every change of a script with the text it got. So it also has the earlier
texts; there is no other list of versions. Who may see complete texts is in
[Commands in the activity log](permissions.md#commands-in-the-activity-log).

Deleting a script leaves its runs among the tasks. A project has at most 200
scripts. AI agents cannot see or run scripts ([MCP](mcp.md)).

## API

Under `/api/v1/projects/{project_id}`, described in full in
[swagger.yaml](swagger.yaml):

| Request | |
|---|---|
| `GET /scripts` | Without the texts, with the last run of each |
| `POST /scripts` | `name`, `text`, `interpreter`, and optionally `timeout_sec`, `scope` (`tag`, `not_tag`) and `schedule` (`every`, `weekday`, `at`, `time_zone`) |
| `GET /scripts/{id}` | With the text |
| `PATCH /scripts/{id}` | The same fields and the `revision` you read. 409 if it is no longer the present one |
| `DELETE /scripts/{id}` | Keeps its runs |
| `POST /scripts/{id}/run` | Starts a bulk task on the hosts of the script, or on `agent_ids`. With `revision` only if that is the present one |
| `GET /ready_scripts` | The ready-made scripts with their texts, in English and Chinese. `POST /scripts` makes the copy |
| `GET /script_hosts` | How many hosts `interpreter`, `tag` and `not_tag` match, and how many are left out for their system |
| `GET /bulk_tasks?script_id={id}` | The runs of a script |

```sh
api -X POST "$SERVER/api/v1/projects/$PROJECT/scripts" -d '{
  "name": "Clean old logs", "interpreter": "bash", "scope": {"tag": "web"},
  "text": "set -euo pipefail\nfind /var/log/app -name \"*.gz\" -mtime +14 -delete\n",
  "schedule": {"every": "day", "at": "03:00", "time_zone": "Europe/Berlin"}}'
```

`api` is the function from [the REST API](api.md#first-calls).
