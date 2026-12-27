# How the network changed

**Status: built for v2.8.0 (#678).** Hosts connect through
others ([mesh.md](mesh.md)), and the topology shows only the present way of each. At 3 a.m.
20 hosts went offline together; in the morning all are back and nobody sees that they were
all behind gw-01. This keeps the ways of the past and shows them.

## What is kept

**No new table.** The server takes one link per agent, and a host that takes another way
makes a new link, so `sessions` already has one row for each way that a host ever had, with
its start and end. What is missing is which way it was, and why. These columns:

| Column | From | |
|---|---|---|
| `via_host_id` | the `Next` of the hello | the host it goes through, `''` = direct, NULL = a row from before |
| `rtt_ms` | the pings | a round trip, soon after the start and the last one at the end |
| `why` | new on the agent | why it made this link: started, ended, silent, or a better way (faster, shorter, …) |
| `was_rtt_ms`, `new_rtt_ms`, `was_load`, `new_load` | `Better` of the hello, since migration 000159 | what the agent measured when it left for a better way: both latencies, of the old way the median of the last three answers, and the connections of the busiest host on each |
| `ended_by` | who said when it ended | the agent, the end of the connection, silence (a late guess), or a stop of the server |

The agent also says **how long it had heard nothing**. That is a duration, so its clock does not matter, and it
is not kept: the new link corrects the end of the row before it.

- **Only the next host is kept, never the whole way.** The way at a time is put together
  from the next hosts at that time. When a host moves to a better way, those behind it
  follow only at their next look (up to about 2 minutes), so for that long the upper part
  drawn can be ahead of the true one. Today's topology has the same.
- **A better way is a change, not an outage**: the link ends and the next begins within
  milliseconds. It is drawn in white, never as "offline".
- An agent without the new fields: "原因未知". For a row from before, the way itself is
  unknown, and the host is drawn at the server. Online and offline of the last 90 days are there on the first day.

**Size.** Measured with SQLite, 19,000 rows and the five indexes of today: 734 bytes a row
now, 41 more with the columns. 272 hosts for 30 days, with one reconnect a day each and ten
bad nights in which every host changes four times, are 19,000 rows: 14 MB, of which **under
1 MB is new**. PostgreSQL was not measured. Old rows go as today: `sessions.retention_days`,
90 by default.

## How exact it is

- Agents notice a silent way after 4 to 6 seconds, the server only after up to about 40.
  Once a host is back, its loss is dated as the start of the new link less the silence.
  Until then the server's time counts, and the entry says "约".
- A host between that lost its power cannot say when. Those behind it know when they last
  heard of it, so the UI takes that time, still with "约" (`past/late.ts`).
- **"gw-01 离线" as a reason is a conclusion of the server**: the host that they went through
  was lost within the same minute. It is the rule that alerts already use (`lostWith`).
  Why gw-01 itself was lost is not known and not said; only whether its agent restarted.
- A server that stops closes all rows at once and marks them (`ended_by`). It says nothing of
  the hosts: they wait ("等待重连") until a minute after any host is back, and only then are
  offline (`past/stops.ts`; for now the server says it, `waiting`, in `host_waiting.go`). A stop is one entry, a grey line on the bar and never red.

**Several replicas.** The one that holds the link writes the row, by its own clock. For one
host the order is `(connected_at, id)`, and a row that overlaps the next ends where that
begins. Between hosts, clocks may differ by a second or two: changes that close together are
one entry and no order is claimed.

## Reads

`GET /projects/{pid}/topology/history?from&to`, `hosts:read`: the state at `from`, one row a
host, and the rows after it. The browser works out any moment from that, so dragging asks
nothing. Of each host it gives the newest 200, so that one that connects again and again does not
hide the others, and names it in `cut`. Over 5,000 rows it gives counts for 300 steps; the list then says so, and a click on
the bar goes to the next shorter span around that time. At most 400 days can be asked for, and
the reaper keeps at most 10,000 closed rows of a host.

A new link raises the revision of the list of hosts, so that open pages hear of a host that
took another way within seconds, though it was never offline.

**A person limited to some hosts (#612)** gets the rows of these only. A host between that
they may not see is "另一台主机", as in the topology today, and all such hosts are the same
one: "仍通过另一台主机连接" does not tell that there are two. That a way changed, when and
how fast it was is about their own host and is said. Bar and numbers count visible hosts
only. The tags of now decide, also about the past.

## In the UI

- **Now**: the topology as it is, with a bar below. A change is shown as cause and then effect
  (`stage.ts`): states and colors at once, and the connection that failed in red with a cross; after 1 s the
  others make room and the view changes; then the hosts go one after another, all within 2.6 s.
  A page hears of changes every 3 s, so one fault comes in parts: a host whose own connection failed waits up to 3.5 s for
  those behind it, and all go in one movement. The hosts behind a home keep their outlines there, so nobody else moves.
  With `prefers-reduced-motion` they are there at once after the same moment.
  An offline host stays behind the one it was last behind, and an
  empty place is kept for an hour, so that who comes back finds it. Where cards without processor and memory make all hosts
  fit beside the bar, those are used, also when only so the empty places have room: a carrier must not go to another column.
- **Latency per line** (`hops.ts`): the server measures only the way to each host, so of a line behind a host the picture has
  the difference of two. Each host is measured every 20 s at its own time and shows the median of the last three, so for up to 20 s a line in front that became slow
  would be blamed on the next one: another value counts only when it is still so 25 s later. To measure each line, an agent would have to
  send the round trip to its next host (the kernel knows that of the TCP connection) with the heartbeat, for a new field of the topology.
  When a host takes another way, those behind it go on over its old one until they look themselves (1 to 3 minutes), and the difference would
  blame the line between. It is not shown while the session of the host behind is older than that of the one in front, for 4 minutes at most:
  after a restart of the server that order means nothing. The past has no latency per line.
- **A slow way is seen before it is left**: until the host goes, its old line and card show what the agent had measured there (`was_rtt_ms`). The
  server's own number is too old for that: an agent leaves a slow way after some seconds, and the server shows it after 20 to 40.
  A page asks for the topology every 20 s, over 200 hosts every minute.
- **The last change** is a line between picture and bar, always there so that the picture keeps its height. It is
  the entry of the list; while the host that failed first is not back, the one of the loss: one line for one cause, also over 60 hosts. Once it is back, that
  leads, with how many returned to it. A carrier whose line takes 200 ms or more, and 100 ms more than when its session began, leads until something newer happens. A host that left a slow way and those behind it that did so too are one line as well. "Lost its connection to" is said
  if the agent was back within a minute and says `ended` or `silent`; else the host "went offline".
- **Bar**: up is back or another way, down is offline. 1 minute, 1 hour, 24 hours, 7, 30 and
  90 days, so that all that is kept can be reached. On a phone it is above the picture.
  Nothing happened: "过去 24 小时没有变动。最近一次：…", which leads there.
- **The past**: a strip "正在查看过去", the time and how long ago, and a white button
  "回到现在". What comes after the chosen time is dim.
- **Playing** goes from change to change and says what it skips ("跳过 29 分钟，没有变动").
- **List**: hosts that did the same together are one entry that opens. One click goes to
  the time, a click on a host also lights its whole way.
- **Keys** on the bar: left and right for the change before and after, with Shift a small
  step, Home, End for now, Space plays, Esc returns. With `prefers-reduced-motion` nothing
  glides; playing goes in steps.

**A calm picture.** Each host has one place for the whole span shown, behind the host it was
with first. While it is away the place stays, as an outline with its name; at the other host
it gets a place at the end. Hosts, not their own way, that jump at each change:

| | the layout of today | places kept |
|---|---|---|
| 26 hosts, the outage | 10 on average, 23 at worst | 0 |
| 272 hosts, a lab run | 196 on average, 266 at worst | 0 |

Room for guests is made once, when the first one comes, and the view then zooms out a little.

**Over 60 hosts**: one box for each network (`relayNets`, /24 or /64), one square for each
host. Nothing moves, only lines, colours and numbers change. Boxes by the host in between do
not work: in the lab run about 80 hosts carried others, up to 8 levels deep. **Phone**: only
hosts that carry others are rows, the rest are squares in them.

## Decided by the owner

1. The ways are kept as long as closed sessions, 90 days: one setting, under 1 MB a month.
2. The bar is there in projects where no host goes through another, too: "who went offline
   together" helps there as well.
3. The agent got the two fields: without them the list says when and where, not why.
4. The tags of now decide what a limited person sees of the past. Anything else would need a
   history of tags.
5. Networks as boxes over 60 hosts. The other choice, tags, is not known for every host.

**Ways are kept only from the upgrade on.** Not in it: load and traffic of the past, comparing
two moments, export, new alerts, a command of the CLI, why a host lost its network.
