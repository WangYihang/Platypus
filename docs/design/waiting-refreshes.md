# A refresh that waits for a free place (#703)

**Status: built, for v2.14.0.** The pictures are of the real web UI and a real server that was built with no places at all.

**In short.** One server process does at most 500 readings and actions on hosts at a time (`maxDetached`), of which at most 400 are
readings (`maxDetachedReads`). A reading that finds no place was refused after ten seconds. Now it becomes a queued task, and starts by itself when a place is free.
With a free place nothing is different, and nothing is stored first.

It is the task that a long reading has been since v2.9.0 (`inventory_read`), one step earlier: `queued` before `running`. So there is no new kind,
state, table or migration. The only new word is the code `server_busy`, for one that waited too long.

## What a person sees

| Picture | Shows |
|---|---|
| Host: [wide](waiting-refreshes/1-host-1440.webp), [narrow](waiting-refreshes/1-host-390.webp) | Since when it waits, that it starts by itself, and *Cancel* beside *Collect now*. Chinese: [wide](waiting-refreshes/1-host-zh-1440.webp), [narrow](waiting-refreshes/1-host-zh-390.webp) |
| List of tasks: [wide](waiting-refreshes/2-tasks-1440.webp), [narrow](waiting-refreshes/2-tasks-390.webp) | *Waiting* in place of *Running*. Chinese: [wide](waiting-refreshes/2-tasks-zh-1440.webp), [narrow](waiting-refreshes/2-tasks-zh-390.webp) |
| The task: [wide](waiting-refreshes/3-task-1440.webp), [narrow](waiting-refreshes/3-task-390.webp) | Why it waits, and *Stop task…*. Chinese: [wide](waiting-refreshes/3-task-zh-1440.webp), [narrow](waiting-refreshes/3-task-zh-390.webp) |
| Status bar, on a wide screen | *1 task waiting* while every unfinished task waits, and *running* as soon as one runs. |

## What was decided

| Question | Answer |
|---|---|
| When is it stored? | After two seconds without a place, when the API answers 202 anyway. At once if others wait on this server already, so nobody gets ahead of them |
| Who is next? | The oldest of the person who has the fewest readings going on, counted over all replicas. Somebody with a thousand in the queue delays another person by one reading, not by a thousand. There is no limit per person |
| How many can wait? | One per host and kind. A second click, also by somebody else, gets the first task |
| How long? | An hour. Then it is `failed` with `server_busy` and can be retried |
| The server restarts | It stays queued. Whichever server has a place starts it. A server that stops starts no more of them |
| Several replicas | Each starts what it has places for. The claim of the row, as for other tasks, lets only one have it |
| The right, the token or the host is gone | Checked again at its turn, by the same code as for other tasks, and again by the reading itself. It ends as `cancelled` with the reason. Nothing is sent to the host |
| The host is offline when asked | Refused at once, as before. Nothing is stored |
| The host went offline while it waited | It is passed over for a minute, as after a restart, and then ends as `offline`. Others go on meanwhile |
| Two at once | If the same is being read when it is its turn, it waits for the end and reads again |

**What programs get**

| Who | Gets |
|---|---|
| REST and SDKs | 202 with `reading`, as for one that takes long, and `waiting_task_id`. The inventory status has the same. A client that polls until `reading_since_unix` is gone works unchanged |
| AI clients | An error (`conflict`): since when it waits, that it starts by itself, and that `get_inventory_status` says when it is done. They still cannot see or cancel tasks |
| `platypus-cli` | Has no refresh |

**What does not wait**, and is refused after ten seconds as before: starting, stopping and restarting services and containers, because nobody wants
a restart an hour later; the containers page that reads when it is opened; and the lists of a comparison of hosts.

## What to know

- **500 is now one number.** Each part of the server (REST, AI clients, calls on many hosts) had 500 places of its own. They share them now, as was meant.
- **100 of the 500 are only for actions.** Otherwise somebody who may only refresh could fill all places on slow hosts, and nobody could restart a service.
  Actions may take the other 400 as well; then readings wait. Everybody holds one place and never waits for a second, so nothing can lock up.
- **The task belongs to who asked first.** If that person loses the right, it ends for the second one as well, who has to click again.
- **Without a [KEK](../configuration.md#the-ca-key-encryption-key)** nothing can be stored, so a reading is refused after ten seconds as before.
- **The activity log** has the request with `waiting_task`, and a second row with the result once it was read. A task that ends without a reading is only in the list of tasks.
- **An older version** leaves such tasks queued. They can be cancelled there.
- The rate limit counts the request, not the start of the task.

## Where it is

`internal/operations/waiting_reads.go` starts and gives up; `internal/storage/waiting_reads.go` has the order and the one per host and kind.
The tests in `waiting_reads_test.go` take all places and cover a restart, two replicas, a revoked and an expired token, a lost right, an archived host, the turns, and the places that readings leave to actions, on SQLite and PostgreSQL.
`newDetached` in `places.go` has both numbers.
