# A weekly summary (#654)

**Status: proposed.** On Monday at 9 one message arrives in the channel of the team: two disks are nearly full, five hosts miss security
updates, 14 alerts last week and 3 of them still open. Nobody has to open Platypus to know what the week needs.

| Drawing | 1440 | 390 |
|---|---|---|
| Turning it on for a channel | ![](weekly-summary/1-channel-1440.webp) | ![](weekly-summary/1-channel-390.webp) |
| The message | ![](weekly-summary/2-message-1440.webp) | ![](weekly-summary/2-message-390.webp) |

## 1. Turning it on

A box in the dialog of a channel, off by default, with weekday, time and time zone (suggested: Monday, 09:00, the zone of the browser).
Each channel belongs to one project and has its own box, so two channels can get it on different days.

It needs `alerts:manage`, as the rest of the dialog, and `inventory:read` and `hosts:read`, because the message tells what these protect.

## 2. What it says

| Part | What counts | Where from |
|---|---|---|
| Disks nearly full | 90% used or more, the value where the built-in rule starts. The fullest first | the newest usage |
| Security updates not installed | hosts with at least one, most first | the daily package check |
| Alerts of the last 7 days | how many were opened, how many of them are still open, by severity, and the most frequent rule | the alerts |
| Hosts that are gone | offline for more than a day. Archived hosts do not count | the hosts |

- **Short:** each part has a count, at most three names, "and 2 more", and a link to its page. A part with nothing to tell is left out.
- **What is not known is said:** "2 of 18 hosts have no data on disks or updates". Without this line, a host that is not checked would look healthy.
- **A week with nothing to do** gets one line: "Nothing needs attention" (question 1).
- Security updates are known on Linux only, as today.

| Channel | Form |
|---|---|
| Chat and mail | as in the drawing, in the language of the channel |
| ntfy, Gotify, Bark | only the counts, one link to the overview, lowest urgency: no sound where the app allows it |
| JSON webhook | event `weekly_summary` with all counts and the named hosts, in English |

## 3. Sent once

- The channel stores its next time. The leading server looks for channels that are due, in the loop that sends messages today.
- In one transaction it moves the next time forward, only if it is still the old one, and writes the message with its facts. If two servers
  both believe to lead, only one of them can do that.
- From there it is a message as every other: the same retries (8 in about 12 hours), the same list of sent messages under the channel.
  If the receiver took the message but its answer was lost, a retry can send it twice, as with alerts today.
- It is a message of its own, not mixed with alerts. The limit of one message in 30 seconds (mail: 5 minutes) holds.
- **The server was off on Monday at 9:** it is sent late, up to a day. After that it is left out, and the next one comes a week later.
- **The channel is turned off:** nothing is collected for later. Summer time does not move the hour.
- The numbers are those of the moment it is written; a retry does not count again.

## 4. Not in the first version

- Other rhythms (daily, monthly), a choice of parts or limits, a comparison with last week, charts, a PDF.
- One summary over several projects, hosts by tag, a preview or "send now". The test button shows as today that the channel works.
- Vulnerabilities (CVE): most of them go away with the security updates that are in the message.

## 5. Files

- **New:** `internal/alerts/summary.go`, `internal/storage/weekly_summary.go`, `desktop/frontend/src/pages/alerts/WeeklySummary.tsx`.
- **Changed:** `internal/storage/alert_channels.go`, `channel_events.go`; `internal/alerts/channels.go`, `channel_message.go`, `words.go`, `push.go`;
  `internal/operations/ops_alert_channels.go`; `AlertChannelDialog.tsx`, `messageExamples.json`, `locales/*/alerts.json`; the guide in both languages.
- #655 changes some of these too (`channel_message.go`, `words.go`, `alerts.json`). So this one is built after #655 is merged into the branch.
- **Database:** one migration that adds columns for the schedule and the next time to `alert_channels`.
- No new operation: API, SDK and CLI get the fields of the channel.

## Questions for the owner

1. **Send it also when nothing needs attention?** Recommended: yes, one line: "Production: nothing needs attention, 18 hosts checked".
   Cost: a message in quiet weeks. Without it, silence can mean "all is well" or "the channel is broken".
2. **Is "gone" one day offline?** Recommended: yes. A laptop that was off over the weekend is then named on Monday. With 7 days it would not be,
   but a server that failed on Friday would be missing from Monday's message too. Cost: projects with many laptops see a longer list; only three are named.
