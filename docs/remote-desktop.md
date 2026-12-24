# Remote desktop

See the desktop of a host in the browser, and use it with mouse and keyboard. The
desktop must already run on the host as a VNC server: Platypus does not start or
install one. The agent connects to it on the host itself, so its port does not
have to be open to the network.

[中文](zh/remote-desktop.md)

- [Turn it on](#turn-it-on)
- [Prepare a host](#prepare-a-host)
- [Open a desktop](#open-a-desktop)
- [What to know before](#what-to-know-before)
- [When a desktop ends](#when-a-desktop-ends)
- [If it does not open](#if-it-does-not-open)

## Turn it on

It is off until it is on in both places:

1. **The server**: *Admin → Settings → Remote desktop* (needs `admin:settings`).
2. **The project**: *Settings → Remote desktop* in the project (needs
   `projects:settings`). Here are also:
   - **Desktops of the hosts**: the ports where a host may have one, at first
     `vnc:5900`. A second desktop is usually `vnc:5901`. No other port can be
     opened, and only on the host itself.
   - **Send the clipboard**, off at first. See
     [what to know before](#what-to-know-before).

Then everyone whose role has `desktops:open` can open these desktops on every host of
the project. **Only Admin has it** at first; add it to other roles under *Admin →
Access control*. See [permissions](permissions.md#built-in-roles).

An agent started with `--no-forwarding` opens no desktop either.

## Prepare a host

Any VNC server will do that signs in with a VNC password, or without one. Let it
listen on `127.0.0.1` only: the agent is on the same machine.

| System | For example |
|---|---|
| Linux, a desktop of its own | TigerVNC: `vncpasswd`, then `vncserver -localhost yes :1` is port 5901 |
| Linux, the screen that is there (X11) | `x11vnc -storepasswd`, then `x11vnc -localhost -forever -usepw -display :0` is port 5900 |
| macOS | *System Settings → General → Sharing → Screen Sharing*, with *VNC viewers may control screen with password*. Not tried yet |
| Windows | A VNC server such as TightVNC, which must be told to accept connections from the same computer (*Allow loopback connections*). Not tried yet |

A desktop that offers only encrypted sign-ins (VeNCrypt, RA2) cannot be opened. The
way from the browser over the server to the agent is encrypted in any case.

## Open a desktop

Open the host, then *Remote desktop*, choose the desktop and **Connect**. If the desktop
asks for a password, it is the one of the VNC server, not yours of Platypus.
Platypus does not store it.

- **Full screen**, and **Ctrl+Alt+Del**, which your own computer would keep for itself.
- **The box beside them** is for an input method, for example for Chinese: write there
  and press Enter. TigerVNC takes every character; other servers may take only those of
  their keyboard layout.
- **Quality**: choose *For slow networks* if the picture lags.
- **The size** of the desktop follows the page if the VNC server can do that. Otherwise
  the picture is made smaller.
- **Paste** with the button or with Ctrl+V (Cmd+V), if the project sends the clipboard.

For a whole day of work a VNC program of your own is better: open a tunnel with
[port forwarding](port-forwarding.md).

## What to know before

- **A desktop may be somebody else's open session.** With x11vnc and macOS you see what
  the person at the screen sees, and act as that person. Platypus tells them nothing.
- **Who may open a desktop can do on the host what its user can do**, also in a
  terminal on that desktop, without the permission `hosts:exec`.
- **The clipboard is a way out for data.** With the switch on, text that is copied on the
  host comes to the computer of the viewer. The server enforces the switch. A screen can
  always be photographed.
- **A VNC password is weak.** It has at most 8 characters. The password itself is not sent, but
  who reads the traffic on the host, or has taken over the server, can find it from
  the sign-in.
- **The activity log** has who opened which desktop, how long it was open and why it
  ended, not what was on it.

## When a desktop ends

At once when you sign out or lose the permission, when remote desktop is turned off for
the server or the project, when its port is removed from the list, or when the host is
removed. Also when the agent or the server restarts: connect again. The desktop on the
host and its programs go on.

A user can have 10 desktops open at the same time.

## If it does not open

| The page says | What to do |
|---|---|
| No desktop answers on this port | Is the VNC server running, and on this port? On the host: `ss -ltn`. It must listen on `127.0.0.1` |
| It cannot be shown | The program on this port is not a VNC server, or offers only sign-ins that Platypus does not have |
| The desktop refused the sign-in | The password of the VNC server is wrong. After a few wrong ones many servers wait before they allow another try |
| The agent does not connect to ports | [Upgrade the agent](upgrading.md), or it was started with `--no-forwarding` |
