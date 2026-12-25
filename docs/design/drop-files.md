# Files dropped on a desktop or a terminal (#674)

**Status: a design for v2.5.0, nothing is built.** The [questions](#questions) are for the owner. "Tried" means on Ubuntu 24.04 as root, on a real Windows Server 2022 and in Chromium; what was only read says so.

**In one sentence: the file goes through the upload of *Files*, into the folder that the agent found, as the user who sits there; where the agent is not sure, the page asks first.**

| | 1440 | 390 |
|---|---|---|
| Terminal: over it | ![](drop-files/1-terminal-drag-1440.webp) | ![](drop-files/1-terminal-drag-390.webp) |
| On its way | ![](drop-files/2-terminal-done-1440.webp) | ![](drop-files/2-terminal-done-390.webp) |
| Not sure: `ssh` runs in it | ![](drop-files/3-terminal-ask-1440.webp) | ![](drop-files/3-terminal-ask-390.webp) |
| Desktop: over it | ![](drop-files/4-desktop-drag-1440.webp) | ![](drop-files/4-desktop-drag-390.webp) |
| Done | ![](drop-files/5-desktop-done-1440.webp) | ![](drop-files/5-desktop-done-390.webp) |
| The name exists | ![](drop-files/6-desktop-exists-1440.webp) | ![](drop-files/6-desktop-exists-390.webp) |
| Not sure whose desktop it is | ![](drop-files/7-desktop-ask-1440.webp) | ![](drop-files/7-desktop-ask-390.webp) |

## Who finds the folder

**The agent, in Go, when files are dragged over the page.** A new stream type gets the terminal or the desktop's port and answers: folder, user, sure or not, and why not. **No signed plugin changes**, but the agent must be updated; with an older one the page says so.
The server keeps the answer. The page never names the user by itself, except for one from the list that the agent gave.

### The folder of a terminal

On Linux the terminal knows which program is in front (`TIOCGPGRP`), and `/proc` has its folder. Tried:

| In front | The shell that was started | The program in front | So |
|---|---|---|---|
| The prompt, after `cd` | right | right | **sure** |
| `bash` in `bash`, `su - deploy` | wrong: its old folder | right, and it is the user `deploy` | **sure** |
| `vim`, `less`, `sleep` | right | right; `vim` after `:cd` has its own | ask, with it filled in |
| `sudo -iu deploy` | wrong | wrong: `sudo` gives the new shell a terminal of its own | ask |
| `tmux` | wrong | wrong: the shells belong to its server | ask |
| `docker exec` (`ssh` is the same by its nature, not tried) | wrong | wrong: the shell is elsewhere | ask, and say that the file goes to this host |
| `nsenter`: a shell in a container's file system | wrong | a path that means something else on the host | ask, nothing filled in |
| The folder was deleted | `/tmp/gone (deleted)` | the same | ask, nothing filled in |

**The rule: sure only if a known shell is in front (`sh`, `bash`, `dash`, `zsh`, `fish`, `ksh`), with the file system of the host and a folder that is there.** All else asks. A list of programs that lead elsewhere would always miss one.

- **Windows**: `cmd` has the right folder. **PowerShell does not**: after `Set-Location C:\Windows\Temp` its process is still in `C:\`. Which program is in front cannot be read from outside. So on Windows the page always asks, with the folder that was used last in this terminal.
- **macOS, BSD**: not tried. Always ask, as on Windows.
- **Not used**: the folder that some shells write to the terminal (OSC 7). Few do, and a host behind `ssh` can write it too.

### Whose desktop it is

| | How | Result |
|---|---|---|
| **RDP to Windows** | Our client gives each connection a random computer name; Windows has it at the session (`WTSClientName`). Tried with FreeRDP, also when coming back to an open session | **sure**, whoever signed in, also with several people |
| **VNC started by a user** (TigerVNC, x11vnc) | `/proc/net/tcp` has the user of the port. Tried | **sure** |
| **VNC started by root** (x11vnc) | The port and the process are root's. Tried | ask: the users with a session on the host |
| **A forwarded port of a container; a virtual machine** | The port belongs to `docker-proxy` or `qemu`. Tried. The desktop is not one of this host | ask, and say that the file goes to the host |
| **RDP to Linux** (xrdp) | The port is xrdp's. Not tried | ask, with the name that was typed to sign in |
| **macOS** | The user of the console. Not tried; macOS may also keep the agent out of *Downloads* | ask |

**The rule is the same: sure only for a known VNC server that runs as a person** (no system account). Root is never proposed.

**The download folder**: on Windows `FOLDERID_Downloads` of the session, which is right also if it was moved (tried where it was not moved). On Linux `XDG_DOWNLOAD_DIR` in `~/.config/user-dirs.dirs`, such as `~/下载` (tried), else `~/Downloads`. The agent reads that file as the user, and makes the folder as the user if there is none.

## To whom the file belongs

**It is written as that user, not written by root and given away afterwards.** The user decides what is in the folder: if `Downloads` is a link to `/etc/cron.d`, root would follow it. As the user, the host says no.

| | The role names no user | The role names `deploy` (#618) |
|---|---|---|
| Terminal, `deploy` in front | as `deploy` | as `deploy` |
| Terminal, root in front | as the agent, as in *Files* | as `deploy`, or the host refuses |
| Desktop of `anna` | as `anna` | **as `deploy`, never as `anna`**: the page says so and asks for a folder |
| Windows, desktop of `anna` | as `anna`, with the token of her session. Tried: the file is hers, and closed folders stay closed | refused, as *Files* is there |
| Windows, terminal | as the agent, as in *Files* | refused |
| macOS, BSD | as the agent; the page says whose the file is | refused |

- Linux has this already: `runas.Do` and the stream `AS_USER`. New is that the server names the user for one upload without a role that does.
- All parts of an upload must have the same user, so `file_uploads` gets a column for it: **one migration**. On Windows an upload waits if the person signs out; after 7 days it is deleted, like others.
- Without a user in the role, `files:write` can write as root anywhere already. So this gives nobody more than they have.

## What happens with

- **A name that exists**: the question of *Files*, **Replace** or **Skip**, and once for all that are left. It is shown in the picture and not as a dialog, which would be behind a full screen.
- **Several files**: one after another. An error stops only its own file, and the panel lists it.
- **A folder**: Chromium gives all that is in it, hidden files too (tried with 254 files; they come in several lists). *Files* cannot take one today. See question 2.
- **A large file, a broken connection**: parts of 8 MiB that go on by themselves, as today. Dropped files always go in parts, also small ones, so there is one way and not two.
- **The desktop or terminal ends**: the upload goes on, and is in *Transfers*. After a reload it asks for the file again, as today.
- **`rz` waits in the terminal**: the dropped files answer it.
- **A guest** (#619): cannot drop, also not while they may type or operate. The server takes the terminal or desktop only from who opened it. Who has `files:write` has *Files*.
- **Without `files:write`**: the page says so. It must catch the drop in any case: today Chromium opens the file in a new tab (tried).
- **Rights and activity log**: `files:write`, checked for each part, and one `upload.file` for each file with the user of the host and `origin`: `terminal` or `desktop`. The recording does not have the file.
- **The keyboard, a phone**: nothing can be dragged there, so both get a button *Upload files* that opens the same panel.

## Steps, with estimated lines without tests

| | Step | Lines |
|---|---|---|
| 1 | Agent: folder and user of a terminal; upload as a user that the server names; Linux | 350 |
| 2 | Server: the question, the user of an upload, activity log; the page for terminals | 500 |
| 3 | Desktops: VNC on Linux, then RDP on Windows with the name of the connection and the session's token | 450 |
| 4 | Folders, also in *Files*, if wanted; guide in both languages | 250 |

**Main risk:** a file in the wrong place, or written as root into a folder that somebody else controls. Hence: sure or ask, and as the user.
**To be tried before step 3:** the name with our own RDP client; an agent that runs as a service; xrdp, Wayland and macOS.

## Questions

1. **If we are sure, does the upload start at once?** You drop a drawing on the terminal in `/srv/share`. (a) At once: the folder was shown while you held the file. (b) Always a panel with a button first. **Recommended: a.** *Cancel* is there, and nothing is replaced without a question.
2. **Folders?** (a) Yes, up to 1,000 files, also in *Files*, as the last step. (b) No: the page says that a folder must be packed first. **Recommended: a.**
3. **A desktop of `anna`, and a role that names `deploy`?** (a) The page asks for a folder and writes as `deploy`. (b) Refused. **Recommended: a.** The file then belongs to `deploy`, and anna may not be able to open it, which the page says.
4. **macOS?** (a) Always ask, and write as *Files* does, until somebody needs more. (b) Try it on a real Mac first. **Recommended: a.**
