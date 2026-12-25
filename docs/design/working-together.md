# Working together: alerts (#655) and hosts (#656)

**Status: the part about hosts (#656) is built, the part about alerts (#655) is proposed.** At 3 a.m. five people get the same message: one takes the alert, the others see
it and go on sleeping. Before somebody restarts nginx on web-01, they see that a colleague has a terminal open there.

| Drawing | 1440 | 390 |
|---|---|---|
| Alerts: who has which | ![](working-together/1-alerts-1440.webp) | ![](working-together/1-alerts-390.webp) |
| One alert: who has it, comments, last time | ![](working-together/2-alert-1440.webp) | ![](working-together/2-alert-390.webp) |
| A host: who works on it now | ![](working-together/3-host-1440.webp) | ![](working-together/3-host-390.webp) |
| The question before a restart | ![](working-together/4-question-1440.webp) | ![](working-together/4-question-390.webp) |

## 1. Taking an alert (#655)

**Taking and acknowledging stay two things.** *Taken* means "I am working on it". *Acknowledged* means "seen,
nothing more to do", as today. One button for both would do harm: acknowledging a new SSH key or a login finishes
the alert, and after an intrusion it also stops the extra hourly collection, just when somebody starts to look.

| | |
|---|---|
| Take | only an open alert that nobody has. If two people press at once, the second is told who has it |
| Take over | a button of its own, on an alert that somebody else has |
| Give back | only by the person who has it. There is no time limit: the page shows since when |
| Acknowledge, mute | as today, by anybody who may, whether it is taken or not |

- The state stays `open`; the alert gets `taken_by` and `taken_at`. The list shows *lina 处理中* in place of the state,
  on the phone too, where the state is not shown today.
- The Chinese word for the open state becomes 未确认 everywhere: 未处理 (not handled) beside 处理中 (being handled) is wrong.

**What the channels say.** Only what changes for the people who were woken:

| Event | Message |
|---|---|
| Taken | one line, "lina is working on it", silent where the channel can do that (ntfy, gotify, Bark) |
| Given back | one line, with the urgency of the alert, because nobody has it now |
| Taken over, acknowledged, commented | nothing |

- Only channels that were told of the alert hear it. A take waits about 30 seconds: several takes become one message, and
  one that is given back at once is never sent. If the alert itself was not sent yet, its line carries the name.
- Three or more hosts with the same trouble stay one line. Mutes, the language of the channel and the limit of one
  message in 30 seconds (mail: 5 minutes) hold as they are. A name with an `@` is left out, as today.
- The JSON webhook gets the events `taken` and `released`. A receiver that knows only `opened` and `resolved` can ignore them.

**When the alert ends or comes back**

| | |
|---|---|
| It ends | the name stays as a record of who had it. The usual "resolved" message goes out |
| It comes back within the cooldown (1 hour by default) | it is the same alert, as today: same person, same comments |
| It comes back later | it is a new alert, and nobody has it |
| It was acknowledged and gets more severe | it opens again, as today, and nobody has it |

**Comments**

- Plain text, up to 2,000 characters, 100 per alert, also after its end. No editing: delete and write again.
- Everybody who sees the alert reads them. The author deletes their own; `alerts:manage` (admins) deletes any.
  The activity log keeps who deleted whose comment, not the text. Comments go when the alert goes.
- **Last time:** the alert shows the comments of the newest earlier alert with the same rule and the same subject (host
  and disk, host and service) that has any. It is an exact match on an index that exists. A changed rule still
  matches; a deleted and rewritten one does not.

## 2. Who is working on a host (#656)

| Counts | Does not count |
|---|---|
| Open terminals, also in containers and from the CLI or SDK | Reading pages |
| Remote desktops and tunnels | Collection by the server itself |
| File transfers while bytes move | An upload that waits for its owner to come back |
| Tasks while they run on this host. A scheduled one is shown as scheduled, not as a person | Tasks that wait or have ended there |
| Single commands by API, MCP or CLI that run for more than 2 seconds | Shorter ones: they would only flicker |

**Where the server knows it from.** Today only the server that holds a terminal or a desktop knows of it, in its memory.

- A small table `host_work` (host, user, kind, server, start) gets a row when a terminal, desktop, transfer or command
  begins and loses it at the end. All servers of one database read the same rows.
- It is cleaned like the tunnels: at the start of a server, and by the leader when a server is dead. A delete
  that fails is tried again every 10 seconds until the row is gone.
- Tunnels, tasks and uploads in parts are read from their own tables. `file_transfers` is not used: after a server is
  killed its rows can say "running" for ever.

**How old it may be.** A question reads it when it opens. The host page reads it every 15 seconds while it is visible.
What a dead server left is gone within about 20 seconds, a delete that failed soon after the database answers again.

**Who sees whom.** Whoever has `activity:read` on the host. The activity log already tells them who opened a
terminal there, so nobody learns more than today. They see the person, the kind and the start, never commands, file
names or titles. The link to a task or a transfer is there only for those who may open it. Without the permission
there is no section and no line in the question, not even a number.

**The line in the question.** "3 other people are working on this host: wanglei (terminal, 42 minutes), …"

- Before: stop or restart of a service or container, removal of a container, installing updates, update or stop of the
  agent, archiving or removing a host. For several hosts it is one line with the number of hosts and people.
- It informs and never blocks. If it cannot be read, the question says so and still works.
- Your own work is on the page, marked 你, and not in the question.

**Room for sharing a terminal (#619).** A terminal's row says which server holds it. With the terminal's own id, which it gets then, that
is what "look on" needs later: a button on the row, and the way between servers that exists. Nothing of it is built now.

## 3. Permissions, API, MCP, CLI, SDK

No new permission.

| Action | Permission |
|---|---|
| Take, take over, give back, comment | `alerts:ack` (operators, admins) |
| Delete the comment of somebody else | `alerts:manage` (admins) |
| See who works on a host | `activity:read` (viewers, operators, admins) |

- **API:** `POST /alerts/take {ids, take_over}` and `/alerts/release {ids}`, up to 200 as with acknowledge; comments
  under `/alerts/{id}/comments`; `GET /host_work?host_id=` for the page and a question about one host, without `host_id` for a question about several. The SDK is generated from it.
- **MCP:** `get_alert` shows person and comments by itself. One new read-only tool, `list_host_work`, so that an AI client
  can look before it restarts something. Its alert tools stay read-only.
- **CLI:** `alert take` with `--release` and `--take-over`; `alert show` prints person and comments.
- **Activity log:** `alert.take`, `alert.release`, `alert.comment`, `alert.comment.delete`. Pages follow by `alerts_changed`.
- **Database:** two migrations that only add: 135 the table `host_work`, 136 two columns on `alerts` and the table `alert_comments`.

## 4. Not in the first version

- Duty rosters, escalation when nobody takes an alert, giving an alert to somebody else, mentions.
- Comments in channels, with formatting or files, or written by CLI or MCP.
- Reserving or locking a host, who works in the list of hosts, how long a terminal has been idle.
- SSH logins that do not go through Platypus: the page of logins shows those.

## Questions for the owner

1. **Two buttons, *take* and *acknowledge*?** Recommended: yes. Lina takes "disk 97%" at 3:00, and acknowledges only what
   needs no work. Cost: people learn one more word, and a row has one more button.
2. **May giving back wake people?** Recommended: yes, with the urgency of the alert. Lina gives a critical alert back at 4:00
   and nobody else would know. Cost: now and then a second message at night for the same alert.
3. **May viewers see who works on a host?** Recommended: yes, as they can read it in the activity log today. A viewer sees "wanglei,
   terminal, 42 minutes". Cost: it is easier to see than before; to hide it, a role must lose the activity log too.
4. **Tell the colleague that a restart is coming?** Recommended: later, with #619. Wanglei would read "admin restarts nginx" in
   their terminal. Cost of waiting: until then, whoever restarts has to call or write to them.
