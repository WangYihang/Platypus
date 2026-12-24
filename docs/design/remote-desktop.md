# Remote desktop in the browser (#645)

**Status: trial done, not decided.** Can the desktop that a host already has
(RDP on Windows, VNC on Linux and macOS) be opened in the web UI, with open
source clients and through the agent's connection? The prototype is in the
commits before this one and is not to be merged.

**Result: yes.** Server and agent add no delay that could be measured. VNC is
ready to be built. RDP works too, but has **not been tried with a real
Windows**, and with today's client the server gets to see the RDP password.

![VNC, with Chinese from the text box](../screenshots/remote-desktop-vnc.webp)
![RDP with NLA](../screenshots/remote-desktop-rdp.webp)

## Clients

| | noVNC | IronRDP (web) | Guacamole | FreeRDP (wasm) |
|---|---|---|---|---|
| Protocols | VNC | RDP | RDP, VNC, SSH | RDP |
| Licence (ours: LGPL-3.0) | MPL-2.0, fits | MIT or Apache-2.0, fits | Apache-2.0, fits | Apache-2.0, fits |
| Last releases | 1.7.0 April 2026, 1.6.0 March 2025 | 0.12.1 and 0.12.0, Dec. and Nov. 2026; not 1.0, interface still changes | 1.6.0, June 2025 | 3.35.0 and 3.34.2, Dec. 2026; web since Nov. 2026 |
| In the browser, gzip | 56 kB | **2.3 MB** (brotli 1.7 MB) | not measured | no package, to be built |
| What the server does | carries bytes | RDCleanPath: passes on the first message, does TLS, then carries bytes (170 lines) | runs **guacd, a service in C**, 129 MB image, which gets the password | carries bytes; TLS and NLA should end in the browser. Needs COOP and COEP headers |
| Clipboard | text | text, HTML, pictures, files | text, files through a drive | text at least |
| Keys | the character and the key | the key; or the character (Unicode mode) | the character, layout set on the server | not looked at |
| Chinese input method of the browser | no | no | yes, only in its own web app | not looked at |
| Changes the desktop's size | yes | yes | yes | not looked at |
| Touch | gestures as mouse | none of its own | yes | not looked at |

This is from their code and documents; what was tried is below.

Left out: KasmVNC, Selkies, xpra (need their own server on the host), grdpwasm
(GPL-3.0), RustDesk and Teleport (AGPL-3.0), mstsc.js, grdp and Myrtille (no
commits since 2023 or longer). The npm package `guacamole-common-js` is not
published by Apache.

**Choice: noVNC and IronRDP.** guacd would be a second service to run and to
patch, and holds every password. FreeRDP's web client is new; it would solve
the password problem below, so look at it again before RDP is built.

## What was measured

Real server and agent in containers, web UI in headless Chromium, all on one
machine with 4 cores; desktop 1104x700 (x11vnc 1280x800). One run each, 40 keys
and 8 s of scrolling. *Delay*: from the key press in the page to the frame that
shows the result. *Scrolling*: text and pictures over the whole desktop, drawn
60 times a second, which is a hard case. The slow line, 50 ms round trip and 5
Mbit/s, is between agent and server.

| | Delay, median / 90 % | Pictures/s | Mbit/s | CPU server / agent (% of one core) |
|---|---|---|---|---|
| TigerVNC **without Platypus** | 27 / 33 ms | 57 | - | - |
| TigerVNC | 27 / 34 ms | 55 | 59 | 19 / 20 |
| x11vnc | 58 / 75 ms | 21 | 20 | 11 / 12 |
| xrdp | 28 / 35 ms | 25 | 58 | 18 / 19 |
| **Slow line:** TigerVNC | 73 / 81 ms | 5 | 4.6 | 6 / 3 |
| TigerVNC, lower quality | 72 / 81 ms | 9 | 4.8 | 6 / 3 |
| x11vnc | 107 / 119 ms | 4 | 3.6 | 5 / 3 |
| xrdp | 80 / 102 ms | 2.4 | 5.2 | 7 / 3 |

- On the slow line typing and clicking are fine; a scrolling page is not. After
  scrolling stops, the picture is right after 0.25 to 0.5 s with VNC, 2.3 s with
  xrdp.
- Opening takes 0.2 s (VNC) and 1 s (RDP); on the slow line 0.9 s and 1.0 to 1.5 s.
- An idle desktop sends nothing.
- NLA was tried with FreeRDP's shadow server, as xrdp has none. It works. That
  server sends 15 to 58 Mbit/s even when idle, so its speed says nothing about
  Windows.

**Also tried**

| | TigerVNC | xrdp | FreeRDP shadow |
|---|---|---|---|
| Keys with Shift, signs | yes | yes | yes |
| Input method on the desktop itself | no | no | no |
| Chinese through a text box beside it | yes | no: it drops what its layout lacks | no |
| Clipboard with Chinese, both ways | yes | yes | no |
| New size with the window | yes | yes | no |

