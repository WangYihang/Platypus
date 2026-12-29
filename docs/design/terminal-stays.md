# The shell goes on when the browser goes away (#695), and keys for phones (#696)

**Status: built, with [the keys](#the-keys) (#696) and [the rest for phones](#on-a-phone) (#698).** An operator follows a log on the phone, answers a call and comes back after 12 minutes. The shell
has gone on, and the screen is as it is now. At the desk they open the same shell on the laptop.

| The keys, with Ctrl held for the next key | Back after 12 minutes |
|---|---|
| ![](terminal-stays/1-keys-390.png) | ![](terminal-stays/2-back-390.png) |

The pictures are the real web UI on the demo's data; the bar of the browser and the phone's keyboard are drawn. The folder can be deleted.

## Who owns the shell

Today `runV2Terminal` owns everything and ends with the WebSocket. It splits in two:

- **The shell**, on the replica that opened it: the stream to the agent, the screen, the recording, the guests, the check of the access, and the row in `host_work`. Its context comes from the server, not from the request.
- **The browser**: one WebSocket that attaches to a shell and leaves again. When it goes, nothing of the shell ends.

Only the web UI asks for this, with `keep=true` when it opens a terminal. In the CLI and the SDKs a shell still ends with its connection, or a script that crashes would leave shells behind.
The agent and its protocol do not change. A restart of the server or the agent ends the shell, as today.

## What the server keeps

**A terminal state, not raw output.** A small emulator (`charm.land/cvt` 1.1, Go, Apache-2.0) reads all output. It draws the screen for a browser in about 1 KB (gzip), with the cursor, the colours, the modes and the shell's screen under vim. Lines that scrolled out are kept as text, the last 256 to 320 KB.

Tried with seven captured sessions at 100 x 30, each cut at 25 places. At each, a new xterm got the state or the last raw output, and was compared cell by cell with one that had seen everything:

| | Terminal state | Last 64 KB raw | Last 256 KB raw |
|---|---|---|---|
| shell, tmux, less, a short vim | 100 of 100 right | 100 of 100 | 100 of 100 |
| top | 1 of 25; the others differ in 1 to 3 cells or the cursor at the right edge | 25 of 25 | 25 of 25 |
| 660 KB of coloured `grep` | 23 of 25; one line differs in the others | 25 of 25 | 25 of 25 |
| vim with 415 KB of scrolling | **25 of 25** | **3 of 25** | **15 of 25** |
| Sent on return (gzip), at most | 1.3 KB, with the lines above 54 KB | 11 KB | 32 KB |
| Memory for a shell | 4.3 MB (48 x 20) to 6.6 MB (200 x 50) | 64 KB | 256 KB |

- Raw output is right until its limit cuts off the start of a full-screen program. The text is then still there, but the browser does not know of the second screen and the modes: arrow keys send the wrong thing, and leaving vim does not bring the shell back. Nobody can say when that happens.
- Raw output would also show a guest what scrolled out long ago, which [sharing](share-terminal.md#joining-and-looking-on) rules out, and it was written for the size of another device. The state wraps lines again when the size changes.
- The differences at the right edge are the two emulators' own: where a line is exactly full. Most go as the program goes on: at the end of the session `grep` was right 25 of 25 times and `top` 20.
- **Memory follows people, not hosts**: 200 open shells are about 1 GB, on 5,000 hosts as on 50. 4 MB of each is one buffer that the library reserves for long sequences, such as pictures; it has no option for that, and we should ask for one. Without the buffer a shell takes 0.2 to 2.5 MB. Only what was written of it counts: 100 new emulators take 43 MB of real memory, or 146 MB where Go uses memory again. So we live with it.
- **Processor**: it reads 14 to 48 MB/s on one core. A shell that prints nothing costs nothing.
- **Hostile output** can make it slow (0.12 MB/s for a stream of resets), which slows that shell only. The size, links and lines above are bounded, answers to a program are only those on a list, and if the library panics the screen starts empty and the shell goes on.

The guests get their screen from here too. So the question to the owner's browser (kind `7`, `screen`), `snapshot.ts` and the add-on `serialize` go, and a guest can join while the owner is away.

## The protocol

The kinds of today stay. New ones:

| | |
|---|---|
| `GET …/agents/{agent}/terminal/ws?keep=true&page=<random>` | opens a shell, as today. `page` names the page of the browser |
| `GET /projects/{pid}/terminals/{id}/ws?page=…&take=true` | attaches. The browser sends its size first, then gets `4` to `7` as after opening, then `8`, then output. For an hour after the end it closes with the reason of the end; else, and for anybody else, 404 |
| `8`, from the server | the whole screen: the browser clears its terminal and draws this, without answering what is asked in it |
| `9`, both ways | the server sends it back at once: is this connection alive? |
| `GET /terminals`, `DELETE /projects/{pid}/terminals/{id}` | my open shells in all projects; end one |
| close code 4005 | another page of yours has the shell now |

A program that asks its terminal something (where is the cursor?) gets the answer of the browser, and of the server's emulator while none is there.

## A connection that is dead

- **The phone** looks as soon as the page is seen again or the network is back: it sends `9`. Without an answer within 2 seconds it drops the connection and attaches again. Later tries follow after 1, 2, 5 and then every 10 seconds while the page is seen.
- **The server** lets the new connection replace the old one at once, dead or not. So a dead one is never waited for. By itself it notices after 1 minute without an answer to its pings (today 5), as losing a browser costs nothing any more.
- **A slow browser** holds the output back, as today, so that `cat` of a large file arrives whole. If it takes nothing for 10 seconds it is detached and the shell goes on.
- **While nobody is there** a program may print 256 MB at full speed, then 1 MB/s, and 64 KB/s after 4 GB, which no build prints. So a long build is not held up and the recording stays complete.
  A forgotten `yes` then prints about 10 GB in the 24 hours until its shell ends. On disk that is **about 16 GB** until the shell ends and the recording is [packed](../object-storage.md#packed-recordings): it escapes the end of each line (measured: 1.67 bytes for each byte of `yes`, 1.04 for the output of a build). Without the third step it would be about 150 GB.

## Two devices, and the size

**One browser has the shell; the last one that opens it takes it.** The other keeps its picture and a line: *此终端已在其他设备上打开* with the button *在此继续*. It never takes the shell back by itself: a page that connects again without
`take` is refused with 4005 if another page has been there since. The size is that of the browser that has it; without one the last size stays. Not chosen: both at once, as in tmux. One of them would then always have the wrong size, and sharing exists for two people.

## When it ends

| | |
|---|---|
| Closed with x (after the question, as today), or `exit` | at once |
| Signed out, or the sign-in is revoked | within 15 seconds. It counts the sign-in that attached last: signing out on the laptop does not end what the phone has taken |
| `hosts:exec` lost, the user of the host changed, the project deleted | within 15 seconds, also with nobody attached: `WatchAccess` runs with the shell |
| Ended by an administrator under *Working on this host now* | at once; the row says *无人连接* and since when |
| Nobody attached for 24 hours | then. An unattended shell does not count as use of the sign-in, which itself ends after 24 hours |
| The agent, its link or the server ends | as today |

Attaching asks for `hosts:exec` again, and only the user who opened the shell can attach, list or end it: signed in, not with an access token. A token cannot open one with `keep=true` either. The activity log gets `shell.attach` when the sign-in or the address is another one than before, and `shell.close` says why it ended.
Who comes back after the end reads why, if the page is still open; else the tab is gone and the recording has the rest. The replica that had the shell remembers the reason for an hour, and loses it when it restarts.

## What is around it

- **Sharing**: guests stay while the owner is away and can look on; the right to type ends, as today without the owner's page. Guests who were not invited are sent away.
- **Recording**: one file from the start to the end of the shell. Each change of the size is in it already.
- **`rz` and `sz`**: files go to the browser, so a transfer ends when it goes and the shell gets its prompt back. One that starts with nobody there is refused at once.
- **Containers**: the same code. The guard that ends the shell in the container belongs to the shell, no longer to the connection.
- **Several replicas**: `host_work` names the replica that has the shell. Any other passes the WebSocket on, as for guests. The list needs `kept`, `detached_at`, the container and the shell in that table: one migration. A replica that stops ends its shells.
- **Limits**: 16 open shells for each user, instead of 8 for each page; a 17th answers 409. They are counted before the WebSocket opens and stored after, so two that open at the same moment can make it 17; closing that is not worth a second way to refuse.

## Seeing and ending shells left open

The tabs of the panel are the list. When the web UI loads it asks for the open shells of the user and shows a tab for each, also those of another device; the panel stays closed and its bar says how many. A tab attaches when it is opened, so a laptop that starts takes nothing from the phone.
A page that is loaded again takes up the terminal that was in front, unless another device has it by then: the name of the page and that terminal are in `sessionStorage`.
The x ends a shell. Closing the browser does not, and the text of that question says so. On a phone the tab leaves out the name of the shell, so that the x fits.

## The keys

Two rows of seven keys, 40 px high, under every terminal on a touch screen (`hover: none` and `pointer: coarse`):

`Esc Tab | / ~ ↑ 粘贴` and `Ctrl Shift Alt - ← ↓ →`

- Ctrl, Shift and Alt hold for the next key, from either keyboard, and are white meanwhile; a second tap lets go. They add up: Ctrl, then ←, is Ctrl+←. Shift, then Tab, is Shift+Tab. An arrow that is held repeats after 0.4 seconds.
- The keys take no focus, so the phone's keyboard stays. While it is open, the header and the status bar are hidden: 15 lines are left on this phone.
- iOS and Android lay the keyboard over the page. The page follows `visualViewport`, so that the rows stay above it. That lasts until the keyboard is gone, not until the terminal loses the focus: otherwise a button moves away between the press and its click.
- A keyboard that predicts words, or writes Chinese, gives a letter only with its word. After Ctrl or Alt the letter is sent at once, and the word is dropped by taking the focus away for a moment.
- *粘贴* reads the clipboard, which browsers allow only over HTTPS.
- Tried in Chromium as a phone, with composed letters sent through its debugging protocol. Not tried on a real phone: its keyboards, and the question of iOS before pasting.

## On a phone

![](terminal-stays/3-tabs-390.png)

- Two terminals or more have a row of their own for their tabs, which scrolls to the open one. Beside the names of the panel's parts and the buttons only 55 px were left.
- The note about recording stands in the space above the terminal.
- A remote desktop comes back as a terminal does: after 1, 2, 5, then every 10 seconds, at once when the network is back or the page is seen again, and not while the page is hidden. Each time is a new connection with its own recording. The password is not kept, so a desktop that wants one asks again.
- Pulling down does not load a page with a terminal again.
- Fields of one line do not capitalise or correct what is typed: nearly all are names, commands and paths. Larger fields do so only for prose.

## Copying by touch

xterm draws its own selection and knows no touch.

![](terminal-stays/4-copy-390.png)

- *选择文本*, at the end of the line with the note about recording, puts the text of the terminal over it, scrolled to its end: the screen with the lines above, or only the screen of a full-screen program. It stays as it was at that moment; the terminal goes on below.
- Selecting and copying is that of the phone, so it needs no HTTPS. *全部复制* does, and is shown only then.
- A line that the terminal wrapped is one line again. A program that breaks its lines itself, as vim does, keeps them broken.
- *完成* and the Back of the browser close it.
- The keyboard closes with it. A word that a predicting keyboard has not ended yet is sent before, as xterm would drop it.

## Room in the first load

It was 278.2 of 280 kB. The panel is now a part that loads right after the page, and with attaching built the first load is 276.8 kB. With the keys and the copying it is 277.5 kB.
If that is not enough: `sonner`, the short messages, is 9.2 kB (269.0 without it), but 126 files import it.

## Not in this

A shell that survives a restart, moving a shell to another replica, attaching from the CLI, several browsers of one user at once, terminals of somebody else.
