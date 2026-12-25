# Resumable upload (#565)

**Status: accepted.** The owner took all seven [decisions](#decisions) as
recommended. All four steps are built. How to use it: [Transfers](../transfers.md).

An upload is one request today. This design sends a file in parts of
8 MiB, straight to a temporary file on the target host. The server keeps
no contents of such an upload, only how far it is; it does keep a file for
[many hosts](#later-one-file-to-many-hosts), for 7 days. The file gets its
name when all parts are there and the checksum is right.

* [What exists](#what-exists)
* [Where the parts are kept](#where-the-parts-are-kept)
* [Agent code or plugin](#agent-code-or-plugin)
* [Protocol](#protocol)
* [The same file after a reload](#the-same-file-after-a-reload)
* [Getting the final name](#getting-the-final-name)
* [Permission, limits, clean-up](#permission-limits-clean-up)
* [One entry, and the UI](#one-entry-and-the-ui)
* [Older agents](#older-agents)
* [Archive downloads](#archive-downloads)
* [Later: one file to many hosts](#later-one-file-to-many-hosts)
* [Database and routes](#database-and-routes)
* [Steps and tests](#steps-and-tests)
* [Decisions](#decisions)
* [Measured and assumed](#measured-and-assumed)

## What exists

As it was when this was designed. #567 has since repaired the two rows on
`append` and on 11 MiB, see [older agents](#older-agents).

| Fact | Where | Consequence |
|---|---|---|
| The bytes go browser → server → agent and are never stored on the server. The docs promise this | `handler_file_upload_v2.go`, [object storage](../object-storage.md) | Keep it |
| The target is emptied first, then written in place | `sys-files-write`, `write()` | A broken upload leaves half a file, and the old one is lost |
| `append` writes from byte 0, not at the end (measured) | same | A part cannot be added with today's plugin. The Upload button and the editor send pieces of 256 KiB this way, so they damage larger files |
| One stream over about 11 MiB fails: the plugin runs out of memory (measured) | same, `max_memory_mb: 16` | Large uploads do not work at all today |
| `internal/resumable` runs plugin jobs in segments. A segment returns the whole result so far, and the server starts the next one | `internal/resumable` | Not usable: here the browser holds the data. Its check for an agent feature is reused |
| Downloads answer `Range` requests | `handler_file_archive_v2_range.go` | Reading only. Nothing to reuse for writing |
| Transfer rows, progress events, cancel on any replica, one activity row at the end | `file_transfers`, `transfer.cancel`, `TransferAudit` | All reused |

## Where the parts are kept

| | Server disk | Object store | **Temporary file on the host** |
|---|---|---|---|
| Contents on the server | Yes, until sent on | Yes, until sent on | **None** |
| Disk for a 10 GB file | 10 GB on the server and 10 GB on the host | The same, in the store | **10 GB on the host** |
| Large files | Two trips, one after the other. The second must be resumable too | The same | **One trip** |
| Server restart | Parts stay if the disk does | Parts stay | **Parts stay; the position is in the database** |
| Several replicas | Every part must reach the same replica | Works | **Works: a part goes to the agent through any replica** |
| Agent offline half way | The upload to the server goes on | The same | **The upload waits, and goes on when the agent is back** |
| Clean-up | On the server | In the store | **On the host, by the agent** |

**Recommendation: the temporary file on the host.** Its one drawback is
that the host must be online while you upload. That is so today.

## Agent code or plugin

Something on the host must change, because `append` does not work.

| | Changed plugin | **Go code in the agent** |
|---|---|---|
| Owner must sign | The plugin, by hand | **Nothing extra; the agent release as always** |
| Reaches the hosts | On the next connect, after a server upgrade | **With an agent upgrade (a bulk task)** |
| Keep the owner of a replaced file | Not possible: plugins have no `chown` | **Yes** |
| Flush to disk, free space, checksum on the host | Needs new host functions, so an agent upgrade too | **Yes** |
| Speed, measured | 7 to 9 MB/s | **630 to 740 MB/s, with a flush every 8 MiB** |

This design therefore needs neither `append` nor long streams from the
plugin. Both were repaired separately, as bugs (#567); that helps the
single request, which stays for older agents, but is no condition here.

**Recommendation: the agent.** This is an exception: since the plugins
came, no file stream is served by Go code. To keep the boundary, the
code sits beside the host functions in `internal/agent/plugin` and works
only while `sys-files-write` is installed, enabled and has `fs.write`.
It uses the same path check. Disable the plugin and uploads stop, as now.

## Protocol

| | State in December 2026 | For us |
|---|---|---|
| [tus 1.0](https://tus.io/protocols/resumable-upload) | Stable since 2016. [tusd](https://github.com/tus/tusd/releases) 2.10.4 and [tus-js-client](https://github.com/tus/tus-js-client/releases) 4.3.1 | Two dependencies. Permission, target conflict, final check and the agent as storage would still be ours |
| [HTTP resumable upload](https://datatracker.ietf.org/doc/draft-ietf-httpbis-resumable-upload/) | Draft 16 of 22 November 2026, in working group last call, not an RFC. The release notes of tus-js-client name only drafts 04 and 05 | Still moving. No integrity check in the text now |
| **Small own one** | | Three new routes and the existing cancel |

**Recommendation: a small own protocol with the rules both standards
share:** parts in order, each says its offset, and a wrong offset gets
409 with the right one. If the draft becomes an RFC and browsers support
it, the routes can change without touching the agent.

**Part size: 8 MiB, chosen by the server** and told to the page. A lost
connection costs at most one part. It fits the 256 MB body limit of our
ingress. With nginx's default of 1 MB no part passes, as today no larger
file does.

**One part after another.** Waiting for each answer costs one round trip:
at 100 Mbit/s and 100 ms about 13 %. Parallel parts would need
a list of holes and a checksum per part in the database. Not worth it.

**One part:** the server passes the body on in pieces of 256 KiB and
hashes it. The agent writes at the offset, flushes to disk and answers.
Then the server moves the position, on the condition that it still has
the old value. The page may add a `Content-Digest` header; the server
then compares.

**One writer.** The agent lets one stream write to an upload. A newer
stream ends the older one and waits for it. So a request that hangs after
a lost connection, on any replica, cannot disturb the next one.

**After a break** (connection, server, agent) the page asks for the
position and goes on. It retries after 1 s, then more slowly up to every
30 s, and at once when the browser comes online or the page is shown
again.

## The same file after a reload

The server keeps one checksum for everything received, the *chain*:
`chain = SHA-256(chain before + SHA-256(part))`. It has a fixed size, and
the browser can compute it with WebCrypto, which cannot hash a large file
piece by piece.

* Every answer carries the chain. Every part must name it.
  If it differs, the server refuses the part with 409.
* After a reload the user chooses the file again. The page checks the
  size, computes the chain over what was already sent, and goes on if it
  is equal. This read ran at about 300 MB/s here: half a minute for
  10 GB. The page shows "Comparing the file".
* **Another file, or changed in the part already sent:** refused, with
  "This is not the same file" and **Start again**.
* **Changed only in the part not sent yet, same size:** goes on. The
  result is then exactly the file chosen now, so this is right.
* **Changed while it is being sent:** the browser should refuse to read
  on; the page then stops and says why. In a browser that does not, the
  host gets a mix of both versions, as today. The final check cannot see
  this: it compares with what was sent.

The name and the date alone are not a check; both can be equal for
different content. WebCrypto needs HTTPS or localhost. Without it an
upload survives a lost connection but not a reload, and the page says so.

## Getting the final name

1. **Start.** The agent follows symlinks, checks the path and the free
   space, and creates `.platypus-upload-<random>.part` beside the target:
   mode 0600, only if the name is free, never through a link. It writes
   the upload into a small journal in its data directory. Beside the
   target means the same file system, so the rename is one step.
2. **Parts.** Before writing, the agent checks that it is still the
   file it created, by its file number. Windows gives none, and FUSE
   and SMB mounts may change it, so there the agent checks only that it
   is a regular file under the random name.
3. **Check.** The agent reads the whole file from disk, computes the
   chain and compares size and chain with the server's. For large files
   this takes minutes, so the request returns at once and the row shows
   "Checking".
4. **Rename.** Owner and mode are set, the file is flushed and renamed
   over the target.

A repeated finish is safe: the journal remembers that it is done.

| Case | What happens |
|---|---|
| Target exists at the start | The page asks "Replace?" and shows size and date. Today it is replaced without a word |
| Target is a link to a file | The page says so and names the file it leads to (`link_to`), which is replaced; the link stays |
| Target is a link to nothing | Refused with the reason (`broken_link`) |
| Target appeared or changed meanwhile (size, date, and the file number where it is stable) | The finished part file stays, and the page asks again: replace or cancel. No part is sent again. A change in the last instant before the rename is not seen |
| Replaced file | The new one gets its owner, group, permission bits, SELinux label and POSIX ACL, but not setuid, setgid or file capabilities. Other extended attributes are not copied. Other hard links keep the old content. An agent that may not keep one of these says so at the start |
| Replaced file on Windows | The new one gets the access rights of the folder, not those of the old file |
| New file | Mode 0644, less the umask or as the folder's default ACL says, and the agent's user, as today |
| Target is a folder, device or mount point (one file mounted into a container) | Refused with the reason |
| Not enough room at the start | Refused: "needs 10 GB, 6 GB free". Other open uploads on that disk count. Replacing needs room for the old and the new file together |
| Disk full half way | The upload stops and stays. Make room and continue, or cancel |
| Checksum wrong at the end | Failed, the part file is deleted, start again |
| Part file gone or shorter than the position | Failed, start again |

## Permission, limits, clean-up

**Every request** of an upload, the finish included, goes through the
`fs_upload` operation as today: `files:write` for this host in this
project, the token's scope, the agent connected. Then the upload must
belong to this project, this host and **this user**. A part never carries a path.

**Access is read again for each request, never taken from the start.** The
upload row holds who started it, not what they may do. Membership and
role in the project come from the database each time. The token and the
global role come from the token cache, which every change clears on all
replicas; if that message is lost, after 30 s at most.

* Access withdrawn: the next part gets 403 and the upload stops. A part
  under way may still end. Nothing gets the final name.
* Another user, a server admin too, cannot continue the upload. Who
  has `files:write` can cancel it, as today.

| Limit | Value |
|---|---|
| File size | None but the free space; a server setting can set one |
| Open uploads per user | 20 |
| A part without new bytes | Ends after 60 s |
| Kept without a new part | 7 days, a server setting |
| On the server | One small row per open upload, no contents |

**The agent cleans up by itself**, at start and every hour, from its
journal: part files that got no part for the time given at the start plus
one day. So nothing stays behind when the server is gone or the host was
offline. Cancel deletes at once if the agent is online, else this does
it. The server's retention job marks expired uploads as failed,
"expired". Only an agent that never runs again leaves its part file.

## One entry, and the UI

An upload is **one** `file_transfers` row from start to end, and one
`upload.file` row in the activity log when it ends, as today. Parts and
breaks write none. A refused part writes one, because the page then stops.

The row stays `running` until the end; a new status would mean rebuilding
the table. `TransferItem` gets an optional `upload` with position, part
size, last part, expiry and state. The page
derives the words; "no page is sending" means no part for a minute:

| Shown | When | Buttons |
|---|---|---|
| `1.2 GB / 3 GB · 40% · 18 MB/s · 1 min 40 s left` (#564) | Parts arrive | Pause, Cancel |
| Paused | The user paused here | Continue, Cancel |
| Waiting for the connection / for the host | Retrying by itself | Try now, Cancel |
| Choose the file again to continue · kept until 29 Dec | No page is sending, own upload | Choose file, Cancel |
| Waiting for its owner | No page is sending, another user's | Cancel |
| All is sent, but not yet in its place · kept until 29 Dec | No page is sending, only the finish is missing | Finish, Cancel |
| Checking | Final check | Cancel |
| The target changed | Before the rename | Replace, Cancel |
| Failed | | Start again |

* Pause stops after the part under way. It is only in this page; the
  server sees an upload without new parts.
* A break can take the shown bytes back by up to one part. The page's
  event socket connects again by itself, and the list is then read anew.
* The sender lives in one module next to `lib/file-upload.ts`, outside the
  Files page, so changing pages does not stop it. The drawer and
  the transfers page use the same buttons.
* Leaving with an upload running asks first.
* On a phone the drawer is as wide as the screen and the buttons are at least
  44 px high, below the text. A locked phone stops the page; the upload
  goes on when the page is shown again. The UI says this once.

## Older agents

A new agent reports the feature `file_upload_parts`; the server checks it
as it does for resumable jobs. An older agent also refuses the new stream
type by itself (`unsupported_type`).

* **Older agent:** the start answers `needs_agent_upgrade`, and the page
  uses the single request. How much that takes is the server's to know
  (`HostFiles.CheckWrite`, #567): any size if the agent has
  `stream_results_freed` or the plugin is 1.0.2 or newer, else up to
  10 MiB. A larger file is refused before the target is emptied, with
  `too_large` and the advice to upgrade the agent. The page shows that
  answer and needs no check of its own.
* **Older plugin:** no difference; only its permission is used.
* **Older server or replica during an upgrade:** the start is answered
  404 and the page uses the single request. A part answered 404 is
  retried until the upgrade is over.
* **Small files** (up to one part) keep the single request, after a
  `stat` of the target to ask before replacing it,
  `PUT /fs/upload`. With a new agent the server uses the same agent code
  for it, so these leave no half file either. It writes in place, as
  before, what a rename cannot replace: a mounted file, or a file in a
  folder where the agent may not create one.

## Archive downloads

They cannot be resumed. The agent packs the archive while it sends it, so
there is no file to go back into. A second run can give other bytes: a
file changed, or the order did. It would need the whole archive stored on
the host first, with the room and time for it. Recommendation: no. A
single file can be resumed on the server side (`Range`), but the page
reads it in one piece, and nothing tells it that the file changed. That
is a separate, smaller issue.

## Later: one file to many hosts

Built in v2.3.0 (#651, [design](many-hosts.md#3-files)). The server holds the
file, once and encrypted, in the object store until 7 days after the task
ended: the owner decided so. The agent's side is as designed here: it does not
know who sends the parts. There is no transfer row; the bulk task has the
result of each host.

## Database and routes

One new table, nothing changed (migration 000089):

`file_uploads`: `transfer_id` (key, deleted with the transfer), `file_name`
(as on the user's computer), `part_size`, `received`, `chain`, `state`
(`open`, `finishing`, `target_changed`), `error` of the last finish, size
and date of a target that changed, `keep_ms`, `last_active_at_ms`,
`expires_at_ms` (indexed). The row is deleted when the upload ends; the
transfer row stays. Settings: `uploads.keep_days` (7, at most 90) and
`uploads.max_size_mb` (0: no limit).

Under `/api/v1/projects/:pid/agents/:agent_id`:

| Route | Does |
|---|---|
| `POST /fs/uploads` `{path, size, file_name, mkdirs, replace}` | Starts. 201 with id, part size, position, chain. 409 `already_exists` with the target's size and date |
| `GET /fs/uploads/:id` | Position, chain, state; after the end, how it ended |
| `PUT /fs/uploads/:id?offset=&chain=` | One part. 409 `upload_position` with position and chain if either is not the expected one. 410 `gone` after the end |
| `POST /fs/uploads/:id/finish` `{replace}` | 202: check and rename, then ask with GET. May be repeated |
| `POST …/transfers/:id/cancel` (exists) | Also for an upload that is waiting |

To the agent: one new stream type, `STREAM_TYPE_FILE_UPLOAD = 15`, with the requests open,
part, finish and abort. The first field of its answer is the error text,
as in the refusal of an older agent. The error codes are listed in
`proto/v2/file_upload.proto`. Replicas already pass on any stream
type. While a finish runs, its replica says so in the row every 5 s. If
that replica dies, the page repeats the finish; 15 s after the last sign
of life another replica takes it over.

## Steps and tests

| Step | Has | Rough size with tests |
|---|---|---|
| 1. Agent (built) | Stream type, part file, journal, check, rename, clean-up, feature | 1,000 lines |
| 2. Server (built) | Migration, routes, limits, cancel, expiry. `PUT /fs/upload` through the new agent code | 1,100 lines |
| 3. Page (built) | Sender with retry, chain, fallback; button, drag and drop and editor use one path | 700 lines |
| 4. UI (built) | States and buttons in drawer and page, phone, docs, screenshots | 600 lines |

Each step can be merged alone. Step 2 already ends half files for small
uploads. The page starts to use parts in step 3.

* **Agent:** stopped after every step of a part and of the finish; a
  newer stream takes over; target appears, changes, is a link, a folder,
  a mount; owner and mode kept (as root); full disk (a small tmpfs);
  part file swapped for a link; journal clean-up; Windows.
* **Server**, on SQLite and PostgreSQL: restart between parts; two
  replicas taking parts in turn; the same part twice at once; access,
  token or membership withdrawn between parts; another user, project or
  host; limits; one activity row.
* **Page:** chain equal to the server's for the same test values; other
  file, changed file, no WebCrypto; older agent and older server.
* **Browser** (`e2e/specs/80-upload-resume.spec.ts`): 60 MiB over a slow
  line with the connection cut, the server killed and restarted, and the
  file changed meanwhile; the checksum on the host is compared. With
  step 4: the page reloaded. At 1440 and 390 px.

## Decisions

All seven were decided as recommended.

1. **Where are the parts?** (a) On the target host: no contents on the
   server and half the disk, but the host must be online. (b) On the
   server or object store: works while the host is offline, but file
   contents lie on the server and everything moves twice.
   *Recommended: a.*
2. **Who writes on the host?** (a) The agent itself: fast, keeps the
   owner of files, nothing to sign, but every agent needs an upgrade and
   it is an exception to "plugins do the file work". (b) A new plugin
   version: you sign it and it reaches all hosts by itself, but it is slow and
   a replaced file changes its owner. *Recommended: a.*
3. **Read the whole file again at the end?** (a) Yes: proves what is on
   the disk, but costs time, about 1 minute per 10 GB on a disk that
   reads 170 MB/s. (b) No: each part was checked on arrival at the
   server, not on the disk. *Recommended: a.*
4. **How long is an unfinished upload kept?** Longer is kinder after a
   weekend, but fills disks of hosts. *Recommended: 7 days.*
5. **Limits?** (a) No size limit but the free space, 20 open uploads per
   user. (b) A fixed maximum: protects hosts from a mistake, and will be
   in the way one day. *Recommended: a, with a setting for b.*
6. **Who may continue an upload?** (a) Only who started it: the log
   names one person for the whole file. (b) Everyone with write access:
   a colleague can finish it, but two people made one file.
   *Recommended: a.*
7. **Ask before replacing a file?** (a) Yes: one more click, no file lost
   by mistake. (b) No, as today. *Recommended: a.*

## Measured and assumed

Measured with throwaway code, on 4 CPUs, Linux, a fast disk:

* The `sys-files-write` 1.0.1 in the repository, called through the
  agent's stream dispatcher over an in-memory pipe, without browser,
  server or network: `AAAA` plus append `BB` gives `BBAA`. Four pieces of
  256 KiB, sent like the Upload button does, leave a file of 256 KiB.
  8, 10 and 11 MiB in one stream work; 12 MiB and more fail and leave a
  cut file of 10 to 12 MB. The memory goes to the answers of
  `host_stream_read`, which nobody frees. With the agent freeing the
  previous one, 256 MiB arrived whole, still at 9 MB/s.
* Go code reading the same frames: 630 to 740 MB/s. It had no path check,
  journal or checksum. SHA-256 in Go: 1,500 MB/s.
* WebCrypto in Chromium, 8 MiB at a time from a file in memory: 300 MB/s.
  On `http://` with an address other than localhost it does not exist.

Chromium notices a file changed during the upload. That Firefox and Safari
do is assumed. The Windows code of step 1 was compiled, not run. The
SELinux label was copied on a system without SELinux; FUSE and SMB mounts
were not tried.
