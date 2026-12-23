# File transfer in the terminal (#488) and code pages (#492)

## Where ZMODEM is spoken: in the server

The server sees every byte of a terminal already. It speaks ZMODEM with
`sz` and `rz` itself (`internal/zmodem`, only the part `lrzsz` uses) and
the browser never sees the protocol: it gets "this file is offered", its
bytes, and it gives the bytes of the files the user picked. So the
permission, the limit, the audit row and the recording do not depend on
the client, and it works over the relay between replicas unchanged.

In the browser instead: `zmodem.js` (Apache-2.0, 318 kB unpacked, last
release 2022) or its fork `zmodem-ts` (MIT, 226 kB, one maintainer). The
server would still have to parse the stream to enforce anything. Rejected.

WebSocket opcodes `2` and `3`, unused so far, become *transfer control*
(JSON) and *file bytes*, both ways. For an upload the server asks for one
piece after another, so nothing piles up. A client that does not know them
can end the transfer with Ctrl+C.

## What the server enforces

- `files:read` for `sz`, `files:write` for `rz`, asked through the
  operations of the file manager (`fs_download`, `fs_upload`) before the
  question, after its answer and before each further file, on top of `hosts:exec`. Refused: a line in the terminal,
  and the denied row in the activity log. While a transfer runs the
  permission is checked every 15 seconds, and the transfer ends when it is
  gone. It also ends with the terminal, whose own access is checked the same
  way.
- Each file is a row in *Transfers* (progress, cancel) and one
  `download.file` / `upload.file` row with `origin: terminal`.
- Size: the file manager has no limit, so there is none here but
  ZMODEM's own, less than 4 GiB. A download is held by the browser until
  it is saved, as in the file manager. A file that ends short of the
  announced size is an error; one that grew, such as a log, may be 16 MiB
  longer.
- The host gets no more than it can take: 64 KiB ahead of what `rz`
  acknowledged, and an acknowledgement of bytes never sent is an error. If
  it leaves what is sent unread for 10 s, the terminal closes.

**What this does not stop.** Who may open a shell can move any file as
text (`base64`, `curl`, `nc`, or a changed `sz` the server does not
recognise). The `files:*` permissions keep `rz`/`sz` consistent with the
file manager; they are not a wall against someone with `hosts:exec`.

## Behaviour

- **Start**: the complete start header with a correct checksum, also when it
  is split over reads. Then the server probes; only a program that answers is
  shown to the user, so a file that contains the header does nothing visible.
  The probe takes 2 s at most in all; output and keys wait and are then passed
  on, and Ctrl+C ends it at once. The probe is then removed with Ctrl+U, which
  clears the line, so what the user had typed on it is typed again; not after
  Tab or an arrow key, when the line is unknown, and a program that had read
  these keys one by one gets them twice. After a probe without an answer no
  header is believed until the user enters a line. The beginning of a header
  is held back for 50 ms at most, so a prompt is never late. Of the control
  characters the server types only CAN, Ctrl+U and BEL, never CR or LF: if it
  reaches a shell, no command runs. Upload data is escaped the same way.
- **The user decides**: *Save* or *Choose files*, asked once for a run of
  several files, 1000 at most. Without it no file leaves or reaches the
  host. A file of 1 GiB or more has a question of its own, which says that
  the browser holds it in memory. A file of unknown size (`sz -`) gets the
  same text, and no more than 1 GiB of it is taken.
- **Cancel** (button, *Transfers*, closed tab, Ctrl+C in the terminal,
  Escape or Ctrl+C in the panel), an error or 30 s of silence: the server sends the cancel sequence, drops what is
  left of the stream and shows the prompt again. No resume, no retry.
- **Names from the host** are untrusted: last path element only, control,
  bidi and reserved characters replaced, 255 bytes at most.
- **Recording**: neither the protocol nor the file's bytes, only the line
  the terminal shows, such as `[report.pdf, 1.2 MiB: downloaded]`.
- Not supported: Windows hosts (ConPTY redraws the output, and there is no
  `sz`), and inside `tmux` or `screen`.

## #492: what is wrong today

| Path | State |
|---|---|
| File names, listings, arguments, environment | right: Go and the agent use the wide Windows API |
| Terminal output and input | right: ConPTY is UTF-8 on both sides, whatever the code page |
| Windows plugins | right: each sets PowerShell's output to UTF-8 |
| **Output of a command run without a terminal** (run, bulk run, MCP) | **wrong**: programs write the OEM code page into a pipe, and JSON turns each such byte into `�`. The agent converts output that is not UTF-8 from the OEM code page |
| **Recordings**, on every system | **wrong**: a character split over two reads becomes `�`. The writer keeps the incomplete end for the next event |
