# A display on the wall (#676)

**Status: accepted** for v2.3.0, with the [decisions](#decisions) below. The guide is [The big screen](../big-screen.md).

**In one sentence: the big screen takes turns between map, alerts and usage, and a display on a wall opens it with a link of its own,
which can read these numbers of one project and nothing else.**

A display runs for months and nobody sits in front of it. So it must not be signed in as a person, and a screen that stands still
must never look healthy.

## Two ways to open it

| | Who | What they see |
|---|---|---|
| *Big screen* on the project overview | somebody who is signed in | what they may see, with a [limit by tag](access-by-tag.md) too. It ends with their session |
| A link for a display | whoever has the link | the same page, with the names of hosts only if the link says so |

Both read the same answer. Only the way in differs.

## The link

- **Made** in *Settings → Displays* with a name ("Hall, ground floor"), names of hosts on or off, and if wanted the addresses it may be used from, as for access tokens.
  It needs `projects:settings` and a session; an access token cannot make one. Somebody with a limit by tag does not have that permission, so a display never shows less or more than its list says.
- **Shown once.** The table has only the SHA-256 of the secret, as for [invitations](invite-and-end.md#links). Unlike those it works more than once: a display that
  restarts opens its start page again.
- **The address** is `/display#<secret>`. A browser sends nothing after `#`, so it is in no access log. The page takes it out of the address bar, where a visitor could
  photograph it, keeps it in the browser's storage, as the web UI keeps a session, and sends it as a bearer token: for the tab, as two tabs may show two projects, and for the next start of the browser. A session in the same browser is not used.
- **Listed** with name, maker, date, last use (written at most once an hour) and the address of that use. A project has at most 20.
- **Withdrawn** there. Making and withdrawing are in the activity; reading is not.

## What it may read

One route, `GET /api/v1/display`, and nothing else. The secret is a kind of token of its own (`pdl_`), and the check in front of every other route,
the MCP server and the live events refuses that kind. A test calls every route with it, as the one for limits by tag does.

| In the answer | Not in the answer |
|---|---|
| Name of the project, time and version of the server | IP addresses, IDs, tags, versions of hosts |
| Hosts online and offline; for each place its name, hosts, offline, open alerts | Names of people, commands, sessions, activity |
| Open alerts: number by severity; the 6 worst with kind, age and place, and the percentage of one about usage | Titles of alerts: they can have paths, addresses and account names |
| CPU, memory and disk: the 5 highest each, and the last hour of the average | Notes, files, findings, data of each host over time, anything else |
| Names of hosts, only if the link says so. Without them alerts have the place, and usage the number of hosts over 80% and 90% | |

- It is a list of what goes in, written by hand, not an ordinary answer with fields taken out. A new field elsewhere does not arrive here by itself.
- Names are left out by the server, not hidden by the page.
- The number of queries does not depend on the number of hosts. Measured on 4 cores (`BenchmarkDisplay`): with a new minute of the average, so once a minute, and else, at most
  each 10 seconds:

  | Hosts | SQLite | PostgreSQL |
  |---|---|---|
  | 1,000 | 62 ms, else 22 ms | 69 ms, else 23 ms |
  | 5,000 | 279 ms, else 94 ms | 446 ms, else 104 ms |

## Asking, and the limit

- The page asks every 15 seconds. There is no WebSocket, so each request checks the link again, and a withdrawn one ends within 15 seconds.
- A replica keeps the numbers of a project for 10 seconds, never the check. Ten displays then cost about as much as one.
- 30 requests a minute for each link, then `429`. A wrong secret has none and always gets `display_ended`: it is too long to guess (100 random bits), and a display whose link has ended must hear that and clear its screen, whatever else asks from the same address.

## When something ends

| What happens | The display |
|---|---|
| The link is withdrawn, or the project deleted (its links go with it) | clears all numbers and the secret, and says "This display no longer has access. An administrator can make a new link." Not why, and not for which project |
| The maker loses the right, or is deleted | the same. Their links are deleted with the change: a removal, another role, a role that gives less, a limit by tag, an end that has passed. So a link stays ended if they get the access back. Each request loads the maker as they are now, too |
| The maker's password is reset, or they change it and revoke their access tokens too | their links are deleted, as with invitations |
| A backup is restored | all links are deleted: one withdrawn since then would work again |
| The server does not answer | after 45 seconds: a bar over the whole width, "No connection since 14:26", and the old numbers grey. It goes on asking, at growing intervals up to a minute |
| Agents report nothing, but the server answers | hosts are offline, as everywhere |

Only an answer with the code `display_ended` ends the display, also for a link that never was. Any other error, such as the page of a proxy or a `404` from a replica that is not upgraded yet, counts as no
connection. Otherwise an upgrade would empty every wall.

## Running for months

- **After an update** the answer has another version. The page loads itself again within a minute, at a random moment, and only once the server answers. At most
  once in 10 minutes, so two versions behind a balancer cause no loop. It also does so once a day at night, against memory that a browser does not give back.
  The page of somebody who is signed in does not: a reload leaves the full screen, and nobody may be there to bring it back.
- **Time** is that of the server, in the time zone of the display.
- **Burn-in:** the view changes every 20 seconds, the background is dark, nothing large is bright, and the parts that are always there move by a few pixels every few minutes.
  This lessens it. A display that shows nothing at night is better still: use its timer.
- **Sleep:** the page asks the browser to keep the display on. This works only over HTTPS; else set it in the system.
- **Browsers:** the current Chrome, Edge, Firefox and Safari. The browser built into a television is often years old: the page then says that it is too old, in plain HTML.
  A small computer with a browser in kiosk mode is the supported way.
- **CSP:** no change. The page has only scripts, styles and data of the server, and the map asks nobody else. `frame-ancestors 'none'` stays, so software for
  signage has to open the address as a page, not in a frame.

## Storage and upgrade

- One table, `displays`: id, project (deleted with it), hash, name, names of hosts on or off, addresses, maker, created, last use and its address. Migration 000150, as other work for v2.3.0 has 000141 to 000149; whoever merges it may give it the next free number.
- Nothing changes until somebody makes a link. After going back to an older release, links do nothing.

## Not in the first version

- The topology. From some metres its cards are too small to read, and without names they say nothing.
- A display for several projects, a choice of views or their time for each link, a logo or own text, light colours, sound, controlling a display from afar.

## For the review

The secret in a log, in the activity or on the wall; another route that takes it; an address or a name in the answer; a wall that
looks healthy without a connection; a loop of reloads.

## Decisions

1. **Names of hosts** are chosen for each link, and off at first. A visitor who reads `fin-db-01` and "disk full" learns something; a team that has to act needs the name.
2. **The link ends with its maker**, as invitations and schedules do. Whoever removes a member, lowers their role or limits them to some hosts is told before which displays go dark. Otherwise somebody who left could still
   have the link. A new one takes a minute, though somebody must go to the display.
3. **No fixed end, but one after 90 days without use.** A forgotten display ends, and one in use does not go dark on a day that nobody expects.
