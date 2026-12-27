# Transfers

Every upload and download has an entry in the drawer behind **Transfers**, at
the bottom right, and under *Activity › Transfers*. Both show how far it is
and have the same buttons.

A video, a PDF or a large text that you view in the browser is read in parts, and so is a
file when a program asks for one range of bytes. These reads are not
in the list of transfers. The activity log has them as `download.file`, with
the first range. Further parts of the same file that the same reader reads within
5 minutes may share an entry, so it does not say how much was read in all. There is a
second entry as soon as the further parts add up to more than 1 MiB, or to more than half of a
smaller file: at most two for each file and reader in that time. The browser reads a video or a PDF by a link; the reader is the
user who opened the file.

The activity log also has what is not in the list: files written with
`PUT …/fs/write`, as `upload.file`, and reads that the host refused, with the
reason.

![The transfers of a project: an upload that waits for its file with the buttons Choose file and Cancel, one that waits for its owner, a failed one that can be started again, and two that are done](screenshots/transfers.webp)

## Drag files in

Drag files or folders from your computer onto an open [terminal](terminal.md), a
[remote desktop](remote-desktop.md) or the list in *Files*. While you hold them, the page says
where they go and to whom they will belong. **Upload files** in the bar of the terminal or the
desktop does the same without a mouse, but takes no folders.

![A file held over a terminal: the page names the folder and the user](screenshots/drop-terminal.webp)

| Dropped on | It goes to | It belongs to |
|---|---|---|
| A terminal on Linux | The folder that the shell is in, also after `cd` or `su` | The user of that shell |
| A Windows desktop (RDP) | The downloads folder of who signed in there | That user |
| A VNC desktop on Linux whose server a person runs | The downloads folder of that person | That user |
| *Files* | The folder that is open | As for any upload in *Files* |

**If the place is not sure, the page asks you for the folder**, and says why. That is so when

- another program than a shell is in front in the terminal, such as `vim`, `ssh`, `tmux` or `sudo -i`. Behind `ssh`
  you see another host, but the files go to the host that the terminal is of;
- the terminal is in a container, or on Windows or macOS;
- the desktop does not run as a person. The page then lists who is signed in on the host;
- the agent is older than v2.8.0.

If the folder that you type does not exist, the page says so before the upload creates it. To find out, it needs `files:read`; without, it says that
it could not check.

What to know:

- **It starts at once** when the place is sure. If names exist already, the page asks before it replaces anything, once for all
  if you like. An error stops only its own file.
- **The folder is fixed when the upload begins.** A later `cd` changes nothing. The upload goes on when you close the terminal or
  the desktop, and is in *Transfers*.
- **Folders** come with all that is in them, hidden files too, up to 1,000 files at once. Empty folders are
  left out, and the page says how many. Symbolic links inside are left out too, but the browser does not tell the page of them.
