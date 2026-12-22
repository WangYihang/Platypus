# File transfers and terminals on one link

**Status: proposed.** Measured with a prototype; no code is in the tree.

File transfers and terminals share an agent's connection, and nothing limits
what a transfer has under way. The time-based budget of port forwarding
([port-forwarding.md](port-forwarding.md)) can carry them too: **yes, in one
place and without a new protocol.**

**How.** `link.Session` wraps the streams of file reads, writes, archives and
uploads, and of forwarded connections. A write goes in pieces of 16 KiB
through one budget for each link and direction. After a piece the sender
sends a yamux ping. It waits in the same queue, so its answer says that the
piece has arrived. Every agent answers pings: uploads improve with the server
alone, downloads when the agent is new. Port forwarding then needs no
"arrived" of its own, which makes its protocol smaller.

Key press in a terminal (median), and speed of the transfers together, on a
simulated line; chunks of 256 KiB as in the file handlers:

| Line, round trip | Transfers | Today | Budget | Budget, window 2 MiB |
|---|---|---|---|---|
| 10 Mbit/s, 40 ms | 1 download | 231 ms, 1.06 MB/s | 112 ms, 1.22 MB/s | 111 ms, 1.24 MB/s |
| | 4 downloads | 819 ms, 1.25 MB/s | 110 ms, 1.19 MB/s | 123 ms, 1.22 MB/s |
| | 1 upload | 230 ms, 1.06 MB/s | 110 ms, 1.23 MB/s | 111 ms, 1.24 MB/s |
| | 4 uploads | 819 ms, 1.25 MB/s | 98 ms, 1.24 MB/s | 111 ms, 1.20 MB/s |
| 100 Mbit/s, 40 ms | 1 download | 41 ms, 4.2 MB/s | 42 ms, 4.0 MB/s | 90 ms, **12.4 MB/s** |
| 100 Mbit/s, 200 ms | 1 download | 201 ms, 1.18 MB/s | 201 ms, **0.8-0.9 MB/s** | 201 ms, **5.1 MB/s** |
| | 8 downloads | 201 ms, 9.4 MB/s | 203 ms, 9.5 MB/s | 251 ms, 12.4 MB/s |

**On a fast, distant line** the budget alone makes one download about a
quarter slower. What holds it back there is the window of 256 KiB per stream.
With the budget the window may grow, and one download becomes 4 times as fast
as today. Without it a larger window does harm: 0.9 s beside one download at
10 Mbit/s. So a side may offer 2 MiB only to a peer that has the budget.

**Costs.** About 80 lines and tests, and the budget moves to `internal/link`.
Up to 2 MiB of memory for each transfer whose reader is slow. Streams share
equally: beside 16 busy connections one download gets a tenth of the line.

**Recommendation:** budget and window together, not the budget alone.

**Not measured:** the real file plugins and disks, archives, a line with
losses, two replicas (the one that holds the link must read the stream's type).