For RDP the text box sends Unicode keys, which Windows should take; not tried.
The host's own input method, driven by plain keys, always remains.

**Not tried:** Windows (needs a VM without KVM here, or a paid machine), macOS
(noVNC knows Apple's sign-in type 30, not 33, 35 or 36), H.264, sound, other
keyboard layouts than US, a phone or tablet, a desktop through several
replicas, a slow line between browser and server.

## Security

- **Who.** A permission of its own, `desktops:open`, and like port forwarding
  a switch for the server and one per project, both off. Not `hosts:exec`: a
  desktop may be somebody else's open session. Who has only this right still
  gets a shell if the desktop lets them in, so it is no smaller right.
- **Where to.** Only `127.0.0.1` of the host, and only ports that the
  project's admins list (at first 3389 and 5900). The prototype takes any port
  from its user: that would be port forwarding without its rules. The server
  ignores the address that the client asks for.
- **The password** is typed in the browser and kept only until the connection
  stands. The server neither stores nor logs it. But it passes through:

  | | What the server gets |
  |---|---|
  | VNC password | challenge and answer. The password has at most 8 characters and can be found from these |
  | RDP without NLA | the password, readable |
  | RDP **with NLA** | **also readable.** NLA protects it, but IronRDP sends it once more afterwards (Client Info), inside the TLS that the server ends |

  Both were checked in the bytes. A way out: an option in IronRDP that leaves
  it out after NLA (ours to propose or to build), or a client with TLS in the
  browser. Whoever controls the server also controls the page that asks for the
  password, so this protects against leaks, not against a taken-over server.
- **The server could read the screen**, the keys and the clipboard, as with a
  terminal. Between browser, server and agent everything is encrypted.
- **The desktop's certificate** (RDP) is not checked by the prototype. The
  agent connects on loopback, so only somebody on the host could be in between.
  Remember its fingerprint for each host and warn when it changes.
- **The clipboard is a way out** for data, and into the host. A switch per
  project, off at first, that the server enforces for VNC by dropping these
  messages; for RDP it would have to refuse the clipboard's channel. The screen
  itself can always be photographed.
- **Recording** as with terminals: possible, as the bytes can be kept and
  played with the same client. Light work (typing, listings, one window moved)
  made 23 MB an hour with TigerVNC and 159 MB with xrdp; steady scrolling would
  make about 27 GB. It would hold the RDP password and every key typed. Not in
  the first version, and the page says that nothing is recorded.
- **Activity log:** `desktop.open` (who, host, protocol, port) and
  `desktop.close` (duration, bytes each way, reason). Neither holds content.
- **Ending it.** Taking away the role or the membership ended an open desktop
  after 14 s, by the check of terminals (every 15 s). With the event that
  tunnels use it is at once.
- An agent with `--no-forwarding` offers no desktop either.
- WebAssembly in a `data:` URL needs `data:` in the `connect-src` of the
  content security policy; a file of its own avoids that.

## Or `platypus-cli forward` and one's own client?

| | In the browser | `forward` with one's own client |
|---|---|---|
| To install | nothing | the CLI and a client |
| To set up | a switch | port forwarding on, a `host` entry among the targets |
| Right it needs | for desktops only | for tunnels, to all listed targets |
| RDP password | the server could read it | with NLA and TLS from end to end |
| Input methods, sound, several screens, touch | little or none | what the client has |
| Speed | the same way through server and agent | the same way |

**Good enough for a look, a click, a repair**, and better for that: one click, from
any machine, with a right for this alone. For a day's work, and wherever the server
must not see the password, one's own client stays better. The page should say
so and link to port forwarding.

## First version

**Has:** VNC and RDP, a page beside the terminal, full screen, Ctrl+Alt+Del,
size that follows the window, the text box for input methods, a choice of
quality for slow lines (VNC), permission, switches, ports, activity log, ending
at once.

**Leaves out:** recording, files, sound, printers, several screens, sharing or
only watching a session, passwords that Platypus keeps, starting or installing
a desktop on the host, touch beyond what noVNC has.

## Steps

1. Try RDP with a real Windows (10 or 11, Server) and VNC with a Mac. If
   Windows fails, only VNC is built.
2. Server: permission, switches and ports (one migration), the operation,
   ending by event, limits, activity rows, RDCleanPath with tests and fuzzing.
3. Web UI with VNC: page, text box, clipboard switch, both languages.
4. The RDP password: an option in IronRDP, or FreeRDP's client. Then RDP in the
   web UI.
5. Docs (hardening, permissions), notices of the licences, e2e with TigerVNC
   and xrdp in containers.

noVNC has a top-level `await`, which makes the bundler split the first load into
about 90 files and grow by 32 kB, for every page. It has to be bundled on its own.

## Again

`scripts/desktop_lab`: `lab.py` starts everything (how is in its first lines),
`measure.mjs`, `probe.mjs`, `access.mjs`, `work.mjs` and `idle.mjs` are the
tables above. The desktops there have passwords of the test, on loopback only.
