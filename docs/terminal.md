# The web terminal

**Open terminal** on a host's page starts a shell on that host, in the
panel at the bottom. A host can have several terminals open at a time.
Closing one ends its shell.

On a [new host](hosts.md#a-new-host) the terminal says that the host is being prepared, and opens by itself
as soon as it can.

The shell runs as the user the agent runs as, often root. `TERM` is
`xterm-256color` when neither the agent's environment nor the request
sets it (Linux and macOS).

On Windows the terminal uses ConPTY, which needs Windows 10 1809 or
Windows Server 2019. An older Windows answers with an error that says so.

## Choosing the shell

By default the server tries the usual shells of the host's system and
opens the first one that starts:

| System | Tried in this order |
| --- | --- |
| Linux, BSD | `/bin/bash`, `/bin/sh` |
| macOS | `/bin/zsh`, `/bin/bash`, `/bin/sh` |
| Windows | `powershell.exe`, `cmd.exe` |

The arrow beside **Open terminal** opens another one: a common shell of
that system, or **Custom shell…** with any path, such as `/usr/bin/fish`.
A shell you name has no fallback. If the host does not have it, or the
agent's plugin may not run it, the terminal closes and shows the agent's
error.

The browser remembers the last shell that started, for each host, and
uses it for the next terminal there. **Default** goes back to the list
above. A remembered shell that no longer starts is forgotten.

In a container of the host, [the button in the list of containers](inventory/software.md#container-terminal)
opens the shell.

## How long a terminal stays open

A terminal does not need your browser. Close the page, put the phone away or lose the network: the shell goes on, and the
page comes back to it by itself with the screen as it is then.

- **On another device** the panel has a tab for each of your open terminals. The one that you open moves to this device; the
  other one says so, and **Continue here** moves it back. The size is that of the device that has it.
- **The x ends the shell**, as `exit` does. Closing the page does not.
- It also ends when you sign out where you used it last, lose the permission, when the agent or the server restarts, or
  after 24 hours in which none of your devices had it.
- You can have 16 terminals open, in all projects together.
- A program that prints without end is slowed down to 1 MB/s once it has printed 256 MB with nobody there, and to 64 KB/s after 4 GB, because all of it is recorded.
- **From the command line** you come back to the same terminals with [`platypus-cli terminal attach`](command-line.md#leave-a-terminal-and-come-back).
  A terminal that `platypus-cli` or an SDK opens ends with its connection, unless it is opened with `--keep`. An access token cannot keep one, nor see or end yours.

Your sign-in ends 24 hours after you last used the web UI. A terminal that a browser shows or a
[remote desktop](remote-desktop.md) counts as use. 30 days after you signed in it ends in
any case, and what is open ends with it.

## On a phone

Under the terminal are the keys that the keyboard of a phone does not have: Esc, Tab, Ctrl, Shift, Alt, the arrows, and
characters that are hard to reach.

- **Ctrl, Shift and Alt** hold for the next key and are white meanwhile. Ctrl, then C on the keyboard, is Ctrl+C. Tap again to
  let go. An arrow repeats while you hold it.
- **Paste** needs a server with HTTPS. The browser may ask you first.
- **Select text**, above the terminal, shows what it has printed as plain text. Hold a word to select and copy as anywhere on the
  phone, or choose **Copy all**, which needs HTTPS. **Done** or Back returns to the terminal, which has gone on meanwhile.
- While the keyboard is open, the page shows only the terminal.
- With two or more terminals, their tabs have a row of their own.

## Sharing a terminal

A colleague can look on at your running terminal, and type in it if you allow it.

1. Select **Share** in the bar of the terminals, then **Start sharing**, and send the link.
2. Who opens it sees the screen as it is and everything that comes after, in the size of your
   window. The lines above the screen stay with you, and so does what you type unless the
   terminal shows it. Up to 10 people can look on; the bar says how many, and the button who.
3. To type, they select **Ask to type**, and you answer above your terminal. One person at a
   time types beside you. **Take back** ends it at once.

The link is no key: it opens only for somebody who can sign in and has `hosts:read` and
`recordings:read` in the project. To type they need `hosts:exec` on the host themselves. Their
keys go to your shell, with its user, so allow it only to people you would give that shell.
Somebody whose role [names a user of the host](permissions.md#a-user-of-the-hosts-for-a-role) types only in a
terminal that runs as that user; in any other they can look on.

While you are away the others can still look on. The right to type also ends when either of you closes the page or loses the
connection, and when they lose a permission. **Stop sharing** sends everybody away; the terminal stays open.
Files with `sz` and `rz` go to and from your browser only.

An administrator (`projects:settings`) sees **Look on** and **End** beside each terminal under
[*Working on this host now*](hosts.md#who-works-on-a-host), shared or not. You see the name of who
looks on, and of who ended it. A terminal of the command line has no page that could show a
name, so nobody can look on there.

The recording shows who typed: the player has the name of a guest before their keys. The
activity log has `shell.share`, `shell.unshare`, `shell.join`, `shell.leave`,
`shell.typing_begin`, `shell.typing_end` and `shell.end_by_other`.

### When somebody restarts what you work on

A line above your terminal says when a colleague restarts or stops a service, a container or
the host, installs updates, or upgrades, stops or removes the agent. It comes as they
begin, says for ten seconds how it ended, and then goes. When the server does not learn how it
ended, it goes without that.

## Recordings

A recording holds what the terminal showed and what was typed. Everybody with
`recordings:read` in the project can play and download what it showed; the
built-in roles Viewer, Operator and Admin have it. See
[turning recording off and how long recordings are kept](object-storage.md#turning-recording-off-and-retention).

The bar of the terminals says whether the open one is recorded. A terminal also opens
when its recording cannot begin, for example because the disk is full: the bar says so,
and the activity log has a row `shell.unrecorded`. If the server cannot write for a while
later on, the player has a mark on the time line where something is missing, and the
details of the recording say for how long.

A shell of [your own `ssh`](ssh-tools.md) is recorded too, by the same
rules. [What is not recorded there](ssh-tools.md#what-is-recorded-and-what-is-not):
VS Code, `scp`, and commands without a terminal.

### What was typed

What was typed can hold passwords that the terminal did not show, so it has a
permission of its own, `recordings:read-input`. By default only Admin has it, and
you can give it to other roles and tokens. It covers all recordings, old ones too.

Who has it sees **Download with input** beside the normal download. That file is
complete: in asciinema's format, the lines with `"i"` are the input. The player on
the page shows them the keys at the lower edge while it plays; **Show keys** below it
hides them. Each look at the input, played or downloaded, is in the activity log as
`recording.input_read`, and so is one that was refused. All others see the screen only.

In the API, `GET .../recordings/{id}/cast` is the screen, for everybody, and
`GET .../recordings/{id}/cast_with_input` the complete file.

## Dropping files

Drag files or folders onto a terminal: they go to the folder that its shell is in. See
[Drag files in](transfers.md#drag-files-in).

## Sending files with rz and sz

In the web UI a terminal can move files with `sz` and `rz`, from the
package `lrzsz` on the host. This suits a small file on a host you are
already working on; for folders and large files use the **Files** page.

- `sz report.pdf` offers the file. **Save** downloads it, and with it the
  other files of the same command (`sz *.log`), up to 1 GiB each. A larger
  one asks again.
- `rz` asks for files. **Choose files…** sends them to the current
  directory. `rz` keeps a file that exists; `rz -y` overwrites it.

**Cancel**, or Ctrl+C in the terminal, ends a transfer, and the shell is
ready again. It also ends when the page is closed or loses the connection. A canceled or failed transfer starts over; it cannot resume.

`sz` needs the permission `files:read` and `rz` needs `files:write`, as on
the **Files** page. Each file shows in **Transfers** and in the activity
log. A recording of the terminal keeps the name and the size, not the
content.

A file that contains the start of a transfer, such as a captured terminal
session, looks like `sz` or `rz` when you print it. The terminal pauses for
up to 2 seconds and then goes on. Until you enter another line it
recognises no transfer: after `cat session.log; sz a.txt`, run `sz a.txt`
again. If `sz` starts only after the pause, it shows `rz` and a line of
protocol text and waits: press Enter, and the offer comes within about 10
seconds.

`sz` prints nothing, or some protocol text, when it can open none of its
files: check the name.

Limits: less than 4 GiB a file and 1000 files a command. The browser holds
a download in memory until it is complete. A file whose size is not known
(`sz -`) may have 1 GiB. It does not work on Windows
hosts, nor inside `tmux` or `screen`.

## When a terminal closes by itself

A message says why:

- **The connection to the host was lost**: the agent stopped or its network
  broke. Open a new terminal once the host is online again.
- **The agent connected again**: a newer connection of the same agent
  replaced the one the terminal ran on. Once in a while that is a network
  that dropped and came back.
- **The project was deleted**, and the host with it (close code 4004, `ended`).
- **Somebody ended it**: an administrator of the project, whose name you see (close code 4004,
  `ended_by:` and the name).
- **Your access ended** (close code 4004, `access_ended`): you signed out,
  your session or token was revoked or expired, or your role no longer has
  `hosts:exec` in the project. An open terminal is checked every 15 seconds.
  A file transfer that is running then is cut the same way. A transfer
  with `sz` or `rz` ends too when only `files:read` or `files:write` is
  gone; the terminal stays open. While the
  server cannot read its database, both keep going for up to 5 minutes.
- **Nobody had it open for 24 hours** (close code 4004, `unattended`).

A terminal in which nothing happens stays open. A restart of the server or the agent ends it: run what must survive that in
`tmux` or `screen`.

If terminals close again and again, a few seconds to a minute after they
open, two agents with the same identity are running and keep cutting each
other's connection. The host's page then shows a warning. To find them:

- On the host, `pgrep -af platypus-agent` lists the running agents. Keep
  one and stop the other: `kill <pid>`, or stop its service.
- The server's log has a `link.displaced` line for every connection that
  was replaced and one `link.duplicate_agent` line about it, both with the
  addresses of the two agents (`client_ip`, `previous_client_ip`). Two
  addresses mean two machines: one is a copy of the other, agent included.
  On the copy, stop the agent, delete its data directory
  (`~/.platypus/agent` by default) and run an install command.

An agent of this version does not start beside another one with the same
[data directory](agent-link.md#one-agent-per-data-directory).
