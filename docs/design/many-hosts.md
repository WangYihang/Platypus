# SSH keys and files on many hosts

Status: both are built, for v2.2.0. The owner answered: yes to question 3; not yet to 2; later to 4.

Two things to do on many hosts at once: add or remove an SSH key (somebody leaves, somebody starts), and send one file (the same `nginx.conf` to 10 web hosts, the old one kept beside it).

## 1. One engine: the bulk tasks

Both are new kinds of bulk task. There is no second machinery, no new table and no migration.

| Exists | Used for |
| --- | --- |
| Bulk tasks (`bulk_runner.go`): one try per host, result per host, stop after failures, cancel, retry by result, sealed request | All of it |
| `package_install` (#616): a script inside the server, sent through the ordinary command call; `needs_approval` as a result | The model for the key kinds |
| SSH audit: accounts, key files, fingerprints, effective sshd settings; alert for a new key | What is shown before; the check after |
| Upload in parts (`resumable-upload.md`) | Writing the file |
| `build_key`, object store, hourly sweep | Holding the file |

New kinds: `ssh_key_add`, `ssh_key_remove`, `ssh_key_restore`; for files `file_send` and `file_restore`, since a kind has one permission. New routes under `/api/v1/projects/{pid}`: `ssh_keys/add`, `ssh_keys/remove`, `files/held` (gives the server the file), `files/send` (names it and the hosts), and `bulk_tasks/{id}/restore` for both features. The limit of 500 hosts per task stays: with more, the other Linux hosts are left out, or the API is called in parts.

## 2. SSH keys

**Finding a key.** By fingerprint, never by comment. The script reads each line, skips options (with quotes), decodes the key and compares its SHA256. Every copy goes, with or without options. All other lines, comments included, stay byte for byte.

**Which files.** Those sshd reads: `AuthorizedKeysFile` from `sshd -T`, asked per user, with `%h` and `%u` and several paths. What a `Match` sets for an address or a port only, `sshd -T` cannot say: the result names the setting as not looked at. A file that sshd does not read is left alone.

**Writing.**

- A file in a home is changed as that user (`setpriv`, which leaves no trace in the log of sign-ins; `su` on Alpine), so root follows no link there. A link stays; its target changes only if the user may write it.
- Root itself acts only where nobody else can change the way to the file (`/etc/ssh/keys/%u`), and never through a link of another user.
- The new file is made beside the old one and renamed over it. Mode, owner, group and SELinux label are kept, and the ACL except on Alpine, whose `cp` knows none.
- What cannot be written this way fails as `not_writable`, by name, with that file unchanged.

**Adding.** To the first path of `AuthorizedKeysFile` of one named user, who must exist (the ready-made script *Add a user* makes users). Missing `~/.ssh` is made with 0700, the file with 0600. The server reads the pasted line, refuses private keys, weak keys and options. A key already there stays as it is.

**Shown before.** The keys with fingerprints; the known places (host, user, file) from the inventory; how many other hosts are looked at too; that open SSH sessions are not ended. Then the number of hosts is typed, as for other bulk tasks. Several keys can go at once (`alice@laptop`, `alice@home`).

**The last way in.** The host decides just before it writes, since the inventory may be old. If no account that can become root could sign in by SSH afterwards, nothing changes there and the result is `needs_approval`, with the reason and *Remove there too* on the task page. A way in is an account with a login shell that sshd lets in, and either an unrestricted key or a password while password sign-in is on. Only root and members of `sudo`, `wheel` or `admin` count, as the others could not repair the host. `AllowUsers`, `DenyUsers` and the same for groups count. If it cannot tell (`sshd -T` fails, `AuthenticationMethods`, a pattern with a host, a sign-in setting inside `Match Address`), it asks as well. A host without sshd does not ask. An account that merely loses its own last key is named in the result.

**Copy and going back.** `.authorized_keys.platypus-YYYYMMDD-HHMMSS~` stays beside the file. *Restore* on the task page starts a new task that puts the copy back only while the file is still what the first task wrote; otherwise that host answers `changed_since`. Where adding made a new file, *Restore* does nothing: remove the key instead.

**Tools that write keys again** (cloud-init, Ansible, a cloud's agent). We do not fight them. The SSH audit is collected again after the change (where that is off or fails, the result says *not checked*), and the existing alert *New SSH key* reports a key that comes back. Keys that sshd gets from `AuthorizedKeysCommand`, and certificates of a `TrustedUserCAKeys`, are not in a file: the result names the setting, not its value, which may hold a secret.

**Order.** 32 hosts at a time, no stop after failures: a leaver's key should go from as many hosts as possible.

**Systems.** Linux, with an agent that runs as root. Not Windows (`administrators_authorized_keys` has its own rules) or macOS: the SSH audit covers neither.

## 3. Files

**On each host.** The server drives the existing upload; a small script does the rest.

1. Open the upload. It resolves links and checks target and space.
2. Compare the target. Same content, owner and mode: "already the same", nothing changes.
3. Send the parts.
4. Keep the old file under a second name, in `.platypus` beside it, with a hard link. It has the same owner, mode, label and time, and no bytes are copied. If that fails, nothing changes.
5. Store the name of that copy, so that *Restore* is there also when the server stops now. Then finish: an atomic rename. A target that somebody changed meanwhile answers `target_changed` and stays.

| Case | Answer |
| --- | --- |
| Target ends in `/` | The file's name is added in the dialog, so the full path is visible before |
| Target is a folder, device or mount point | Fails, nothing changed |
| Target is a link | The link stays, the file behind it is replaced; the copy goes beside that file |
| Folder missing | Fails: a typing mistake should not make folders |
| Host offline | `offline`, nothing sent; *Retry* while the server holds the file |

**Owner and mode.** Both optional. Empty keeps those of the old file; a new file is `root`, 0644. The agent sets them on the part before the rename, so the new content never has the old ones. Setting them is refused, before anything is sent, in a folder that others than root can write.

**Links of users.** The link of an ordinary user is followed only to a folder of that user. The script says where the path leads; from there on the upload is `exact`: the agent goes from folder to folder without following a link, in each step, and ends with `target_changed` if there is one. The script does the same before it keeps, drops or restores a copy. So a folder that a user swaps for a link meanwhile leads nowhere.

**The copy.** `.platypus/nginx.conf.YYYYMMDD-HHMMSS~`, in a folder of its own beside the target: owned by root, 0700. *Restore* works as for keys.

- Tools that read a folder of settings read its files, not its subfolders. So this needs no list of special folders. As a hidden file beside the target, logrotate would read the copy, whatever its name ends in.
- It is on the same file system as the target, so the hard link always works. A folder in `/var/lib` can be on another one: then all bytes are copied, and that can fail on a full disk.
- One exception: Apache told to `Include` a whole folder, without a pattern, reads subfolders too, as it would read any copy in there. The dialog says where the copy goes.
- If `.platypus` exists and is a link, or is not root's, nothing changes on that host (`copies_blocked`). A user can make that so, so it does not stop the other hosts. In a folder that others than root can write, no copy can be protected; *Restore* checks the SHA256 of the copy before it uses it.

**Size and storage.** At most 64 MiB. The server holds the file once, sealed with the server's key, in the object store, and deletes it 7 days after the task ended, or an hour after it came if no task took it. Each file has a key of its own, sealed at its start, so it is encrypted from the first byte on. A project keeps 1 GiB at most, with the files on their way. Only who gave a file can send it; a retry takes it from the task.

**Order.** 5 hosts at a time, stop after the first failure, as for package updates. A wrong file reaches few hosts. Hosts already started still finish.

**Systems.** Linux only.

## 4. Who may do it

No new permission. Operators and admins have all of these.

| | Needs |
| --- | --- |
| Add, remove or restore keys | `hosts:exec` (the script runs as a command); the list of keys needs `inventory:read` |
| Send or restore a file | `files:write` |

The runner checks the creator's right again before each host (`admit`). It also asks whether the session that started the task still counts, so these kinds need no check of their own. The activity log keeps who, the fingerprints and comments (or path, size and SHA256), the hosts and the results, never the file's content. AI clients (MCP) can neither start nor see these tasks, as today.

## 5. Plugins and older agents

Files need a new agent; keys do not. One plugin changes, so **v2.2.0 needs a signature by the owner**: `sys-ssh-audit-linux` 1.0.4 reads key lines as sshd does, so that audit, search and removal agree on what a key is. Until it is signed, hosts keep 1.0.3, and removing works all the same. Keys work with any agent that runs commands. Files need `sys-files-write` and an agent with `file_upload_exact`; on an older one the result is `needs_agent_upgrade`. Every failed host counts for the stop, so the dialog names such hosts and leaves them out before the task starts.

## 6. Not in the first version

Windows and macOS; options for a new key (`from=`); making users; keys that expire; SSH certificates; ending open sessions; folders or several files; templates; a command after the file; hosts caught up by themselves; schedules; deleting old copies; files over 64 MiB; MCP.

## Drawings

Made with the real components and sample data.

| | 1440 | 390 |
| --- | --- | --- |
| Choose keys | ![](many-hosts/1-keys-1440.webp) | ![](many-hosts/1-keys-390.webp) |
| Remove them | ![](many-hosts/2-remove-1440.webp) | ![](many-hosts/2-remove-390.webp) |
| Result, one host asks | ![](many-hosts/3-removed-1440.webp) | ![](many-hosts/3-removed-390.webp) |
| Add a key | ![](many-hosts/4-add-1440.webp) | ![](many-hosts/4-add-390.webp) |
| Send a file | ![](many-hosts/5-send-1440.webp) | ![](many-hosts/5-send-390.webp) |
| The task while it runs | ![](many-hosts/7-running-1440.webp) | |
| Restore the old file | ![](many-hosts/8-restore-1440.webp) | |

## Tried

The script of the keys ran on Rocky 9 (SELinux enforcing, in a virtual machine), Debian 12, Ubuntu 24.04 and Alpine 3.21:

- Killed before each of its steps, the file was always the old one or the new one, and the next run worked. A full disk, a disk with room for one of two files and a read-only home left it unchanged.
- The SELinux label was kept, and a new `.ssh` got the right one.
- A home on NFS with `root_squash` works, since the user writes (Rocky 9, SELinux enforcing with `use_nfs_home_dirs`). A home that several hosts share is changed by whichever comes first; the others find nothing to do, or say `changed_since`.
- A link to a file of root was refused, for removing and for adding.
- About 50 ways to write a key line or to name its file, each tried with a real sign-in before and after, on nine systems from OpenSSH 7.2 (Ubuntu 16.04) to 10.6 (Arch, Alpine edge) and on Rocky 9: whatever sshd took before was refused after, or the result says what was not looked at. Alpine 3.8 is too old: its `timeout` differs, so the task fails there and says so.

For the copy of a file, tried on Rocky 9 and Ubuntu 24.04, each time with a visible file as the control: logrotate, sudo, cron, `run-parts`, sshd, nginx and Apache with a pattern (`conf.d/*.conf`) all skip `.platypus`; Apache with a whole folder reads it.

The upload together with the hard link was tried first when files were built, with the agent's own code: ext4, overlayfs on nine systems from Ubuntu 16.04 and Alpine 3.8 on (also a file of a lower layer), and Rocky 9 with SELinux enforcing. Label, ACL, owner, mode and time stay, on the copy and after *Restore*. A target that is written to, replaced or made while the parts arrive stays as it is; so does one on a full disk, where the upload is refused before it begins. The old `mv` of BusyBox has no `-T`, so the script asks for it first.

A user against root, on Debian 12, Ubuntu 24.04, Alpine 3.8 and 3.21 and Rocky 9 (SELinux enforcing), with a program that swaps a folder and a link to a folder of root every 0 to 30 ms:

- About 1,700 sends of new files and replacements: none reached the folder of root, and no `.platypus` was made there. A part that is left behind when the swap comes in between goes with the clean-up of the agent.
- 325 times a file with 0644 was replaced by one with 0600 while the user tried to read it without a pause: not one read of the new content. With 0644 the same program read it at once.
- 270 times keys were added or removed on hosts whose `.ssh` was swapped in this way (Debian 12, Ubuntu 24.04, Alpine 3.21): the key file of root stayed the same.

## Questions for the owner

1. **Should removing a key also look on the project's other Linux hosts, where the inventory does not know it?** Recommended: yes, ticked at first. Example: Alice's key was added to web-9 an hour ago, after the last collection. Cost: the task runs a short read on every host, and more hosts can show as offline.
2. **Should a host that was offline be caught up by itself when it returns?** Recommended: not yet; *Retry* does it by hand. Example: db-3 is off for three days and comes back with Alice's key still on it. Cost of yes: tasks that stay open for days, and a part of the server that watches for returning hosts.
3. **May the server hold a sent file, sealed, until 7 days after the task?** Recommended: yes. Example: db-3 is offline on Friday; on Monday *Retry* sends the same file. Cost: the docs say today that the server keeps no file contents, and that sentence must change.
4. **Should a command run after the file, such as `nginx -t && systemctl reload nginx`, with the old file put back if it fails?** Recommended: later; until then *Run command* on the same hosts. Example: a bad `nginx.conf` lies on the hosts until somebody tests it. Cost of yes: sending a file would also need `hosts:exec`, and each host gets a second step that can fail.
