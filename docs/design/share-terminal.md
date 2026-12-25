# Sharing a terminal (#619)

**Status: proposed.** Wanglei works on web-01 and is stuck. They press *Share* and send lina the link. Lina sees the terminal, asks to
type, and wanglei allows it. The recording and the activity log say who typed when.

| Drawing | 1440 | 390 |
|---|---|---|
| Sharing: the link, and who is there | ![](share-terminal/1-share-1440.webp) | ![](share-terminal/1-share-390.webp) |
| Lina asks to type; zhaomin restarts nginx | ![](share-terminal/2-ask-1440.webp) | ![](share-terminal/2-ask-390.webp) |
| Lina may type | ![](share-terminal/3-typing-1440.webp) | ![](share-terminal/3-typing-390.webp) |
| What lina sees | ![](share-terminal/4-guest-1440.webp) | ![](share-terminal/4-guest-390.webp) |
| The host page of an administrator | ![](share-terminal/5-host-1440.webp) | ![](share-terminal/5-host-390.webp) |
| The recording | ![](share-terminal/6-playback-1440.webp) | ![](share-terminal/6-playback-390.webp) |

Below, the **owner** is who opened the terminal, a **guest** is anybody else in it.

## What exists

A terminal is one WebSocket between the owner's browser and one replica. That replica holds the stream to the agent and writes the recording. The
terminal ends with the WebSocket. `WatchAccess` checks every 15 seconds that the owner still may do this. `host_work` has a row for each terminal, with its replica.
None of this changes: a guest is a second reader, and sometimes a second writer, on the replica that has the terminal.

## The link

- `/projects/<project>/terminals/<id>`. The id is that of the row in `host_work`, chosen when the terminal opens. **It is an address, not a key**: it has no
  secret, and who opens it needs the rights below. Without them the answer is "no such terminal". Who is signed out signs in first and comes back.
- It works while the terminal is shared. *Stop sharing* sends the guests away; sharing again gives the same link. After the end of the terminal it leads nowhere.
- Anybody with the rights who learns the id can look on while it is shared. The owner sees each of them by name.

