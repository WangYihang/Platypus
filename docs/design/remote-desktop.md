# Remote desktop in the browser (#645)

**Status:** VNC and RDP are built, recorded with all input, and with a player:
see [remote desktop](../remote-desktop.md), and for RDP [what was built](#rdp-as-it-was-built).
What follows is the trial. It asked: can the desktop that a host already has
(RDP on Windows, VNC on Linux and macOS) be opened in the web UI, with open
source clients and through the agent's connection? Its prototype is in the
history of the branch `claude/645-remote-desktop` and was not merged.

**Result: yes.** Server and agent add no delay that could be measured. VNC is
ready to be built. RDP works too, but has **not been tried with a real
Windows**, and with today's client the server gets to see the RDP password. One
recording format and one player serve both; tried, see [Recording](#recording).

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
patch, and holds every password. FreeRDP's web client would keep the password
from the server, but the recording as well: see [The RDP password](#the-rdp-password).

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

  Both were checked in the bytes. What to do: [The RDP password](#the-rdp-password).
- **The server could read the screen**, the keys and the clipboard, as with a
  terminal. Between browser, server and agent everything is encrypted.
- **The desktop's certificate** (RDP) is not checked by the prototype. The
  agent connects on loopback, so only somebody on the host could be in between.
  Remember its fingerprint for each host and warn when it changes.
- **The clipboard is a way out** for data, and into the host. A switch per
  project, off at first, that the server enforces for VNC by dropping these
  messages; for RDP it would have to refuse the clipboard's channel. The screen
  itself can always be photographed.
- **Activity log:** `desktop.open` (who, host, protocol, port) and
  `desktop.close` (duration, bytes each way, reason). Neither holds content.
- **Ending it.** Taking away the role or the membership ended an open desktop
  after 14 s, by the check of terminals (every 15 s). See [Ending at once](#ending-at-once).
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

## Recording

As with asciinema, the server keeps what it passes on, with times, and the same
client plays it. Each hard part was tried once, with `record`, `input` and
`play.mjs` in `scripts/desktop_lab`.

**What is in it.** Everything on the screen, and **all input**: keys, pointer,
clicks, wheel, and text pasted into the desktop. So **typed passwords are in
it**, also those that the screen shows as dots, and what is typed at the login
screen of the host. *Not* in it: the password typed into our own dialog
to open the desktop, sound, files, and what the host puts in the clipboard.
See [The input](#the-input).

**One format for both pictures: RFB, the protocol of VNC** (RFC 6143). A recording is an
RFB stream from the host, which noVNC plays unchanged over a connection that is
only an object in the page.

```
{"version":1,"protocol":"rfb","width":1104,"height":700, ...}\n
block, block, ...     header: seek point or not, first and last ms, packed length
                      content: zstd of (ms, length, RFB message)...
index                 at the end; without it, the player reads the block headers
```

- **Seek points.** Tight and ZRLE share their zlib streams from the first picture
  to the last, so nothing can be played from the middle. The server therefore
  unpacks each rectangle and writes it as stored deflate, which needs nothing
  before it; the block is packed as a whole. And every 30 s in which something
  changed it asks the desktop for a full picture, a normal request of the
  protocol. TigerVNC and x11vnc both answered it. A block starts there, with the
  size and the pointer's shape before it.
- **What the server must understand.** Every rectangle, to know where it ends. So
  it takes out of the client's list the encodings that it does not know, which
  was tried with ZRLE. It does the same with sign-in types; RA2, which encrypts
  the whole session, cannot be recorded and is not offered.
- **RDP is translated.** Its data is no format to keep: IronRDP's replay player
  is not published, plays nothing from xrdp (which sends its pictures by the
  older "slow path", and the player ignores that), and has no EGFX, the way that
  today's Windows sends pictures. Instead IronRDP's decoder runs **in the server**, as
  WebAssembly in wazero, which we have for plugins. It keeps the picture and writes
  the 32x32 tiles that changed, at most 5 times a second, and a full picture
  every 30 s without asking the host. The host's bytes are thus parsed in a
  sandbox. Old recordings do not depend on any version of IronRDP.

| Tried | Result |
|---|---|
| Picture after a jump = picture after playing from the start | the same pixels, at 4 places in each of 8 recordings (Tight, ZRLE, x11vnc, xrdp, NLA, scrolling, with limit) |
| Time of a jump, in recordings of half a minute | mostly 15 to 150 ms, up to 0.3 s; 2.3 s in full scrolling with VNC, where all since the seek point is played |
| 8 times as fast, pauses cut to 0.5 s | in time for ordinary work, same last picture; full scrolling with VNC falls 2.7 s behind |
| File cut off at 60 % | plays to its last whole block |
| Unpacking and packing a VNC recording (gzip) | 20 to 60 ms for 34 s of work, 2.1 s for 30 s with 10 s of scrolling |
| Decoding RDP in wazero | 0.5 s for 36 s of work, 5 s for 33 s with 10 s of scrolling: half a core while it scrolls |

**Sizes.** Typing, long listings, one window moved; and full scrolling:

| | Passed on | Recorded |
|---|---|---|
| TigerVNC, work | 28 MB an hour | 27 MB an hour |
| xrdp, work | 528 MB an hour | 62 MB an hour |
| TigerVNC, 30 s with about 10 s of scrolling | 60 MB | 11 MB (gzip: 55 MB) |
| the same with the limit | 60 MB | 3.8 MB |
| xrdp, the same | 143 MB | 5.6 MB |

The first version of this page said 159 MB an hour for xrdp. That was wrong: the
script's `_` arrived as `-`, so its listings failed there. Blocks of 8 MB
unpacked and zstd are what makes scrolling small; browsers do not all unpack
zstd themselves, `fzstd` (MIT, 65 kB before packing) does.

**Limits.** Fewer pictures, but never an end: decided later by the owner. A desktop
does not end because of its recording, which has no limit of size or time.

1. More than 1 GB an hour, with 10 s in reserve: a VNC recording keeps only full
   pictures, one every 5 s, until it is calmer. Tried: such a file plays and
   jumps like any other. The person at work notices nothing. The player marks
   the stretch. If these alone are 256 MB too much, there are none until time has
   made up for it. RDP needs only its 5 pictures a second.
2. **Parts.** After 64 MB the next full picture begins another file: `<id>/000001.desktop`,
   and so on, and the same for the input after 4 MB. One after the other they are the file
   as above, so the player sees one recording. A complete part goes to the store at once.
3. **If it cannot be written,** the server tries for 5 seconds, while the desktop waits. Then
   pictures are left out until one can be written again; the block after that says so, and
   the player shows it. Up to 1 MB of input waits in memory. A terminal goes on too.
4. **Memory.** The packer writes to the file as the pictures come; the index is a file until
   the end. What is held for a desktop is a piece of a picture, about 256 kB, or one
   rectangle of Tight, at most 4 MB, and the packer's window of 8 MB. Ten desktops that each
   send pictures of 5120x4096 in one rectangle of ZRLE take about 270 MB together.

**Playing.** Speeds 0.5 to 8, "skip pauses" (longer than 2 s, on at first), a time
line with the stretches in which something changed, from the block headers. The
player asks for the index and then only for the blocks it needs, with HTTP
`Range`: from the server, or from the presigned address, for which the bucket's
CORS rules must allow `Range`. Download gives the file; a video is not made.

**Keeping.** As terminal recordings: spool files, then the object store (local or
S3), a row in the same table with a new column for the kind, one list, the same
retention (`recordings.retention_days`), `recordings:read` to see and
`recordings:manage` to delete. The input is a second file of the same recording,
deleted with it, because it has a permission of its own (below). A block is
written at the latest after 10 s, so a crash costs 10 s. After it the server
adds the index and keeps the file, marked as cut off; terminals call it failed.

**The switch and what people are told.** "Record desktops", per project, on at
first, changed only by admins and written to the activity log. An open desktop
keeps the value it began with. If a recording cannot start, the desktop does
not open. Before connecting, and all the time beside the picture, the page says:
"The screen and everything you type and click are recorded, passwords too."
It must be confirmed with Connect, not hidden in a hint. **Somebody
who sits at the host is told nothing by Platypus.** With RDP, Windows locks the
screen there. With VNC they see only that the pointer moves, so the project's
switch for desktops says that telling them is up to the project.

Built differently: there is no switch for each project. The one of the server for all
recordings also covers desktops, and while it is off, the page says that nothing is recorded.

**Later:** search in what was typed, and download.

**Not tried:** the index and zstd in the player (the test files have gzip; zstd was only measured); decoding EGFX in the server (the test program reads only plain
bitmaps, and Windows would normally use EGFX); long recordings; a real bucket;
RRE, Hextile, Zlib, JPEG and H.264 from VNC, which the server would not offer.
IronRDP can be told to ask for plain bitmaps, which the decoder read. But with
FreeRDP's server that mode smeared the text, live as well as recorded, and it
doubled the data from xrdp. So it is only the second choice for Windows.

### The input

One line of JSON for each event, in a file beside the pictures, by the same clock:

```
[5235, 0, "down", 120, "x", 45]       ms, who, kind, key, text if it is known, scancode if sent
[3757, 0, "buttons", 200, 48, 1]      place and which buttons are down
```

- **Read by the server** from the bytes that it passes on, not reported by the page:
  a changed page could leave things out. Tried with VNC and xrdp: all 96 keys and
  both clicks of the test were there, and neither desktop's password was. The sign-in
  is a part of the stream of its own, which the reader skips: for VNC everything
  before the first message, for RDP all but the input messages.
- **Key and text.** VNC sends the character, so the text is right. RDP sends the place
  on the keyboard, so the text is worked out from the layout that the client
  announced: right for the common layouts, a guess for dead keys and for input
  methods on the host. The key is always kept as well. Characters
  from the text box come as text in both. The test knew only the US layout.
- **Pointer.** Clicks and wheel complete, with the exact place. Moves at most 10 a second
  and the last one before a rest; the player draws a line between them.
- **Size:** 1.2 kB packed for half a minute of work, 130 kB an hour. So the input is never
  thinned out by the limit on pictures.
- **Playing.** The player draws the pointer, a ring at each click, and the last keys
  pressed in a strip below (Ctrl+C as such, not over the picture). **Search:** the
  file is small, so the page loads it whole and looks in the typed text; each hit
  jumps to 2 s before its first key. Tried: `x86` was found at its three moments. Text corrected
  with Backspace is searched both as typed and as corrected.
  Not tried: drawing the pointer and the keys, the wheel, search with corrections.
- **Clipboard.** Text pasted into the desktop is input and is recorded, up to 64 kB for each
  paste; beyond that its length and SHA-256. Files and pictures: name, kind and size
  only. What this costs:
  - *Only a real paste may count.* The prototype sends the clipboard whenever the
    desktop gets the focus, as the test showed. Then a password copied for something
    else would be recorded without ever being pasted. So the page sends it only
    on Ctrl+V, Cmd+V or a Paste button. For RDP the host asks for the content when
    something is pasted there, and only this answer is recorded.
  - *Work:* VNC is one message, and one more kind packed with zlib. RDP needs a parser for the
    clipboard's channel (CLIPRDR, in pieces), the largest part of the input's work. The
    switch for the clipboard needs the same parser to refuse it, so it is written once.
- **Who.** Each event has the number of a person, named in the first line of the file; 0
  is who opened the desktop. The server sets it from the connection that the event
  came by, never from the page. A shared desktop (#619) then only adds people,
  with the time at which each came and went. Two at the same time stay apart, also
  half-pressed keys. Terminal recordings have no such field yet; #619 needs it there too.

**Is one permission enough? No: `recordings:read` for pictures, pointer and clicks, and a new
`recordings:read-input` for keys, pasted text and the search**, at first only for
admins. `recordings:read` belongs to viewers too, who may otherwise change nothing: with the
keys they would get passwords, and so more rights than they have. Without the
new right the player shows "keys hidden", and the server gives out only the
pointer and clicks from the file; the keys are not sent. Whoever opens the keys or
downloads them leaves a row in the activity log (`recording.input_read`).
The input is never sent to the language model that summarises terminal recordings,
and a backup with recordings contains it.

**The same gap exists today in terminals:** their recordings contain what is typed, also
passwords without an echo, for everybody with `recordings:read`. The new right could later
cover that as well; it is not part of this.

## The RDP password

| | (a) IronRDP leaves it out after NLA | (b) TLS in the browser (FreeRDP's web client) | (c) as it is, and the page says so |
|---|---|---|---|
| The server gets the password | with NLA no; without NLA yes | no | yes |
| The server can record | yes | **no**: it sees only encrypted bytes. The browser would have to hand in the pictures, and whoever records themselves can leave things out | yes |
| Tried | 5 lines (`record/ironrdp-nla-password.patch`). FreeRDP's NLA server signs in, and the password is nowhere in the bytes | no | yes |
| Not known | whether **Windows** signs in. Microsoft's pages on Client Info and CredSSP say neither that it must be there nor that it may be empty | everything | - |
| Our work now | build IronRDP ourselves: Rust, wasm-pack, two npm packages | build FreeRDP with Emscripten, write the page around it, COOP and COEP headers for the page | a sentence |
| Our work for years | the patch on every update, until IronRDP has it. An open pull request there, #2462, "allow an empty Client Info password", seems to be the same; only its title was read | a second C program in the browser to keep patched | none |

**Recommended: (a), with the sentence of (c) wherever there is no NLA.** (b) is out: it
cannot be recorded by the server. (a) costs little more than (c), because the
decoder for recordings needs a build of IronRDP anyway. Take #2462 if it is
merged by then, else carry the patch. If Windows refuses, (c) stays.

What (a) is worth: the recording of input leaves this password out in every case. With
(a) it is also in no memory, dump or trace of the server.
It does not protect from who has taken over the server: they have the page that
asks for the password, and they see the screen, as any server that can record.

## RDP as it was built

**Checked with Windows Server 2022**: it signs in without the password in Client Info, so (a)
holds. It needs no patch: the browser's client clears the password as soon as NLA is
done, before it writes Client Info. The server refuses a Client Info that has one.

- **The client** is `desktop/rdp-client`: 600 lines of Rust around the published crates of
  IronRDP. It reads and writes bytes; the page draws, and sends the input. 1.0 MB gzip,
  loaded only for RDP. `task gen -- rdp` builds it into `desktop/frontend/src/desktop/rdp`,
  which is checked in as the system plugins are.
- **Plain bitmaps** of 16 bits, packed with MPPC (64 K), and nothing else: no EGFX, no codecs,
  no channels. So the server can read all that is drawn with a small decoder of its own in Go
  (`internal/rdp`), instead of a second WebAssembly in the server. MPPC takes 0.14 bytes a
  pixel where it was measured, 0.63 without.
- **The recording** is that of VNC: the decoder writes what it reads as messages of RFB, and
  the player knows no difference. The shape of the pointer is not recorded. The server
  holds one picture of each desktop, so a screen larger than 4K is refused.
- **Work** is limited too, as 21 bytes can fill 65,536 pixels: a desktop may draw 200 million
  pixels a second (1920 x 1080 at 77 pictures), then it is read slower, and not ended. Windows
  leaves no pictures out then, so the picture lags. Desktops made to cost the most took up to
  0.8 of a processor, with the recording.
- **Pictures as new as the input** (VNC too), also with a changed browser: with VNC every request
  is for the whole screen, and the server asks itself when input had no picture for 5
  seconds. When the browser has taken nothing for 5 seconds, input waits; after 5 minutes more the desktop ends.
- **What the server does not understand ends the desktop**: input of an unknown kind, a
  message in parts, a channel, a program to start. Otherwise it would be missing in the
  recording.
- **The certificate** is kept by host and port (`desktop_certificates`) once a user has
  accepted it, before the password is sent. Anyone with `desktops:open` may accept one;
  the activity log has it, with the one that it replaced.

- **Keys have a pace** (VNC too), at most 100 presses and releases a second, or 50 characters, on their
  way to the desktop. Windows mixed up 120 characters that came at once, and QEMU lost most of
  2,000. With pauses, 2,000 were right at 200 characters a second, on a Windows
  with its processors at 100% too. A guest has the same pace, and may send only a few messages
  in one piece, as their turn cannot end before these are through. The page sends a long text in portions as well, so that it can be cancelled.
- **How it ends** is read from the numbers that Windows sends (`internal/rdp/end.go`). Such an end is no
  failure, neither in the recording nor in the activity log.
- **A silent line** (VNC too): the server pings the agent every 5 seconds and tells the page that it
  answered. A page that hears nothing for 12 seconds says so over the picture, that of a guest too.
- **One reads the mouse**: noVNC draws the picture of a guest, and catches the mouse of the whole page at a
  click, also when it only shows. So its canvas takes no mouse unless noVNC sends the input: with
  RDP `rdpControls.ts` listens around it, and nobody does while the guest looks on.

Left out: the clipboard (a channel that the server would have to read as well), a new size
while it is open, sound.

## Ending at once

Tunnels hear of a change by an event (`Tunnels.Recheck`, which roles, users, tokens
and settings call, and which goes to all replicas), and each checks at once. Desktops
use the same: the open ones are kept in a list as the tunnels are, and an event
pokes the check that `WatchAccess` makes every 15 s. That check already has the
channel for it (`hostAccess.now`), which only tunnels fill today.

**Terminals can use the same**, and should, in the same change: they already run
`WatchAccess`, only nobody pokes them. Make the list one of "open sessions" for
tunnels, desktops and terminals, not three. The 15 s check stays as a net below.
For desktops the event must also come from their own switches and list of
ports, as it does for tunnels.

## First version

**Has:** VNC and RDP, a page beside the terminal, full screen, Ctrl+Alt+Del,
size that follows the window, the text box for input methods, a choice of
quality for slow lines (VNC), recording with all input and its player, permission, switches,
ports, activity log, ending at once.

**Leaves out:** files, sound, printers, several screens, sharing or
only watching a session, passwords that Platypus keeps, starting or installing
a desktop on the host, touch beyond what noVNC has, video files.

## Steps

Each is a pull request that can be merged by itself; the switches stay off until 6.

| | What | Needs |
|---|---|---|
| 1 | Ending at once: one list of open sessions; terminals join | nothing |
| 2 | Server: permission, switches, ports, clipboard switch, operation, limits, activity rows; parser of VNC in both directions, fuzzed | 1, a migration |
| 3 | Web UI with VNC: page, text box, both languages; noVNC bundled on its own | 2 |
| 4 | Recording of VNC with its input, `recordings:read-input`, player with pointer, keys and search, list, retention | 2, 3; a migration, `fzstd` |
| 5 | **The list below, on real machines** | the prototype of this branch is enough; best before 6, and possible today |
| 6 | IronRDP built by us in CI (Rust; checked-in result or an artefact with its hash), with (a) | 5 |
| 7 | RDP: RDCleanPath with tests and fuzzing, the desktop's certificate, web UI | 2, 6 |
| 8 | Recording of RDP: decoder in wazero, with EGFX; keys by layout; the clipboard's channel | 4, 6, 7 |
| 9 | Docs, licence notices, e2e with TigerVNC and xrdp in containers | all |

If Windows fails in 5, 1 to 4 and 9 are still a whole: VNC only.

noVNC has a top-level `await`, which makes the bundler split the first load into
about 90 files and grow by 32 kB, for every page. It only asks whether the
browser reads H.264, which the server never offers, so the build answers no
(`desktop/frontend/vite/novnc.ts`).
WebAssembly must be a file, not a `data:` URL, to leave the content security
policy as it is.

## To try on a real Windows and a Mac

Everything prepared before: agent and server built, IronRDP with and without the
patch, the tap that keeps the raw bytes for later work. **Try GitHub's own Windows
and macOS runners first**: they are free for a public repository and may do for
most of this. Whether RDP and Screen Sharing can be used on them is not checked.

**Windows Server 2022 or 2025 and Windows 11 Pro** (an hour or two; then delete):

1. Signs in with NLA as it is; then **with the patch (a)**: a session, or a second
   question for the password? Local user, and a domain user if there is one.
2. Which way the pictures come (EGFX, RemoteFX, bitmaps, H.264), and with plain
   bitmaps asked for: is the text clean? Does Refresh Rect give a full picture?
3. Keep the raw bytes of 5 minutes of work and 1 minute of scrolling and video in
   each mode: with them the decoder is written and tested **without** the machine.
4. Delay, pictures a second, Mbit/s and CPU, as in the tables above.
5. Unicode keys (中, é) from the text box; keep the raw input of a German and a
   Chinese keyboard, and of pasting text and files; clipboard both ways; a new size;
   Ctrl+Alt+Del; the UAC question, the lock screen, signing out.
6. The agent as a service connects to `127.0.0.1:3389`; what somebody at the
   machine sees; a second user (Windows 11 has one session only).
7. The certificate: the same after a restart?

**macOS** (current version; half an hour; borrowed rather than rented):

1. Screen Sharing with "VNC viewers may control screen with password" (type 2),
   and without it: which sign-in types it offers, and does noVNC's 30 work?
2. Which encodings it sends when only Tight, ZRLE, Raw and CopyRect are asked
   for; does it answer a request for a full picture? Keep the raw bytes.
3. Delay and pictures a second on a Retina screen; Cmd key; Chinese; clipboard.
4. The agent connects to `127.0.0.1:5900`; what somebody at the Mac sees; does the
   login window work after a restart?

## Again

`scripts/desktop_lab` on the branch `claude/645-remote-desktop`: `lab.py` starts everything (how is in its first lines),
`measure.mjs`, `probe.mjs`, `access.mjs`, `work.mjs` and `idle.mjs` are the
tables above. The desktops there have passwords of the test, on loopback only.
`record` makes a recording from a tap of the raw bytes, `input` the list of keys and clicks, `play.mjs` plays and
checks it, `record/torfb.rs` is the RDP decoder (an example of IronRDP's crate
`ironrdp-web-replay` at the commit named in the patch). The tap itself, a few lines
around the two copies in `handler_desktop.go`, is not kept.