- **The file is written as that user**, who can so write only where the user may. If your role names
  [a user of the hosts](permissions.md#a-user-of-the-hosts-for-a-role), the files belong to that user, also on the desktop of somebody else: the page
  then asks for a folder.
- On Windows the upload of a desktop waits while its user is signed out.
- It needs `files:write`. Who only looks on at a [shared](terminal.md#sharing-a-terminal) terminal or desktop cannot drop files, even while they may
  type. The activity log has each file as `upload.file`, with its folder, `host_user` and `origin`. The recording does not have the file.
- If `rz` waits in the terminal, it gets the files.

## Uploads that go on

An upload of more than 8 MiB from the *Files* page is sent in parts. The host
keeps the parts beside the target, and the file gets its name only when all of
it is there and its checksum is right. Until then an existing file with that
name stays as it is.

Before an upload replaces a file, the page asks. If the name is a symbolic
link, it says so and names the file that the link leads to: that one is
replaced, and the link stays. A link that leads to no file is an error.
Naming the file needs an updated agent.

Uploads in parts need an updated agent. With an older one, and for smaller files, an
upload that breaks off has to start again.

| The entry says | What it means | What you can do |
| --- | --- | --- |
| Paused | You paused it. The part under way was still sent. | **Continue** |
| Waiting for the connection, or for the host | It tries again by itself, at least every 30 seconds. | **Try now** |
| Choose the file again to continue | Its page was closed or reloaded. | **Choose file** |
| All is sent, but not yet in its place | Only the last step is missing. | **Finish** |
| Waiting for its owner | Another user started it, and their page is closed. | Only **Cancel** |
| The file on the host changed meanwhile | Somebody wrote to the target after the upload began. | **Replace** |

A browser cannot open a file again by itself after a reload, so you choose it
once more. The page compares it with what was sent, and then sends only the
rest. Another file, or one that has changed, is refused. The comparison needs
HTTPS.

An upload without new parts is kept until the date in its entry, 7 days unless
an admin set *Unfinished upload retention* to another time; then it is
canceled. **Cancel** ends it at once. Either way its parts are deleted
from the host.

A failed or canceled upload of your own has **Start again**: it asks for the
file and sends it from the beginning, to the same path.

## Downloads that go on

A download with the [Go client](https://github.com/WangYihang/Platypus/blob/main/sdk/go/README.md)
or of a file in the browser goes on after a broken connection or a restart of the
server, and stays one entry in the list. If the file changed meanwhile, the browser
starts again. The page says so while it waits. An archive
of a folder starts again from the beginning. A program of your own does it like this:

1. Keep the header `X-Transfer-Id` of the first answer.
2. When the connection breaks, ask for the same file again, with that header and
   `Range: bytes=N-`, where `N` is the number of bytes you have. The answer is
   206 and has the rest.

The server compares size and date of the file. If it changed, the answer is 409 `changed_meanwhile`:
start again. It is also a 409 if somebody pressed **Cancel** while it ran. The date
of most hosts is exact to a second: a change of equal size within the same second
is not noticed. An archive of a folder cannot go on.

## One file to many hosts

Tick hosts under *Hosts* and choose **Send file…**, or use **Bulk actions (N)** for a tag. The file goes to the same
path on each of them: the same `nginx.conf` on 10 web hosts, say. It becomes a [task](hosts.md#tasks), whose page
says for each host what was done. For Linux hosts with an updated agent; needs `files:write`. The dialog names the other
hosts and leaves them out.

- **Five hosts at a time, and none after a failure** (but for `copies_blocked`). So a wrong file reaches few hosts. Send it to the rest with **Retry…**.
- **The old file is kept** in the folder `.platypus` beside it, as `nginx.conf.20261224-201500~`, for root only. **Restore old
  file…** on the page of the task puts it back, unless the file was changed since. Nothing deletes these copies. Where
  there was no file before, the new one stays.
- A host that has the same file already, with the owner and mode you ask for, is not changed.
- The folder must exist. A path that ends in `/` gets the name of your file. If the path is a symbolic link, the link stays
  and the file behind it is replaced. The link of an ordinary user is followed only to a folder of that user.
- **Owner and mode** stay as they were, unless you give others; a new file belongs to root and gets 0644. The file
  has them before it takes its place. Others can be given only in a folder that nobody but root can write to.
- **The server keeps the file**, unlike that of any other upload: at most 64 MiB, encrypted with the
  [KEK](configuration.md#the-ca-key-encryption-key), until 7 days after the task ended. Until then **Retry…** sends it to
  hosts that were offline. No [backup](backup.md) has it. A project can keep 1 GiB of such files,
  with those on their way. One that no task takes goes after an hour.
- If the server stops in the middle, the host shows as **Unknown**. It may keep a hidden `.platypus-upload-….part`, for root
  only. **Retry…** sends the file again, **Restore old file…** makes sure of the old one; the agent deletes the part after a day.
- No program is told of the new file. Use **Run command…** on the same hosts, such as
  `nginx -t && systemctl reload nginx`.
- Programs that read a folder of settings, such as nginx, cron, sudo or logrotate, do not look into `.platypus`. One does:
  Apache, if it is told to `Include` a whole folder without a pattern such as `*.conf`.

| Code | What to do |
|---|---|
| `no_folder`, `not_a_file` | The folder is not there, or the path is a folder, a device, a link that leads nowhere, or one of an ordinary user that leads to a folder of somebody else. Nothing was changed |
| `no_owner`, `open_folder` | The host has no such user or group, or others than root can write to the folder. Leave owner and mode empty there |
| `no_copy` | The old file could not be kept, so it was not replaced |
| `copies_blocked` | `.platypus` is a link or belongs to somebody else, so nothing was changed. Look who made it. The other hosts go on |
| `target_changed`, `copy_lost` | Somebody changed the file, its path or its copy meanwhile. Look at it first |
| `no_space`, `denied` | The disk is full, or the plugin that writes files is missing or may not write there |
| `needs_agent_upgrade`, `not_root`, `unsupported` | Upgrade the agent; it has to run as root, on Linux, to set an owner |
| `file_gone` | The 7 days are over. Send the file again |

## Deleting many files

Deleting several files in *Files*, or a folder, is one [task](hosts.md#tasks) of the server. So is moving several to the trash. You can go
on working or leave the page: a message says how it ended, and *Activity → Tasks* keeps the result.

- One file that cannot be deleted does not stop the others. The result names it, with the reason.
- **Retry…** is for what is left, not for files that came later under the same name as a deleted one.
- When the server is stopped, the task ends at the next file and says how far it came. Retry it then.
- A task is retried only once. The next retry goes on from the newer task: **Continued by a retry** leads there.
- When the server is killed or the answer of the host is lost, the result is `unknown`: it says how many are gone at least. There is no
  retry then, as it could delete files that came later. **Open folder** leads to the folder, to choose again what is left.
- A task takes up to an hour and 1000 files and folders, whatever is in the folders. **Stop task…** stops it before the next one.
- It also stops, within about 15 seconds, when who started it may no longer do this.
- Each file has its own entry in the activity log.

## On a phone

![The transfers drawer on a phone, with an upload that waits for its file](screenshots/transfers-phone.webp)

A phone stops the page while it is locked or shows another app. The upload
goes on when you come back to the page.
