# Remote desktop

See the desktop of a host in the browser, and use it with mouse and keyboard. The
desktop must already be there, as the Remote Desktop of Windows (RDP) or as a VNC
server: Platypus does not start or install one. The agent connects to it on the host itself, so its port does not
have to be open to the network.

[中文](zh/remote-desktop.md)

- [Turn it on](#turn-it-on)
- [Prepare a host](#prepare-a-host)
- [Open a desktop](#open-a-desktop)
- [What to know before](#what-to-know-before)
- [The recording](#the-recording)
- [When a desktop ends](#when-a-desktop-ends)
- [If it does not open](#if-it-does-not-open)

## Turn it on

It is off until it is on in both places:

1. **The server**: *Admin → Server settings → Remote desktop* (needs `admin:settings`).
2. **The project**: *Settings → Remote desktop* in the project (needs
   `projects:settings`). Here are also:
   - **Desktops of the hosts**: the ports where a host may have one, at first
     `vnc:5900`. A second desktop is usually `vnc:5901`, and a Windows host has
     `rdp:3389`: add it if you need it. No other port can be opened, and only on the
     host itself.
   - **Send the clipboard**, off at first. See
     [what to know before](#what-to-know-before).

Then everyone whose role has `desktops:open` can open these desktops on every host of
the project. **Only Admin has it** at first; add it to other roles under *Admin →
Access control*. See [permissions](permissions.md#built-in-roles).

An agent started with `--no-forwarding` opens no desktop either.

## Prepare a host

**Windows** has all that is needed, except on the Home editions: turn on *Settings →
System → Remote Desktop*, and leave *Require devices to use Network Level Authentication*
on. Without it Platypus refuses, as the server could then read the password. Who signs in
must be an administrator or in the group *Remote Desktop Users*. Tried with Windows
Server 2022. xrdp on Linux has no such sign-in: use VNC there.

For the others any VNC server will do that signs in with a VNC password, or without one. Let it
listen on `127.0.0.1` only: the agent is on the same machine.

| System | For example |
|---|---|
| Linux, a desktop of its own | TigerVNC: `vncpasswd`, then `vncserver -localhost yes :1` is port 5901 |
| Linux, the screen that is there (X11) | `x11vnc -storepasswd`, then `x11vnc -localhost -forever -usepw -skip_lockkeys -display :0` is port 5900. Without `-skip_lockkeys`, Caps Lock turns small and capital letters round |
| macOS | *System Settings → General → Sharing → Screen Sharing*, with *VNC viewers may control screen with password*. Not tried yet |

A desktop that offers only encrypted sign-ins (VeNCrypt, RA2) cannot be opened. The
way from the browser over the server to the agent is encrypted in any case.

## Open a desktop

Open the host, then *Remote desktop*, choose the desktop and **Connect**. If the desktop
asks for a password, it is the one of the VNC server, not yours of Platypus.
Platypus does not store it.

- **Full screen**, and **Ctrl+Alt+Del**, which your own computer would keep for itself.
- **The box beside them** is for an input method, for example for Chinese: write there
  and press Enter. TigerVNC takes every character; other servers may take only those of
  their keyboard layout, and QEMU drops the rest without a word. Pasting
  takes every character with TigerVNC, but not with x11vnc. If the desktop says that its
  Caps Lock is on, as QEMU and TigerVNC do, it is turned off first; with others it may swap
  small and capital letters.
  A long text is typed at the speed that the desktop can follow, about 50 characters a second, and
  can be cancelled. Until it is through, the desktop takes no other keys or clicks.
- **Quality**: choose *For slow networks* if the picture lags. If your connection suddenly gets
  very slow, keys may wait up to a minute behind the pictures that are on their way.
- **If the connection is lost**, for example as the computer slept or a phone changed its network, the page
  connects again by itself. What was open on the host is still there. If the desktop wants a password, the page asks
  for it again: Platypus does not keep it. If nothing arrives
  any more, the page says so over the picture within 15 seconds; this goes away when the line is back.
- **The size** of the desktop follows the page if the VNC server can do that. Otherwise
  the picture is made smaller.
- **Paste** with the button or with Ctrl+V (Cmd+V), if the project sends the clipboard, up to
  1 MiB at once. QEMU shares its clipboard only if it runs with `qemu-vdagent` and the guest
  with `spice-vdagent`.

- **Files**: drag them onto the picture, and they go to the downloads folder of who is signed in there. See
  [Drag files in](transfers.md#drag-files-in).

For a whole day of work a VNC program of your own is better: open a tunnel with
[port forwarding](port-forwarding.md).

### Windows

You sign in before the desktop opens, with an account of the host or of its domain
(`DOMAIN\name`). The password goes to the host encrypted, so the server cannot read it, and
Platypus does not store it.

**The certificate.** The first time, the page shows the fingerprint of the desktop's
certificate, with a command that shows it on the host. Compare them: your password goes to
whoever has this certificate. Platypus remembers it for this host, for all users, and asks
again when it changes. The activity log has who accepted one, and which one it replaced.

- Windows shows each account's own session. If the account is in use at the screen of the
  host, that screen is locked, and if somebody else opens the same one, yours ends. Before you connect, the page says who
  has a desktop open on the host already (with `activity:read`).
- **The keys** go to Windows by their place, and Windows reads them by the keyboard layout
  of the session. The box for input methods sends the characters themselves.
  The PowerShell prompt of Windows Server 2022 ignores characters sent that way: use the keyboard
  there, or run `Remove-Module PSReadLine` first. For PowerShell, a [terminal](terminal.md) of
  Platypus is the better choice.
- **There is no clipboard, no sound and no choice of quality** with RDP yet, and the desktop
  keeps the size that it had when it was opened.
- **The picture can lag by some seconds** when very much moves, such as a film on a large screen.

## Sharing a desktop

A colleague can look on at your open desktop, and use its keyboard and mouse if you allow it.
It works as [sharing a terminal](terminal.md#sharing-a-terminal): **Share** above the desktop, **Start
sharing**, and send the link. What is different:

- **Who opens the link sees the whole screen**: every window, notification and program that
  appears while you share.
- **To act they need `desktops:open`** themselves, which only Admin has at first, and a role without a
  [user of the hosts](permissions.md#a-user-of-the-hosts-for-a-role). They act as the account that you
  signed in with; they do not see its password.
- **You come first.** A key or click of yours takes over at once. The other person goes on when you
  have done nothing for 2 seconds. Moving the mouse alone does not take over.
- Each of you sees the pointer of the other, with the name.
- **The clipboard**: who may act can paste text, with VNC and if the project sends the clipboard. What
  is copied on the host goes only to you. But they can paste on the host itself and read it there.
- In [the recording](#the-recording), the pointer and the keys of the other person have their name.
- With a slow connection, the other person skips pictures and goes on with the newest. Yours is not
  held up.

An administrator (`projects:settings`) can look on at a desktop that is not shared, and end it, under
[*Working on this host now*](hosts.md#who-works-on-a-host). You see the name. The activity log has
`desktop.share`, `desktop.unshare`, `desktop.join`, `desktop.leave`, `desktop.typing_begin`,
`desktop.typing_end` and `desktop.end_by_other`. A line above the desktop says
[when somebody restarts what you work on](terminal.md#when-somebody-restarts-what-you-work-on).

## What to know before

- **A desktop may be somebody else's open session.** With x11vnc and macOS you see what
  the person at the screen sees, and act as that person. Platypus tells them nothing.
- **Who may open a desktop can do on the host what its user can do**, also in a
  terminal on that desktop, without the permission `hosts:exec`.
- **The clipboard is a way out for data.** With the switch on, text that is copied on the
  host comes to the computer of the viewer. The server enforces the switch. A screen can
  always be photographed.
- **What the clipboard carries depends on the VNC server.** TigerVNC and wayvnc share it both
  ways, also Chinese text. x11vnc only takes plain Latin text and sends nothing back.
  TigerVNC ignores a pasted text of more than 256 KiB, unless its option `MaxCutText` is raised.
- **A VNC password is weak.** It has at most 8 characters. The password itself is not sent, but
  who reads the traffic on the host, or has taken over the server, can find it from
  the sign-in.
- **The sign-in of Windows** passes through the server encrypted. Who has taken over the
  server cannot read the password from it, but can try out guesses against it: a long
  password withstands that.
- **The activity log** has who opened which desktop, how long it was open and why it
  ended. What was on it is in [the recording](#the-recording).

## The recording

**Every desktop is recorded: the picture, and every key, click and pasted text,
passwords too.** The page says so before you connect and while the desktop is open. The
sign-in at the desktop is not recorded.

If the recording cannot begin, the desktop does not open. If an administrator has turned
*Recording* off for the server, it opens, and the page says that it is **not** recorded;
the activity log notes it too.

*Activity → Recordings* has the recordings beside those of terminals. **Preview** plays
one: with the pointer, a ring at each click, and the keys at the lower edge. You can
jump, play at up to 8 times the speed, skip pauses, and hide the keys.

- `recordings:read` is enough for the picture, the pointer and the clicks. **The keys and
  pasted texts take `recordings:read-input`**, which only Admin has at first; each look at
  them is in the activity log as `recording.input_read`. What the screen showed is in the
  picture for everybody, as it is with terminals.
- **With RDP, the keys are written as on a US keyboard**, because Windows is told only their
  places. On another layout some characters are different ones; what the host made of them
  is in the picture.
- Half a minute of work in a terminal took about 1 MB, a desktop where nothing
  happens takes almost nothing. When there is more than 1 GB an hour, such as a film, the
  recording keeps one picture every 5 seconds until it is calm again; the time line and
  the input go on.
- There is no limit of size or time. If the server cannot write for a while, for example
  because its disk is full, the desktop goes on, and the recording goes on when it can.
- The player marks where pictures were thinned out or are missing, and says so there.
- If the server stops at once, up to the last 10 seconds can be missing.
- They are kept and deleted as [those of terminals](object-storage.md#turning-recording-off-and-retention).
  A recording plays only in Platypus.

## When a desktop ends

At once when you sign out or lose the permission, when remote desktop is turned off for
the server or the project, when its port is removed from the list, or when the host is
removed. Also when the agent or the server restarts: connect again. The desktop on the
host and its programs go on.

Windows ends one too, and the page says why: you signed out there, an administrator
disconnected you, somebody else opened the same account, or Windows restarts, for example.
The recording is complete then.

It does not end by time: it may be open for hours, also in a tab in the background. But
it ends with your sign-in to Platypus. That lasts as long as you use the web UI or have a
desktop or a terminal open, and 30 days at the most.

A user can have 10 desktops open at the same time, on each server process: with several
replicas, 10 on each of them.

## If it does not open

| The page says | What to do |
|---|---|
| No desktop answers on this port | Is the VNC server running, and on this port? On the host: `ss -ltn`. It must listen on `127.0.0.1`. On Windows: is *Remote Desktop* turned on in the settings? |
| Windows ended the desktop, with a number | The number is one of the [error codes of RDP](https://learn.microsoft.com/openspecs/windows_protocols/ms-rdpbcgr/a21a1bd9-2303-49c1-90ec-3932435c248c), which says why |
| It cannot be shown | The program on this port is not a VNC server or a Windows desktop, or offers only sign-ins that Platypus does not have. The text after it says which |
| The user name or the password is wrong | For an account of a domain write `DOMAIN\name`. After several wrong ones Windows locks the account for a while |
| This account may not sign in at the desktop | Add it to the group *Remote Desktop Users* on the host |
| The desktop refused the sign-in | The password of the VNC server is wrong. After a few wrong ones many servers wait before they allow another try |
| The desktop does not open, as it cannot be recorded | Is the disk of the server full? The log of the server has the reason |
| The agent does not connect to ports | [Upgrade the agent](upgrading.md), or it was started with `--no-forwarding` |
