# Keep a file or an SSH key the same on a group of hosts (#668)

**Status: accepted, for v2.4.0, not built.** It builds on [files and keys on many hosts](many-hosts.md). The decisions are at the end.

**In one sentence: "all hosts with `role=web` have this `nginx.conf`" is saved once; Platypus looks every hour, shows which host differs and
how, and changes nothing until somebody says so.**

It takes one idea from Kubernetes, to describe the state and not the action, for two things only: files and SSH keys. No packages, services or
users, and no language.

## 1. What is stored

| | |
| --- | --- |
| `kept`, one row for each file or key | Path, owner and mode if given, or the key and its user; hosts (a tag as in scripts, or a fixed list); put back automatically or not; who saved it last; revision |
| `kept_hosts`, one row for each of its hosts | State, since when, last look, keyed hash of what was there and of what the host last had right, automatic writes of the last 24 hours |
| The content | Encrypted like a [sent file](many-hosts.md#3-files), with a key of its own. **Only the present version**, until 7 days after somebody stops keeping it. It counts against the 1 GiB of the project |

One migration with these two tables; its number is to be agreed. At most 50 files and keys for a project and **16 MiB** for a file, since the
plugin reads no further. A path with `*` or `?` is refused, as the plugin takes it for a pattern.

The states: **same**, **differs**, **missing**, **older version** (what we wrote before the last change), **not checked** (offline, unreadable, folder
missing), **rewritten again and again**.

## 2. How a host is checked

**Without a new agent and without a signature.** `hash_files`, the method of `sys-files-read` behind [watched files](file-integrity.md), already
takes a list of paths and answers with checksum, owner and mode. The check is one more kind in the hourly collection, which brings the spreading
over the hour, the waiting after a failure and the run when a host connects.

- It is a call of its own, not an entry among the watched files: those have their own question (did somebody accept this change?), keep contents, and need another permission.
- **Watched files still report** a kept file that they cover, such as `/etc/sudoers`. Otherwise whoever may write files could silence that alert by keeping the file.
- Owner and mode count only if they were given. A host tells the number of the owner when the file is written.
- **SSH keys cost no call**: the hourly SSH audit has stored them. Missing means the key is not at that user. Changed options of a key are not noticed.
- After each write, and with *Check now*, the host is looked at at once. A tag added later counts from the next check, within the hour.

| Cost for 500 hosts | |
| --- | --- |
| Calls | One for each host and hour, whatever the number of files (more above 64 MiB together): one every 7 seconds |
| Time, measured on one container with the collection of watched files | 50 files of 8 KB: 0.5 s. One file of 16 MB: 0.8 s |
| Database | One time stamp for each host and hour; a row changes only when a state does |

To be measured before it is built: 500 hosts at once on both databases.

## 3. What happens when a host differs

| A host | By default | With *put back automatically* |
| --- | --- | --- |
| has another content | shown | put back, if this host had the present version before |
| lost the file | shown | the same |
| **joined the group** and has no such file | gets it | gets it |
| joined and has another one | shown | shown |
| was offline during a new version | shown as *older version* | shown |
| **lost the tag**, or was archived | leaves the list; the file stays | the same |

So automatic writing only repeats what was on that host before; everything else waits for a person. A folder that does not exist is not made.

**A person has three choices**: *put it back* on this host; *use this version* for all; *stop keeping it*, for the whole file. To take out one
host, change its tag.

**Every write is a bulk task** of the kinds that exist, marked with the kept file: 5 hosts at a time, stop after the first failure, the old file
in `.platypus`, *Restore*, activity log. *Restore* also
forgets that the host had the present version, so it is not put back automatically.

**A wrong version.** Copying a broken `nginx.conf` succeeds, so stopping after a failure does not help here. A new version therefore goes to
**one host first**, and to the others when somebody presses *Send to the other 9*. The person chooses that host; one that is online
and had the present version is preselected. Automatic writing never spreads a new version.

**A change by hand at the same moment.** A write names the checksum that the check, or the person, saw. If the file is another one by then,
nothing is written and the next check shows it. The last moment before the rename is covered by the upload, as today (`target_changed`).

**Another tool writes the same file** (Ansible, cloud-init, a package). After 3 automatic writes on a host in 24 hours it stops there, the
state is *rewritten again and again*, and the alert says so. It goes on when a person puts the file back.

**Two rules for one path.** Saving is refused if a host is in both now, and names it. If a tag brings a host into both later, the rule that had it
first keeps it; the other shows *already kept by …* there and writes nothing. The database allows one rule for each host and path.

## 4. Who sees it, and whose right counts

No new permission.

| | File | SSH key |
| --- | --- | --- |
| See the list and the states | `files:read` | `inventory:read` |
| See the content or the difference | `files:read` | |
| Save, put back, use another version, stop | `files:write`; *use this version* needs `files:read` too | `hosts:exec` |

**A secret in a file.** The version of a host is never stored: its lines are read from the host when somebody opens the difference, up to 256 KB,
and each look is in the activity log. If the host is offline, the page only says that it differs. Of password files and private keys no lines are
shown, as with watched files. The stored hashes are keyed, so nobody can guess a short password from the database. Alerts and the log name the path, never the content.

**Writing runs with the right of whoever saved it last**, asked again before each write, as schedules do. When that person has left or lost the
right, **writing stops and checking goes on**; one alert says it. Somebody with the right presses *Take over*. Checking needs nobody's
right: it is a collection of the server and stores no content.

**Access by tag (#612).** Somebody with a limit sees kept files with their visible hosts only, with counts to match, and can put them back there. Saving
is refused, as for scripts, because it also decides about hosts they do not see. Whoever sets a tag brings a host into the group: the tag dialog
says how many files will be kept there. Setting tags is for admins today.

**A role that names a user (#618).** Refused, as sending files and keys is: both write as root.

## 5. One alert

`kept_differs`, medium, **one for each file or key, not for each host**: "`/etc/nginx/nginx.conf` differs on 3 of 10 hosts: web-03, web-05, web-09". It is
built like *Scheduled script failed*, which is about no host either. Another host raises its count and sends no second message. It ends when no host
differs. *Older version* and *not checked* do not alert; an offline host has an alert of its own.

## 6. Not in the first version

Windows and macOS; files over 16 MiB; folders; templates and values for each host; a command after the file; several versions to go back to; keys that
must **not** be there; checking more often than the hourly collection; MCP.

## Drawings

Made with the real components and sample data.

| | 1440 | 390 |
| --- | --- | --- |
| Keep a file while sending it | ![](keep-files/1-send-1440.webp) | |
| What is kept, with its state | ![](keep-files/2-list-1440.webp) | |
| One file: the difference and the three choices | ![](keep-files/3-file-1440.webp) | ![](keep-files/3-file-390.webp) |

## Decisions

All as recommended: 1 by the owner, who also accepted the whole as drawn; the others by the lead.

1. **A new version goes to one host first and waits.** Example: an `nginx.conf` with a missing `;` lands on web-01, nginx refuses it there, and the
   other 9 hosts still have the old one. Cost: one more click for each new version.
2. **When the person who saved a kept file leaves, checking goes on and only writing stops.** Example: Li leaves; next week web-03 is edited and the
   alert still comes, but nothing is put back until Chen takes over. Cost: a rule can stay without an owner until somebody looks.
3. **The kept versions are in the backup of the server**, encrypted as they are stored. Example: after a restore, web-03 can be put back at once. Cost: a
   backup grows by at most 1 GiB for each project. Files sent once stay out, as today. With S3 the backup never has the bucket, so there it needs
   versions or a copy of its own.
4. **"This key must not be there" comes later.** Example: Alice left and an old Ansible run brings her key back. The alert *New SSH key* reports that
   today, and *Remove* takes it away. It would be a second meaning for every state and button, and raise the question of the last way in for automatic removal.
