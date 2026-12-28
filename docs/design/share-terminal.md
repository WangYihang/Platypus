# Sharing a terminal or a remote desktop (#619)

**Status: accepted.** Terminals are built, desktops follow. Wanglei works on web-01 and is stuck. They press *Share* and send lina the link. Lina sees the terminal, asks to
type, and wanglei allows it. The recording and the activity log say who typed when. A remote desktop (#645) is shared by the same rules:
what is said of a terminal below holds for it too, and [Remote desktops](#remote-desktops) has what is different. Terminals are built first.

| Terminals: the built page. Desktops: a drawing | 1440 | 390 |
|---|---|---|
| Sharing: the link, and who is there | ![](share-terminal/1-share-1440.webp) | ![](share-terminal/1-share-390.webp) |
| Lina asks to type; zhaomin restarts nginx | ![](share-terminal/2-ask-1440.webp) | ![](share-terminal/2-ask-390.webp) |
| Lina may type | ![](share-terminal/3-typing-1440.webp) | ![](share-terminal/3-typing-390.webp) |
| What lina sees | ![](share-terminal/4-guest-1440.webp) | ![](share-terminal/4-guest-390.webp) |
| The host page of an administrator | ![](share-terminal/5-host-1440.webp) | ![](share-terminal/5-host-390.webp) |
| The recording | ![](share-terminal/6-playback-1440.webp) | ![](share-terminal/6-playback-390.webp) |
| Desktop: sharing | ![](share-terminal/7-desktop-share-1440.webp) | ![](share-terminal/7-desktop-share-390.webp) |
| Desktop: lina asks for keyboard and mouse | ![](share-terminal/8-desktop-ask-1440.webp) | ![](share-terminal/8-desktop-ask-390.webp) |
| Desktop: lina may use them | ![](share-terminal/9-desktop-control-1440.webp) | ![](share-terminal/9-desktop-control-390.webp) |
| Desktop: what lina sees | ![](share-terminal/10-desktop-guest-1440.webp) | ![](share-terminal/10-desktop-guest-390.webp) |

Below, the **owner** is who opened the terminal, a **guest** is anybody else in it.

## What exists

A terminal is one WebSocket between the owner's browser and one replica. That replica holds the stream to the agent and writes the recording. The
terminal ends with the WebSocket. `WatchAccess` checks every 15 seconds that the owner still may do this. `host_work` has a row for each terminal, with its replica.
None of this changes: a guest is a second reader, and sometimes a second writer, on the replica that has the terminal.

## One model, two streams

`internal/share` knows the guests, who asks, who may type, and when it ends. It is the same for both and knows neither terminals nor pictures. What differs is behind one small interface:
a guest joins the stream, a guest's input goes in, and what they hold is let go.

- **A guest** has one WebSocket: binary messages are the output or the pictures and the guest's input, text messages are JSON (who is there, ask, allowed, taken back, ended).
- **The owner's page** opens a second WebSocket, `/shared/<id>/owner/ws`, for the same JSON. It takes the sign-in that opened the terminal and no other: a token of the same user cannot agree to typing. So what the owner's terminal or desktop speaks today stays as it is, which for a desktop is plain RFB or RDP
  with no room for other messages. While this second one is not there, nobody can type, as nobody could take it back.

## The link

- `/projects/<project>/shared/<id>`. The id is that of the row in `host_work`, chosen when the terminal opens. **It is an address, not a key**: it has no
  secret, and who opens it needs the rights below. Without them the answer is "no such terminal". Who is signed out signs in first and comes back.
- It works while the terminal is shared. *Stop sharing* sends the guests away; sharing again gives the same link. After the end of the terminal it leads nowhere.
- Anybody with the rights who learns the id can look on while it is shared. The owner sees each of them by name.

| | Needs, on this host | Checked |
|---|---|---|
| Share | nothing beyond the open terminal | |
| Look on | `hosts:read` and `recordings:read` | when joining, then every 15 seconds |
| Type | also `hosts:exec` (desktop: `desktops:open`), and the owner's yes | when asking, with `mayAct` when the owner agrees, then every 15 seconds |
| Look on without a share, end the terminal | `projects:settings`, and for looking on also `recordings:read` | as above |

**With a host user in the role (#618)** a guest types only if their role names the same user as the owner's, or none. Otherwise somebody limited to `deploy` would type
into a root shell. The guest's page says so and has no button to ask; the server checks it again as the owner allows, and every 15 seconds. The owner's terminal keeps its user.

## Joining and looking on

- **Another replica.** The guest's request may reach any replica. That one reads the replica's name in `host_work` and passes the WebSocket on with `ForwardHTTP`, as for the log of a host. The
  target signs the guest in again by itself (`TestForwardWebSocket`: messages, subprotocol, token and close code arrive). If the owner's replica stops, the terminal ends for all, as today. If only the guest's stops, their page connects again; the right to type is then gone.
- **Since [#695](terminal-stays.md) the server has the screen itself**, so it no longer asks the owner's browser, and guests stay while the owner is away. What follows was the first version.
- **Earlier output: only the screen as it is now.** The server does not know the screen, but the owner's xterm does. The server asks it at one exact
  point of the output, and the guest gets the answer and all output after that point. The question goes through the terminal's own WebSocket (kind `7`, which also says the id), the only new message there. Tried with xterm 6 and its add-on `serialize` (MIT, 16 KB): text,
  colours, cursor and full-screen programs are the same, and the lines above the screen are not in it. A scroll region is lost, so such a program may look wrong until it draws again.
  If the owner's browser does not answer in 3 seconds, the guest begins with an empty screen and a line that says so.
- **Not chosen:** keeping the last output on the server. It costs memory for every terminal, breaks in the middle of vim, and shows what the owner no longer sees.
- **Size.** The owner's window decides. A guest gets the same columns and rows, in a smaller font down to 8 px, and then scrolls. A guest never changes the size.
  A window that grows shows again lines that scrolled out of it. If the guest does not have as many, their page asks for the screen again (`redraw`).
- **What was typed** never goes to guests, with or without `recordings:read-input`: they get output only, so a password that the terminal does not show stays unseen. The owner
  does not get the guest's keys either. File transfers (`sz`, `rz`) stay between the host and the owner's browser.
- **A slow guest** never holds back the terminal. With 1 MiB waiting they are cut, and their page joins again with a new screen.

## Typing

- *Ask to type* shows a bar over the owner's terminal. It takes no focus, so no key typed at that moment can agree, and its buttons work only after a second, so neither can a click that was meant for the desktop. After a no, the same guest can ask again after 30 seconds.
- One guest types at a time, and the owner always can. The right ends when the owner takes it back or stops sharing, when the guest leaves, or when either loses the permission.
  A key that arrives after that is dropped by the server, not only by the page.
- The guest's keys take the same way as the owner's, so the rules for file transfers hold. The guest's xterm must not answer questions of the host ("which terminal are you?"): the owner's does, and two answers would end up in the shell.
- While a guest may type, the host page lists them under *who works here* with a new kind, *types in a shared terminal*. Looking on is not listed.

## When it ends

| | |
|---|---|
| The owner closes the tab, goes offline, signs out, loses `hosts:exec`, or their access ends | the terminal ends for all, as today. Guests read "the terminal has ended", not why |
| A guest loses the right to look on, or their access ends | they are out within 15 seconds |
| A guest loses only `hosts:exec` | they look on again |
| An administrator ends it | the owner reads who did it |

## Recording and activity log

- **Recording:** a marker (`"m"`, part of asciicast) `typing: lina` each time the keys come from somebody else than before. The player shows it on the time line, and beside the keys for
  those who may see them. Everybody who may play the recording sees who typed, not what. Today the player takes every marker for a gap; it will tell them apart.
- **Activity log**, also when recording is off: `shell.share`, `shell.unshare`, `shell.join` and `shell.leave`, `shell.typing_begin` (who allowed it) and `shell.typing_end`
  (how long, how many bytes, why), `shell.end_by_other`.
- The guest's page says before they ask that what they type is recorded.

## An administrator, and telling a colleague

- On the host page, who has `projects:settings` finds *look on* and *end* at each terminal. The owner sees the name for as long as they look on; nobody is asked. A terminal of the CLI or the SDK
  has no second WebSocket and cannot show that, so *look on* answers with that reason, and only *end* works. An administrator who wants to type asks like everybody else.
- When somebody restarts or stops a service or container, removes a container, installs updates, updates or stops the agent, archives or removes the host, others with a terminal there read it above
  it: "zhaomin is restarting nginx.service (14:32)". The server sends it as a `/notify` event right before it acts, only for hosts where `host_work` has a terminal of
  somebody else. It needs `activity:read`, as the same row in the log. It delays and stops nothing.

## Remote desktops

**No connection of its own for a guest.** Windows would throw the owner out, and a guest would need the password. All pictures come from the owner's connection, on the replica that has it.

**Where the pictures come from: the guests get what the recording gets.** The server already turns VNC and RDP into the same messages of RFB, which need no earlier packed data, and asks for a full picture now and then
(`rfb.Recorder`). Sharing is a second taker beside the file, and the guest's page shows them with the picture of the recording's player.

| Not chosen | Why |
|---|---|
| A copy of the owner's bytes | They are packed over the whole session, Tight and ZRLE with zlib, RDP with MPPC: who comes later cannot unpack them. RDP would also need its whole sign-in again |
| A picture held by the server, packed for each guest | RDP has one, VNC does not: the server would have to paint every form of picture, JPEG too. And each guest costs again: measured 9 to 12 % of a core for one and 54 to 71 % for five, where one packing for all costs 13 to 20 % |

- **Joining.** The guest needs a full picture. RDP: the server has it. VNC: one normal request to the desktop, as the recording makes every 30 seconds. Its answer also goes to the owner, as one more full picture.
- **The ID.** The bytes of a desktop have no place for the ID of the share. With `tell_id=true` in the address the first text message has it, and the page takes it out before noVNC or the RDP code reads anything.
- **A slow guest.** Each has a queue of 4 MB. If it is full, it is emptied and the guest goes on with the next full picture. Nothing waits for a guest: neither the owner nor the file. For VNC a guest who falls behind again and again
  gets a full picture after 5, 10, 20, then every 60 seconds, so it costs the owner's line next to nothing.
- **When recording is off** the server today passes RDP and VNC on without unpacking them, and could not begin in the middle. So it will always read along, and only the file is left out. That costs what recording costs now, without the
  disk: for VNC 20 to 60 ms of processor for 34 seconds of work, and for RDP one picture in memory (2 bytes a pixel, 4 MB for 1920 x 1080).

Cost of sharing, measured on 4 cores with real WebSockets. 1920 x 1080, of which 900 lines scroll with every picture, which is a hard case; two screenshots, one plain and one with more in it. The readers ran in the same process and are included:

| Pictures a second | 1 guest | 5 guests | To each guest |
|---|---|---|---|
| 5 (RDP) | 6 to 9 % of a core | 7 to 9 % | 3 to 8 Mbit/s |
| 10 (RDP while a guest types) | 13 to 18 % | 15 to 20 % | 8 to 18 Mbit/s |
| 25 (VNC, as fast as the desktop sends) | 33 to 45 % | 35 to 48 % | 19 to 46 Mbit/s |

Memory: about 10 MB for each shared desktop and up to 4 MB for each guest who is behind. A desktop where nothing moves costs nothing. A full picture is 0.1 to 0.3 MB. Not measured: a real VNC or Windows desktop with guests, and JPEG, which is passed on as it is.
The packing runs beside the owner's stream, not in it.

**Keyboard and mouse.**

- They are asked for, allowed and taken back together. The guest acts as the account that the owner signed in with, without knowing its password: the owner's bar says so before they agree.
- A desktop has one pointer and one keyboard, and two people at once would mix a Ctrl of one with a C of the other. So **one acts at a time, and the owner comes first**: a key or click of the owner takes over at once, and the guest's input is
  dropped until the owner has done nothing for 2 seconds. Only moving the mouse does not take over, and is dropped while the guest acts.
- **Let go.** The server knows which keys and buttons each person holds. When the owner takes over or takes back, when the guest leaves or their connection breaks, it sends the release of each. Caps Lock and Num Lock stay as they are.
- The guest's input goes through the same readers as the owner's (`rfb`, `rdp`), and only keys, pointer and, for VNC, pasted text pass. A guest cannot change the size, the quality or the pictures.
- Each sees the other's pointer with the name, as the pictures have none.

**Clipboard.** Who looks on gets nothing and sends nothing. Who may type can paste text into a VNC desktop, if the project carries the clipboard; it is recorded as theirs. A desktop asks for a text when somebody pastes there, and only the owner's page would hear that, so the server keeps the guest's last text and answers with it until the owner pastes. **What is copied on the host never goes to a guest**, also not while they may type. But
they can press Ctrl+V on the host and then see what is in its clipboard, as anybody at that keyboard can. RDP has no clipboard, as today.

**Recording.** Each line of the input already has a number for the person, today always 0. Two new kinds of line say who it is and from when to when they may act: `[ms, 1, "begin", "lina"]` and `[ms, 1, "end"]`. They hold nothing typed, so everybody who
may play the recording gets them; the keys still need `recordings:read-input`. The player shows the name at the pointer and beside the keys, and the search keeps the text of each person apart.

**Rights.** Looking on needs the same as for a terminal, typing `desktops:open`. If remote desktop or the port is switched off, the desktop ends for all, as today; the project's switch for the clipboard holds for guests at once. The activity rows are `desktop.share` and so on.

**At the button** the page says that the whole screen is shared, with every window, notification and program that comes up later.

## Order of building

1. **Terminals**, with `internal/share`, the link, the page and everything above. After #618.
2. **Desktops**: the second taker of the pictures, the guest's input, the recording, the page. After the RDP of #645, and it can be released later.

## Limits

10 guests for each terminal or desktop, one at a time typing, one open request for each guest. No limit of time. During a rolling update a link to a terminal on an older replica answers "no such terminal". No migration, no new permission, no setting.

## Files

| | |
|---|---|
| New, server | `internal/share/` (guests, queues, who types; knows no HTTP), `internal/api/handler_share.go` (`GET …/shared/{id}/ws`, `DELETE …/shared/{id}`), `internal/api/terminal_share.go` (the terminal as something shared), `internal/operations/shared.go`, `internal/operations/tell_workers.go` |
| Changed, server | `handler_terminal_v2.go` and `handler_terminal_transfer.go` (output also to guests, input with a name, the question for the screen), `ops_terminal.go` and `host_work.go` (the id), `recording/cast.go` and `manager.go` (marker), `replica_forward.go`, `cluster.go` (address of a replica), `notify_hub.go`, `access/rules.go`; one line in the operations of the list above |
| New, UI | `src/share/` (button, bar, the second WebSocket), `src/terminal/snapshot.ts`, `src/pages/Shared.tsx`, texts `share.json` |
| Changed, UI | `pages/Terminal.tsx`, `DockTabs.tsx`, `terminals.ts`, `platform/App.web.ts`, `HostWork.tsx`, `playback/terminalKeys.ts`, `RecordingPlayer.tsx`, `routes.tsx` |
| Desktops, server | new `internal/rfb/feed.go` (pictures for guests), `turns.go` (who acts, what they hold), `guest.go` and `internal/rdp/guest.go` (their input), `internal/share/pictures.go` (queues of pictures), `internal/operations/desktop_share.go`; changed `rfb` and `rdp` sessions (always read along, input with a person), `desktoprec/input.go`, `operations/desktops.go`, `host_work.go` |
| Desktops, UI | new `src/desktop/GuestDesktop.tsx`, `DesktopKeys.tsx` (for the owner and a guest), `picture.ts` (for the player and a guest), `LivePointer.tsx`; changed `rdpControls.ts`, `PointerMark.tsx`, `DesktopBar.tsx`, `DesktopTab.tsx`, `recording.ts` |
| Guide | `terminal.md`, `remote-desktop.md`, `permissions.md`, both languages |

**Beside #618:** it changes `ops_terminal.go`, `access_watch.go`, and how `handler_terminal_v2.go` opens the shell. Sharing begins after the shell is open, so both meet only in small places. Typing needs the host user
that `Authorize` returns there, so this is merged after #618. Estimate for terminals: 900 lines Go, 700 TypeScript, without tests. For desktops: 600 and 400 more.

**For the tests and the review:** a guest without each right, on each replica; a key after the right was taken back; the same moment for allow and take back; a guest who is stuck; nothing typed in any message to a guest; a limited host user;
a forged or huge snapshot from the owner's browser. Desktops: a key held while it is taken back; a guest's message that is no input; a guest who reads nothing, with the owner's pictures and the file complete; a guest who joins a desktop where nothing moves.

## Not in the first version

Links without an account; sharing from the CLI, SDK or MCP; the CLI as a guest; removing a single guest (*stop sharing* removes all); chat and pointers; several guests typing at once; handing a terminal over when
the owner leaves; what is copied on the host for a guest; free messages to a colleague.

## Decided by the owner

Each holds for terminals and desktops.

1. **Looking on needs `hosts:read` and `recordings:read`.** With `hosts:read` alone, people could watch live what they may not play later. The built-in roles all have both.
2. **`projects:settings` may look on without being invited, and end a terminal.** It already ends the tunnels of others. The owner of the terminal sees the name, and looking on is a row in the activity log.
3. **A colleague is always told of a restart**, without a checkbox: nobody can forget it at night.
4. **On a desktop the owner comes first**, at once with any key or click. The guest goes on after 2 seconds of rest.