| | Needs, on this host | Checked |
|---|---|---|
| Share | nothing beyond the open terminal | |
| Look on | `hosts:read` and `recordings:read` ([question 1](#questions-for-the-owner)) | when joining, then every 15 seconds |
| Type | also `hosts:exec`, and the owner's yes | when asking, with `mayAct` when the owner agrees, then every 15 seconds |
| Look on without a share, end the terminal | `projects:settings`, and for looking on also `recordings:read` ([question 2](#questions-for-the-owner)) | as above |

**With a host user in the role (#618)** a guest types only if their role names the same user as the owner's, or none. Otherwise somebody limited to `deploy` would type
into a root shell. The owner's terminal keeps its user.

## Joining and looking on

- **Another replica.** The guest's request may reach any replica. That one reads the replica's name in `host_work` and passes the WebSocket on with `ForwardHTTP`, as for the log of a host. The
  target signs the guest in again by itself. If the owner's replica stops, the terminal ends for all, as today. If only the guest's stops, their page connects again; the right to type is then gone.
- **Earlier output: only the screen as it is now.** The server does not know the screen, but the owner's xterm does. The server asks it at one exact
  point of the output, and the guest gets the answer and all output after that point. Tried with xterm 6 and its add-on `serialize` (MIT, 16 KB): text,
  colours, cursor and full-screen programs are the same, and the lines above the screen are not in it. A scroll region is lost, so such a program may look wrong until it draws again.
  If the owner's browser does not answer in 3 seconds, the guest begins with an empty screen and a line that says so.
- **Not chosen:** keeping the last output on the server. It costs memory for every terminal, breaks in the middle of vim, and shows what the owner no longer sees.
- **Size.** The owner's window decides. A guest gets the same columns and rows, in a smaller font down to 8 px, and then scrolls. A guest never changes the size.
- **What was typed** never goes to guests, with or without `recordings:read-input`: they get output only, so a password that the terminal does not show stays unseen. The owner
  does not get the guest's keys either. File transfers (`sz`, `rz`) stay between the host and the owner's browser.
- **A slow guest** never holds back the terminal. With 1 MiB waiting they are cut, and their page joins again with a new screen.

## Typing

- *Ask to type* shows a bar over the owner's terminal. It takes no focus, so no key typed at that moment can agree. After a no, the same guest can ask again after 30 seconds.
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
  cannot show that, so *look on* answers with that reason, and only *end* works. An administrator who wants to type asks like everybody else.
- When somebody restarts or stops a service or container, removes a container, installs updates, updates or stops the agent, archives or removes the host, others with a terminal there read it above
  it: "zhaomin is restarting nginx.service (14:32)". The server sends it as a `/notify` event right before it acts, only for hosts where `host_work` has a terminal of
  somebody else. It needs `activity:read`, as the same row in the log. It delays and stops nothing ([question 3](#questions-for-the-owner)).

## Limits

10 guests for each terminal, one at a time typing, one open request for each guest. No limit of time. During a rolling update a link to a terminal on an older replica answers "no such terminal". No migration, no new permission, no setting.

## Files

| | |
|---|---|
| New, server | `internal/termshare/` (guests, queues, who types; knows no HTTP), `internal/api/handler_terminal_share.go` (`GET …/terminals/{id}/ws`, `DELETE …/terminals/{id}`), `internal/operations/shared_terminals.go`, `internal/operations/tell_workers.go` |
| Changed, server | `handler_terminal_v2.go` and `handler_terminal_transfer.go` (output also to guests, input with a name, two new kinds of message), `ops_terminal.go` and `host_work.go` (the id), `recording/cast.go` and `manager.go` (marker), `replica_forward.go`, `cluster.go` (address of a replica), `notify_hub.go`, `access/rules.go`; one line in the operations of the list above |
| New, UI | `src/terminal/share/` (button, bar, snapshot), `src/pages/SharedTerminal.tsx`, texts `share.json` |
| Changed, UI | `pages/Terminal.tsx`, `DockTabs.tsx`, `terminals.ts`, `platform/App.web.ts`, `HostWork.tsx`, `playback/terminalKeys.ts`, `RecordingPlayer.tsx`, `routes.tsx` |
| Guide | `terminal.md`, `permissions.md`, both languages |

**Beside #618:** it changes `ops_terminal.go`, `access_watch.go`, and how `handler_terminal_v2.go` opens the shell. Sharing begins after the shell is open, so both meet only in small places. Typing needs the host user
that `Authorize` returns there, so this is merged after #618. Estimate: 900 lines Go, 700 TypeScript, without tests.

**For the tests and the review:** a guest without each right, on each replica; a key after the right was taken back; the same moment for allow and take back; a guest who is stuck; nothing typed in any message to a guest; a limited host user;
a forged or huge snapshot from the owner's browser.

## Not in the first version

Links without an account; sharing from the CLI, SDK or MCP; the CLI as a guest; removing a single guest (*stop sharing* removes all); chat and pointers; several guests typing at once; handing a terminal over when
the owner leaves; sharing a remote desktop; free messages to a colleague.

## Questions for the owner

1. **Does looking on need `recordings:read`, beside `hosts:read`?** A role you made may see hosts but play no recordings. With `hosts:read` alone its people could watch live what they may not play later. **Recommended: both.** The built-in roles all have
   both. Cost: such a colleague cannot open the link until the role gets the permission.
2. **Who may look on without being invited, and end a terminal?** The issue says an administrator. **Recommended: `projects:settings`**, which already ends the tunnels of others; the owner of the terminal sees the name. Example: at 3:00 the admin sees a forgotten root
   shell of wanglei on db-1, looks and ends it. Cost: whoever manages members can also watch terminals.
3. **Is a colleague always told of a restart, or does the person restarting choose?** **Recommended: always**, without a checkbox: the question before the restart already names wanglei, and nobody can forget it at night. Cost: a line above
   the terminal for each such action, which wanglei closes.
