# Permissions and roles

Every API call, MCP tool and web UI action is one operation, and each
operation declares the one permission it needs, or none beyond being
signed in (`internal/authz`, `internal/operations`). A user holds a
permission in a project through the role of their membership there.
Three roles are built in; admins can create others and change any
role's permissions under *Admin → Access control*.

- A **global admin** (a user whose own role is `admin`) passes every
  project check, in every project.
- **Server permissions** (`admin:*`, `projects:create`,
  `projects:delete`) are checked against the user's own (global) role,
  not a project role.
- Nobody gives, changes or removes **more than they hold**: a role, the
  password of a user or a user needs every permission of the roles
  involved, in each project concerned. Only a global admin makes or
  changes a global admin.
- **A change to who is an administrator, or to the account of one,** takes a browser session, the
  password of your account again and, if you have a [second
  factor](hardening.md#a-second-factor), a code; a [passkey](passkeys.md) takes the place of both. An administrator is a user
  whose own role is `admin` or has an `admin:` permission. This is about
  giving somebody such a role or taking it away, setting the password of an
  administrator, removing their second factor, deleting them, and adding an
  `admin:` permission to a role that somebody on the server has, or taking one
  out. For the first and for the password, a script can use a
  [command on the server](hardening.md#administrators-from-a-script).
- **The last admin stays.** The last global admin cannot be deleted or get
  another role. A project keeps at least one member with
  `projects:settings`: the last one cannot be removed, get another role or
  be deleted, and their role cannot lose that permission. A member whose
  [access ends](#access-that-ends) or who sees [only some hosts](#only-some-hosts-of-a-project) does not count.
- A **personal access token** can do only what its scopes list, and
  only where its owner's role allows it. It never changes its owner's
  account (password, sessions, tokens, role), a second factor, or who must
  have one, and it changes no administrator. That needs a browser session (403, `session_required`). It can
  only end itself.
- **Backing up the server** [in the web UI](backup.md#in-the-web-ui) is no
  permission that a role can get: it takes a global admin with a browser
  session, who gives the password and the code again, because the file has every secret of the server.
- A refused call answers 403 and names the missing permission
  (`{"error": "...", "code": "forbidden", "permission": "hosts:annotate"}`),
  unless the caller is not in the project at all.

## Built-in roles

As seeded on a new server (`internal/storage/migrations`). A
permission added by an upgrade goes to the roles that could already do
the same thing, so existing roles keep their access. There are three
deliberate exceptions: the viewer tier lost environment values and command
history ([host inventory](host-inventory.md#permissions)), the viewer
role lost [reading files](#reading-files), and only Admin has
[what was typed](terminal.md#what-was-typed) in recordings.

| Permission | Allows | viewer | operator | admin |
|---|---|:-:|:-:|:-:|
| `projects:read` | See a project and its members | ✓ | ✓ | ✓ |
| `hosts:read` | List hosts, read their details, notes and tags, processes, sessions, scan results, the upgrade summary; filter by tag; list tasks (only those of a kind the user may run), [alerts](alerts.md#permissions) and alert rules (only those on data the user may read), [inspections](inspections.md#permissions) and their results; read the [timeline](host-timeline.md#sources) of a host as far as they may read its sources; make a [host report](host-report.md) of what they may see, read those of others [as far as they may see what is in them](host-report.md#who-may-read-a-report), delete their own | ✓ | ✓ | ✓ |
| `files:read` | List, read, preview and download files on hosts, also through MCP and with [`sz`](terminal.md#sending-files-with-rz-and-sz); [what uses the space of a disk](hosts.md#disk-space); the [log of a container](inventory/software.md#container-logs); [search the logs](hosts.md#search-logs) of many hosts; the list of transfers | | ✓ | ✓ |
| `activity:read` | Read the project's activity log, [long commands shortened](#commands-in-the-activity-log) | ✓ | ✓ | ✓ |
| `activity:export` | Download the activity log | ✓ | ✓ | ✓ |
| `recordings:read` | List and play recordings of terminals and [desktops](remote-desktop.md#the-recording), as the screen showed them, and download those of terminals; with `hosts:read`, look on at a [shared terminal](terminal.md#sharing-a-terminal) or [desktop](remote-desktop.md#sharing-a-desktop) | ✓ | ✓ | ✓ |
| `inventory:read` | Environment view with values masked, fleet environment search; SSH audit, autostart and containers with commands masked; credential files, network security, updates, developer tools, Git repositories, services, backups and [known vulnerabilities](inventory/software.md#known-vulnerabilities); [machines on the networks](inventory/network.md#machines-on-the-networks); hardware, serial numbers masked; SSH key search; [compare hosts](inventory/changes.md#comparing-hosts) | ✓ | ✓ | ✓ |
| `hosts:exec` | Open terminals, use [your own SSH tools](ssh-tools.md), also [in containers](inventory/software.md#container-terminal), run commands, start and stop services and [containers](inventory/software.md#container-actions), renew the control proof token of a host, **bulk run a command**, check a connection, [install package updates](inventory/software.md#installing-updates), [add and remove SSH keys](inventory/access.md#adding-and-removing-keys) on many hosts; read, write, run, schedule and delete [scripts](scripts.md); read every bulk command of the project with its output, whoever ran it, cancel and retry it | | ✓ | ✓ |
| `files:write` | Upload, edit, rename, chmod files, also upload with [`rz`](terminal.md#sending-files-with-rz-and-sz) | | ✓ | ✓ |
| `files:delete` | Delete files | | ✓ | ✓ |
| `rpc:invoke` | Bulk sysinfo and [calling a plugin by id and method](#calling-a-plugin-by-id-and-method); cancel resumable jobs; read packages, services and listening ports to compare hosts, and see that comparison; see what a host listens on | | ✓ | ✓ |
| `hosts:scan` | Run security scans and config audits; start [inspections](inspections.md) | | ✓ | ✓ |
| `recordings:manage` | Rename and delete recordings | | ✓ | ✓ |
| `inventory:secrets` | See environment values; commands in the SSH audit, in autostart entries and of containers, and the values of SSH key options; serial numbers and UUIDs, kernel module parameters and the kernel command line in the hardware inventory; commands, key options, serial numbers and the kernel command line in the [changes](inventory/changes.md#changes) of a host; names in failed logins that may be passwords | | ✓ | ✓ |
| `inventory:history` | Read and search command history and the login timeline; when an SSH key was last used; [complete commands](#commands-in-the-activity-log) in the activity log | | ✓ | ✓ |
| `inventory:refresh` | Collect the inventory on demand | | ✓ | ✓ |
| `inventory:accept` | Accept changes of [watched files](inventory/changes.md#file-integrity), so that later scans compare with them; mark [problems](inventory/health.md#problems) and [vulnerabilities](inventory/software.md#known-vulnerabilities) as expected | | ✓ | ✓ |
| `alerts:ack` | Acknowledge, take and mute alerts, comment on them | | ✓ | ✓ |
| `tunnels:open` | [Forward ports](port-forwarding.md) through any host of the project to the targets it allows; by an upgrade, roles you made get it only if they hold all other permissions of admin, and a token needs this scope written in it | | ✓ | ✓ |
| `recordings:read-input` | With `recordings:read`, see in recordings [what was typed](terminal.md#what-was-typed), also passwords; by an upgrade no role you made gets it, and a token needs this scope written in it | | | ✓ |
| `desktops:open` | Open the [remote desktop](remote-desktop.md) of any host of the project, with mouse and keyboard; by an upgrade, roles you made get it only if they hold all other permissions of admin, and a token needs this scope written in it | | | ✓ |
| `alerts:manage` | Change alert rules and [inspections](inspections.md) | | | ✓ |
| `hosts:annotate` | **Edit host notes and tags**, except tags that [give access](#only-some-hosts-of-a-project); mark machines on the networks as expected | | | ✓ |
| `hosts:manage` | Approve, reject, archive, restore, replace and remove hosts, stop their agents | | | ✓ |
| `hosts:upgrade` | **Upgrade agents**, one or in a batch; read every upgrade batch of the project, whoever started it, cancel and retry it | | | ✓ |
| `hosts:enroll` | Issue and revoke enrollment tokens, install links and [join keys](join-key.md); enrollment presets | | | ✓ |
| `hosts:logs` | Read the agent and plugin logs a host forwards | | | ✓ |
| `plugins:read` | List a host's plugins and its plugin compatibility; read how its plugins were installed | | | ✓ |
| `plugins:manage` | **Install** (one host, from files, or in bulk), upgrade, remove, enable and disable plugins; read every bulk install and upgrade of the project, whoever started it, cancel and retry it; refresh the marketplace index | | | ✓ |
| `inventory:policy` | Change the inventory policy and [which files are watched](inventory/changes.md#file-integrity), and the [backup checks](inventory/health.md#backups) | | | ✓ |
| `projects:settings` | Change the project's settings and members, also its [displays](big-screen.md#a-display-on-a-wall) and the switches of remote desktop, port forwarding and [SSH tools](ssh-tools.md#turn-it-off-for-a-project), with their ports and targets (every member may see them); see and end the tunnels of others; [look on at and end](terminal.md#sharing-a-terminal) the terminals and desktops of others | | | ✓ |
| `projects:secrets` | The project's secrets; choose one for a plugin (with `plugins:manage`) | | | ✓ |
| `projects:pki` | The project CA, issued certificates (revoke), the CRL | | | ✓ |
| `projects:create` | Create projects (server permission) | | | ✓ |
| `projects:delete` | Delete projects (server permission) | | | ✓ |
| `admin:users` | Manage users (server permission) | | | ✓ |
| `admin:roles` | Manage roles (server permission) | | | ✓ |
| `admin:settings` | Server-wide settings (server permission) | | | ✓ |

`inventory:refresh` makes the containers collector run `docker`, `podman`
and `crictl` on the host, with fixed arguments that only read. It does not start a
stopped Docker. The caller
cannot choose any of them. What that plugin's capability is worth when the
agent runs as root or is in the `docker` group is in
[Host inventory](inventory/software.md#what-the-collector-may-run).

`enrollment:issue` and `enrollment:revoke` are still seeded (operator
and admin hold them) but no operation checks them; enrollment needs
`hosts:enroll`.

## Reading files

Reading files on hosts starts at operator. An agent often runs as root, so
who may read files may read keys and passwords. A viewer keeps the host
details, alerts and reports, and has no *Files* view and no *Transfers*.

An upgrade to this version takes `files:read` from the built-in viewer role
and changes nothing else:

- **A role you made** keeps `files:read` if it names it, also one that you
  copied from viewer. Look through them under *Admin → Access control*.
- **A token** keeps its scopes. It can still do only what its owner's role
  allows, so a viewer's token that names `files:read` no longer reads
  files; an operator's does.
- To let viewers read files again, give `files:read` back to the role under
  *Admin → Access control*, or better, make a role for those who need it.

## Calling a plugin by id and method

`POST .../agents/bulk/plugin_call` and
[resumable jobs](plugins/RESUMABLE_JOBS.md) with their schedules name a
plugin and a method. They need `rpc:invoke`, which is enough for a plugin
of your own. A method of a system plugin (`com.platypus.sys-*`) also
needs the permission of the matching operation:

| Method | Needs beside `rpc:invoke` |
|---|---|
| `sys-process`: `exec` | `hosts:exec` |
| `sys-systemd-linux`, `sys-services-*`: `unit_action` | `hosts:exec` |
| `sys-files-read`: `list_dir`, `stat` | `files:read` |
| `sys-files-write`: `mkdir`, `chmod`, `rename` | `files:write` |
| `sys-files-write`: `delete` | `files:delete` |
| `sys-security`, `sys-security-windows`: `security_scan`; `sys-config-audit`: `config_audit` | `hosts:scan` |
| `sys-pkg-linux`: `pending_updates` | `inventory:read` |
| `sys-info`, `sys-procs-*`; `list_security_checks`, `list_config_auditors` | `hosts:read` |
| The lists of services, packages, listening ports, connections, disks, mounts, firewall rules, file capabilities and users, cron jobs, scheduled tasks, the system log | nothing more |
| The inventory collectors (`collect_*`), `show_unit`; `sys-files-read`: `hash_files`, `file_contents`, `newest_files`; `sys-pkg-linux`: `changed_files` | refused: the server judges what they return, and the inventory policy masks it; use the operation of that inventory |
| `sys-home-proof`, `sys-cron-reboot-linux` | refused: only the server calls them |
| Any method this server does not know | refused |

In the answers, the commands of cron jobs, scheduled tasks and sudo rules are
masked as in [autostart](inventory/software.md#autostart): in full without
`inventory:secrets`, and by a `masked` policy for everyone. A `masked`
policy also masks secrets in system log messages and in the arguments of the
processes behind listening ports. None of these can run as a job, which would
store the answer unmasked.

The activity row names the plugin and the method. One that runs a
command, controls a service or touches files is recorded as that, for
example `command.exec.bulk`, `service.control.bulk` or
`file.delete.bulk` (without `.bulk` for a job).

## Commands in the activity log

The activity log keeps a command that someone runs through Platypus complete, up to
64 KiB; of a longer one it keeps the start and says how much is missing. A
command can hold a password, so who sees all of it needs `inventory:history`,
as for command history. By default these are operators and admins.

Without it, the log shows the first 256 bytes of the command, 16 arguments
and 64 bytes of each. That is so in the web UI, the
API, downloads and the timeline of a host, and the search does not find what
is not shown. Resumable jobs and schedules that run a command show it
shortened, too. A token needs the scope as well.

- In the API, `full_command` has the complete command if `meta` has it
  shortened. `full_command_hidden` says that there is one you may not see.
- What somebody [searched for in logs](hosts.md#search-logs) is kept and hidden in the same way.
- Events from before v2.0.0 have only the short form.
- The page of a [bulk command](hosts.md#tasks) and of a
  [script](scripts.md) shows all of it to everyone with `hosts:exec`.

## Give someone one project

A new user:

1. Open *Admin → Users* and choose **New user**.
2. Keep **Send an invitation link** and write whom it is for. To choose the
   name and a first password for them, take **Set a password myself**. Leave the
   global role at **Viewer**: by itself it shows no project.
3. Under *Projects* choose **Add project**, then the project and the role
   in it. Repeat for more projects.
4. **Create link**, and send the link to that person. They choose their user
   name and password. The user and all of their projects are saved together, or
   nothing is.

Signed in, they see that project and no other. To change it later, choose
the user's entry in the *Projects* column of the same page.

Someone who has an account already: whoever may change the project's
settings (`projects:settings`) opens *Settings → Members* in the project,
chooses **Add member** and types the exact user name. The project's admin
does not see the server's list of users, so a name that adds nobody gets
no further explanation. After 20 users added or tried by name, one more is
possible each minute, and each try is in the project's activity log.

Both offer every role marked for projects, custom ones too, that holds no
more than you do. A user without a project can sign in and sees none.

## What asks who you are

Giving somebody access lasts longer than your own session. So the page asks for your password, with the code of
your [second factor](hardening.md#a-second-factor), or for a [passkey](passkeys.md), before you

- create a user, or make an invitation or a link for a new password;
- set the password of somebody else, or remove their second factor or passkeys;
- give a user a role with more permissions;
- add a member to a project, or give one a role with more permissions, a later end or other hosts;
- add a permission to a role that exists, or change its [user on the hosts](#a-user-of-the-hosts-for-a-role).

One answer counts for 5 minutes on this page, so you can add several people in a row. Right after signing in it does not
ask. Taking something away does not ask: a smaller role, an earlier end, fewer hosts, removing a member. For a change to
an administrator the page asks each time, also when it takes the rights away.

An access token is not asked, because a program cannot answer. It needs `admin:users`, and it cannot change administrators,
second factors or passkeys. A script that signs in with a password [confirms with one more call](api.md#tokens).

## Access that ends

Access to a project can end by itself, for example that of a contractor. Choose when under
**Access ends**: in *New user*, for each project of an invitation, and when you add a member.
*Settings → Members* shows the end to everybody in the project; **Change end** moves it or
takes it away. A new role keeps the end.

- From that moment the server refuses the member in this project, and their tokens too. Their
  terminals, remote desktops, transfers and tunnels there close within about 15 seconds, and their
  schedules turn off at the next run. The address of a file preview that is open already
  works for up to 5 minutes more.
- **Mails go on**, also after you remove a member: take their address out of the [mail channels](alerts.md#email) of the project.
- The account stays, with its other projects. The activity log of the project has
  `project.member_end`.
- **Nobody gives more time than they have.** Somebody whose own access ends cannot add, change or
  remove a member whose access lasts longer, nor move their own end further away. The
  same holds for the password of such a user and for a role that the project uses.
- A project keeps an admin whose access has no end and who sees all hosts. Without one, no admin
  can be added with an end.
- The role on the server has no end.

## Only some hosts of a project

A member can see only the hosts with certain [tags](hosts.md#notes-and-tags), such as `role=web`.
For them the other hosts of the project do not exist. Choose it under **Hosts they can access**:
in *New user*, for each project of an invitation, and when you add a member. In
*Settings → Members*, **Change hosts** changes it or gives all hosts back. A new role or end keeps it.

- A host must have **all** of the tags. `role` alone is for any value. A host that gets the tags
  later is visible from then on; one without them, also a new one, is not.
- One limit for each member and project. In other projects they see what they see there. Their
  tokens have the same limit.
- What the role allows for the whole project does not count: `projects:settings`,
  `projects:secrets`, `projects:pki`, `hosts:enroll`, `inventory:policy` and `alerts:manage`.
  They read and run [scripts](scripts.md), but save, change and delete none, and start no inspection.
- Lists, numbers, alerts, reports, the activity log and answers of AI clients have only their hosts.
  Above the host list a line says by which tags they see hosts.
- **The tags in a limit give access**, so setting or removing one needs `projects:settings`, not only
  `hosts:annotate`. Before the change, the page says who gets the host and who loses it. What
  somebody has open on a host they lose closes within about 15 seconds; the link of a download or a preview
  works until it expires.
- A project keeps an admin who sees all hosts. Global admins always do.

It is no firewall: from a host that they see, somebody can still reach another one over the
network. Messages to [alert channels](alerts.md) name every host. Names that people wrote
into scripts and notes stay readable.

In the API, `host_tags` of `POST /api/v1/projects/{pid}/members` sets the limit and `all_hosts` takes it away:

```bash
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"username": "li", "role": "operator", "host_tags": ["role=web"]}' \
  https://platypus.example.com/api/v1/projects/$PROJECT/members
```

## Links to join and for a new password

A link to join comes from **New user**, one for a forgotten password from
**Reset password** in the same list (`admin:users`).

- **Whoever has the link can use it.** Send it only to the person it is for. Before you
  make one for a password, make sure who asks. The link is shown once; the server
  keeps only a hash of it.
- It **works once**: an invitation for 7 days, a link for a password for 24 hours. A new
  link for the password of a user replaces the one before, and so does a new password.
- **It gives what you could give yourself**, and this is checked again when it is
  used. If you have lost a right that it needs by then, or a role or project in it
  is gone or now makes an administrator, it does not work. *Links not used yet*
  below the list of users says so. There you can also **take back** a link.
- When an administrator resets your password, the links that you made stop working, like your
  tokens.
- **No invitation makes an administrator.** Invite first, then change the role. A link for
  the password of an administrator takes your own password and code when you make it.
- **A second factor stays.** After a new password, signing in still takes the code. The
  new password ends the sessions and tokens of the user.
- Who made, took back or used a link, and when, is in the activity log. The column *Joined* in the
  list of users says who joined with a link, and who made it.
- A new user name cannot differ from another one only in upper and lower case. Users who have such
  names already keep them.

## Delete a user

**Delete** in the list of users (`admin:users`) ends all access of somebody for good. To take only
one project away, remove the member there.

- Password, second factor, sessions, tokens, memberships, links of displays and the invitations
  that they made are gone. What they have open closes at once: terminals, remote desktops, tunnels, SSH and
  transfers.
- **The name stays in the history**: the activity log, tasks, recordings and comments show it as
  *ada (deleted)*. It cannot be erased from there.
- The user name is free at once. Somebody new with the same name gets nothing of the one before, and the
  history tells the two apart. In the API and in messages a deleted person is
  `ada (deleted 1f3a9c2b)`; the activity log can be filtered by this whole name.
- [Scripts](scripts.md) and rules stay. The schedule of a script that they saved last stops at its next run,
  and an alert says so: save the script yourself to start it again.
- [Join keys](join-key.md) and enrollment tokens that they made stay valid. Revoke those that are no
  longer needed, as the person may have a copy.
- **Mails go on**: take their address out of the [mail channels](alerts.md#email).
- The last global admin, and somebody who is the last admin of a project, cannot be deleted. Make
  somebody else an admin first.

## A user of the hosts for a role

An agent often runs as root, and so does what people run through it. A role in
projects can name a user of the hosts instead, such as `deploy`: *Admin → Access
control*, the role, *User of the hosts*. Whatever people with the role run on a
host then runs as this user, or not at all.

- **As the user**: terminals, also in a container; [your own SSH tools](ssh-tools.md); commands; scripts, also on a
  schedule (the user of whoever saved it last); start, stop, restart and logs of
  containers. An update of packages says that it needs root.
- **Files on Linux, as the user**: list, read, download, upload, edit, rename and
  delete what the user may, also with `platypus cp` and MCP. New files belong to the user.
- **Refused**: files on macOS and BSD (`sz` and `rz` in a terminal work there);
  what changed in watched files, and the space on a disk; services; SSH keys and files to many hosts; the search in logs; saving scripts; plugin methods that do such things, the system log, and calls
  of plugins that are not system plugins.
  `sudo systemctl` in a terminal works if the host allows it.
- **As without it**: port forwarding, VPN mode, remote desktops, reports, the
  inventory and alerts. Global admins too: their own role counts.

Platypus does not create the user. A host that does not have it refuses, and never
uses root instead. So do a host whose agent does not run as root, one with Windows,
and one whose agent is older than v2.2.0: upgrade it first. Hosts with LDAP or
the like find their users if `getent` does.

The role is only as strong as the user. Somebody who may run any command with
`sudo`, or is in the group `docker`, can still become root. The role does not hide
what the agent collects either: that is what the `inventory:*` permissions are for.

When a role gets another user, open terminals of its people end within 15
seconds, and tasks that they started go to no more hosts. The activity log,
recordings and tasks say as which user something ran.

Upgrade every server to v2.2.0 before a role names a user. Until then do not
change such a role on an older server: it does not know the user, and its people
would run commands there as root.

## Roles as JSON

A role can be written as a document, to keep it in Git or to copy it to
another server. The page of a role shows it under *JSON*, where you can also
paste one:

```json
{
  "version": 1,
  "kind": "role",
  "slug": "deployer",
  "name": "Deployer",
  "is_global": false,
  "is_project": true,
  "permissions": ["files:*", "hosts:read", "projects:read"]
}
```

`POST /api/v1/admin/roles` takes it for a new role and
`PUT /api/v1/admin/roles/{slug}` for a change. The rules are those of the web UI:
it takes `admin:roles`, and you cannot give a permission that you do not hold. How
to check a document first, and what `files:*` means, is in the
[API guide](api.md#tokens-for-chosen-projects). The document only allows: to
forbid something, leave it out. `"host_user": "deploy"` names the
[user of the hosts](#a-user-of-the-hosts-for-a-role); only a document can.

## Where they are described

- Host notes, tags and the bulk actions: [hosts](hosts.md); who may
  read, cancel and retry them: [tasks](hosts.md#tasks).
- The `inventory:*` permissions, the inventory policy and redaction:
  [host inventory](host-inventory.md#permissions).
- Alerts and their rules: [alerts](alerts.md#permissions).
- Plugin installs: [plugins/USERS.md](plugins/USERS.md).
- Token scopes over MCP: [MCP](mcp.md#what-an-agent-may-do).
