# Host timeline

The timeline of a host answers one question: what happened on it, and around
that time (#468)? It lists by time what the server has from several sources,
the newest first. It keeps nothing of its own: what a source no longer has, the
timeline does not show.

![Timeline of a host: today's logins, commands, changes and alerts under each other, with a row of failed logins open](screenshots/host-timeline.webp)

## On the host page

**Timeline** lists the events by day. A row opens the details, and has links to
the page of its source and to *What happened around this time*: one hour before
to one hour after. Alerts and *Logins* have that link too.

- **Failed logins** are left out until you tick them.
- Repeated events share a row: failed logins from one address, the same command
  again, an agent that reconnected. The row opens to list them. Of failed logins
  it counts the attempts, as the alerts do, not every line that sshd and PAM wrote.
- **Changes** and the **sessions** of the agent have no page of their own: choose
  the source. The number beside *Timeline* counts the live sessions and opens
  their list. Under *Filter* are the area and the type of a change.
- Days and times are those of your browser.
- Below the list it says how far back each source goes, which changes are not
  collected yet, and what you do not see because you lack a permission.
- A search looks at 30 days; *Search 30 days more* goes further back.

## Sources

| Source | What | Time | Permission |
|---|---|---|---|
| `changes` | What [appeared, went or changed](inventory/changes.md#changes) between two collections | when it was seen; it happened before, but after the collection before | `inventory:read` |
| `logins` | Logins and logouts, `sudo`, `su`, start and shutdown, from the [login timeline](inventory/access.md#login-timeline) | the host's clock | `inventory:history` |
| `failed_logins` | Failed logins. Only when you ask for them: a host on the internet has thousands a day | the host's clock | `inventory:history` |
| `commands` | The [command history](inventory/environment.md#environment) | when it was run, by the host's clock; else when it was first seen | `inventory:history` |
| `connections` | The agent of the host connected, or was disconnected | the server's clock | `hosts:read` |
| `alerts` | [Alerts](alerts.md), when they opened | the server's clock | `hosts:read`, and [what the alert is about](alerts.md#permissions) |
| `platypus` | What people did to the host through Platypus: terminals, commands, files, upgrades. Also how the server installed or upgraded the host's plugins: one entry each time, and one for each plugin that failed. Not which pages they looked at. Long commands are [shortened](permissions.md#commands-in-the-activity-log) without `inventory:history` | the server's clock | `activity:read` |

You see the sources you may read. The answer names the others and the
permission each needs. Rows are masked as in the source's own list.

## What to know about times

- `time` is `occurred` when `at_us` is when it happened, and `seen` when it is
  when a collection first saw it. Bash keeps no time of a command unless
  `HISTTIMEFORMAT` is set.
- Of the commands without a time, those of the oldest collection that is still
  kept are left out: they can be of any age. `undated_until_unix` says up to
  when. The command history has them.
- `clock` says whose clock it is. A host's can be wrong. What it dates more
  than 5 minutes into the future is not listed but counted in `ahead`; a later
  `until` lists it.
- What is collected later appears at its own time, also before events you have
  already read.
- What was done under an earlier agent ID of the host is not found.

## API

| Route | MCP tool | Permission |
|---|---|---|
| `GET /projects/{pid}/hosts/{hid}/timeline` | `list_host_timeline` | `hosts:read`, and that of each source |

| Parameter | |
|---|---|
| `source` | Only these sources, repeated for several. One you may not read is refused |
| `severity` | `critical`, `high`, `medium`, `low`, `info`. Leaves only changes and alerts |
| `kind`, `change` | As in the [changes](inventory/changes.md#changes). Leaves only changes. In the MCP tool `change_kinds`, `changes` |
| `user` | Exact name: the account of a login or command, the owner of a changed item, or a Platypus user. Leaves out connections and alerts |
| `q` | Part of a title, path, command, name or address, in upper or lower case. Looks at 30 days unless `since` is given: no index serves a search |
| `since`, `until` | From, and before, a time in Unix seconds |
| `limit`, `cursor` | 50 events by default, at most 200 |

What happened in the hour around a time:

```sh
curl -H "Authorization: Bearer $TOKEN" \
  "$SERVER/api/v1/projects/$PID/hosts/$HID/timeline?since=$((T - 3600))&until=$((T + 3600))"
```

A view is in the activity log as `timeline.view`, with the
sources it read and whether something was searched for, but not what: that may
be a password.

Why it is made this way: [design](design/host-timeline.md).
