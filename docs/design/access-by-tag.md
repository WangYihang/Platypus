# Access to chosen hosts of a project, by tag (#612)

**Status: accepted and built**, for v2.2.0. For users: [only some hosts of a project](../permissions.md#only-some-hosts-of-a-project). It builds on [roles and tokens](access-policies.md). The decisions are at the end.

**In one sentence: when you add a person to a project you can say "only hosts with these tags", and for that person the
other hosts of the project do not exist.**

- One role and one limit for each person and project. A host must have **all** of the tags (`key` or `key=value`, as in the host list).
- A host without the tags is hidden. So is a new host, until somebody tags it.
- Global admins are never limited.
- Somebody in several projects has a limit of their own in each. Lists over all projects join what is visible in each. Access tokens get the limit of their owner.

**What it does not do**

- It is no firewall: from a visible host somebody can still reach a hidden one over the network, by terminal, port forwarding or VPN mode.
- No second role for other hosts, and no "this tag or that one". Give the hosts a common tag instead.
- It does not hide that there is a limit, nor names that people wrote into scripts, notes or files.
- Messages to alert channels are not for one person, so they name every host. Nor do `/metrics`, log forwarding and server backups change.

## One place that filters

1. `authz` turns a caller into a **reach**: for each project everything, or a list of tags. Only `authz` can make one, and an empty one reaches nothing. The server's own work asks for `AllHosts()` by name.
2. **A call that names a host** is decided in `authz.Authorize`, as today. A hidden host gets the same answer as one that does not exist, also by name, in a
   bulk task, and as a host that would make a name ambiguous.
3. **A call about many hosts** passes the reach to storage. Each method there that returns or counts hosts, or rows about hosts, takes it as a required
   argument, so forgetting it does not compile. One function writes the SQL, like `tagFilterSQL` now. Without a limit it adds nothing.
4. **Each operation declares** what it does for a limited person: `host`, `filtered`, `no host data` or `refused`. `define` stops the server at the start without it. An
   operation that says `filtered` and never asked for the reach is refused for limited people. So a forgotten one is closed, not open.

**Permissions about the whole project do not count under a limit**: `projects:settings`, `projects:secrets`, `projects:pki`, `hosts:enroll`,
`inventory:policy`, `alerts:manage`. The UI hides them by itself. Nobody can give a wider limit than their own.

## The test

It extends the matrix test, which already calls every route and MCP tool and fails when a new one has no line:

- One project has a visible and a hidden host. The hidden one has a marker in its name, IDs, addresses and in a row of every table that has hosts.
- Every route, tool and event is called as a limited person. **No marker may appear**, and nothing of the hidden host may change.
- The same calls go to a project in which the hidden host never existed. **The answers must be equal**, which finds wrong counts, page numbers, ETags and error texts.

## Every place that must follow

From the 348 operations of the registry, which REST, CLI, SDK and MCP all go through.

| Place | What a limited person gets |
|---|---|
| 124 operations on one host: details, terminal, command, files, inventory, services, containers, logs, metrics, plugins, upgrade, report, timeline | Hidden host: "not found" |
| Lists, search and exports: hosts, archived, sessions, recordings, transfers, tunnels, jobs, alerts, problems, security findings, vulnerabilities, backups, certificates, SSH keys, command history, logins, environment, inventory changes, activity | Rows of visible hosts. Activity: rows about a visible host, and their own |
| Counts: project list, overview, host summary, status and tag filters with their numbers, places on the map, alerts, sessions, security, vulnerabilities, upgrades, plugin updates, server page | Visible hosts only. ETags and the revision of the host list depend on the limit too |
| Bulk tasks: command, plugins, upgrade, package updates, connection check, tagging | Only on visible hosts. A task shows its visible hosts, with counts to match, and none if it has none. Cancel and retry touch only these |
| "All hosts that need an upgrade", dispatch to sessions, compare hosts, lists of several hosts | The same. The hosts are in the body here, so each needs its own check |
| Scripts | Read and run, on visible hosts. Not save, schedule or delete (question 2). Schedules and running tasks check each host again with the limit of that moment |
| Alerts: rules, mutes, channels | Alerts of visible hosts. Rules and channels: refused. Mutes: for a visible host |
| Inspections | Results of visible hosts, numbers counted again. Starting one: refused, as it covers all |
| Marks for all hosts (expected problem, expected machine, accepted file) | Only on one visible host |
| Answers that name **another** host: topology, relays, clone, conflict, "also seen by", last use of an SSH key, hosts behind an offline one | Left out if hidden; one in between is "another host" |
| Port forwarding, VPN mode | Only through visible hosts. The project's list of targets stays readable |
| Live events (`/notify`): host online, transfer, bulk task | Need the host in the event, so that the hub can ask. Others only say "something changed" |
| Open terminals, transfers, tunnels | End within 15 seconds after a tag or a limit changes, as they do now for a role. Download and preview links work until they expire |
| Project settings, members, tokens for enrolment, secrets, CA, policies | Refused by the permissions above; members can be read |

## Who may change tags

Tags now give access, so a **key that a limit uses is protected**: setting, changing or removing it needs `projects:settings` instead of `hosts:annotate`, also in bulk.
Other keys stay as they are. The dialog says who gains or loses the host.

**Agents and enrolment tokens cannot set tags** today. An agent must never be able to. If enrolment tokens get tags one day,
making one with a protected key needs `projects:settings`.

## Upgrade

Nothing changes until somebody sets a limit. The tags are in a new column of the members, `host_tags` (migration 000139). An older server does not
know it and shows such a member every host, so limits are for when all servers are upgraded. The owner decided against more: there are hardly any users yet.

## Where it differs, and what else was decided

- **The list of alert rules** is refused too, and the list of channels.
- **The host list** of a limited person has a revision (ETag) that also moves when a hidden host changes. It tells that something changed, not what.
- **Machines on the networks**: one is listed if a visible host saw it. If it is a hidden host itself, it reads as one without a host here.
- **An SSH key** that a hidden host has as well: "is also on another host", without a name or a number.
- **Topology and alerts**: "connected through another host". The number of hosts behind an offline one is left out. Stored reports are filtered when somebody reads them.
- **A schedule for all hosts** runs on those that its maker sees at that moment. One for a host that they no longer see is turned off.
- **Retrying** a bulk task can be refused because the same task runs on hidden hosts: this hints that there are some.
- **Members**: somebody with a limit sees that others have one too, but not their tags.
- **The last admin** of a project has no limit, as with the end of an access.

Measured with 10,000 hosts, the fastest of 7 runs in ms, SQLite / PostgreSQL. A tenth of the hosts is visible:

| | No limit | One tag | Two tags |
|---|---|---|---|
| A page of the host list | 6 / 2 | 17 / 4 | 17 / 15 |
| The filters with their numbers | 36 / 17 | 45 / 30 | 47 / 91 |
| Hosts of a project, counted | 7 / 4 | 10 / 3 | 10 / 20 |
| Summary of the hosts | 10 / 6 | 9 / 3 | 9 / 25 |

## Steps

Sizes are estimates, in changed lines without tests.

| | Step | Lines |
|---|---|---|
| 1 | Every operation declares itself; the test with markers, for now with "refused" for all that is not `host` | 700 |
| 2 | Migration, reach, `Authorize`, protected tags, live events. Nothing can set a limit yet | 900 |
| 3 | Storage with the reach: hosts and counts; then sessions, transfers, activity; then alerts and inspections; then inventory and security. Four changes, each opens its operations in the test | 2500 |
| 4 | Bulk tasks, scripts, schedules, topology, answers that name another host | 900 |
| 5 | Members page, user page, tag dialog, guide. **Only now can a limit be set** | 700 |

**Risks.** Step 3 touches nearly all of storage, so it should start when little else is open. The test finds a name in free text only where it put a
marker. Counts for limited people cost one more lookup for each host, measured above.

## Pages

| | |
|---|---|
| Adding a member with a limit (as built) | ![](access-by-tag/1-member-1440.webp) |
| The same on a phone (as built) | ![](access-by-tag/1-member-390.webp) |
| Changing the hosts of a member (as built) | ![](access-by-tag/4-change-1440.webp) |
| The same on a phone (as built) | ![](access-by-tag/4-change-390.webp) |
| The hosts, as Li sees them | ![](access-by-tag/2-hosts-1440.webp) |
| Changing a tag that gives access | ![](access-by-tag/3-tag-1440.webp) |

## Decisions of the owner

All as recommended.

1. **Who may change a tag that gives access?** Chen may edit tags but not members. If Chen puts `role=web` on db-1, Li gets into the database.
   (a) Only `projects:settings`. (b) Everybody with `hosts:annotate`, with a warning. **Recommended: a.** Whoever decides about members decides about this.
2. **May Li write scripts?** Li changes a script that Wang, who is not limited, starts later on all hosts. Li's text then runs on the databases.
   (a) Li reads and runs scripts, but saves none. (b) Li may save scripts, and Wang must look before running. **Recommended: a.** Li can still run any command by hand.
3. **Does Li see that there is a limit?** Without a note Li may report that hosts are missing. (a) The host list says "You see the hosts with
   `role=web`". (b) Nothing is said. **Recommended: a.** It gives away no name and no number.
