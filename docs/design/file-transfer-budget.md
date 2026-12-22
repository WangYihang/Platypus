# A budget for what an agent link has under way

All streams of an agent's connection wait in one queue. Without a limit, a
file transfer fills it, and a key press in a terminal waits behind: 0.25 s
beside one download at 10 Mbit/s, 0.8 s beside four.

**How.** Each side limits what all its streams together have under way
(`internal/link/budget.go`). The limit follows the line: it grows until the
queue is 50 ms long, and shrinks when it is longer. Data goes in pieces of
16 KiB. After each one the sender asks on a small stream of its own
(`STREAM_TYPE_LINK_ARRIVALS`) whether it arrived. The answer is the clock of
the other side, so that only the way there counts: with round trips, a
download would slow down an upload.

- **All streams**, not only files: also terminals, commands and streams that
  another replica opens. 4 KiB of each may go outside the budget, so a key
  press never waits for its turn.
- **A slow reader** holds up its own stream only.
- **Larger window.** With a budget, each stream may have 2 MiB under way
  instead of 256 KiB, which makes a single transfer over a distance faster.
- **Other versions.** Both sides say in the handshake that they have a budget.
  If one does not, everything is as before.
- **No answer** for 10 s: the budget is off for 30 s, then tried again.

Key press (median) and speed of all transfers together. Real server, agent and
file plugins on a simulated line, before and with the budget:

| Line, round trip | Transfers | Before | Budget |
|---|---|---|---|
| 10 Mbit/s, 40 ms | 1 download | 247 ms, 0.97 MB/s | 98 ms, 1.21 MB/s |
| | 4 downloads | 823 ms, 1.3 MB/s | 86 ms, 1.23 MB/s |
| | 4 uploads | 400 ms, 1.28 MB/s | 86 ms, 1.22 MB/s |
| | 1 archive | 195 ms, 0.92 MB/s | 99 ms, 1.22 MB/s |
| | 1 download, 1 upload | 247 ms, 0.96 and 0.81 MB/s | 194 ms, 1.13 and 1.09 MB/s |
| 100 Mbit/s, 40 ms | 1 download | 57 ms, 3.3 MB/s | 86 ms, 11.9 MB/s |
| | 1 upload | 42 ms, 2.7 MB/s | 53 ms, 7.6 MB/s |
| 100 Mbit/s, 200 ms | 1 download | 202 ms, 1.1 MB/s | 202 ms, 5.0 MB/s |
| | 1 upload | 202 ms, 1.0 MB/s | 202 ms, 5.1 MB/s |
| | 8 downloads | 218 ms, 4.4 MB/s | 252 ms, 12.3 MB/s |

**Memory.** What a slow reader has not read waits in the memory of the side
that receives: up to 4 MiB for each transfer, before 0.5 MiB. That is 80 MiB
for 20 downloads that nobody reads, on the server; for uploads, on the agent.
