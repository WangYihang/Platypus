# A weekly summary (#654)

**Status: accepted and built.** On Monday at 9 one message arrives in the channel of the team: two disks are nearly full, five hosts miss security
updates, 14 alerts last week and 3 of them still open. Nobody has to open Platypus to know what the week needs.

| Picture | 1440 | 390 |
|---|---|---|
| Turning it on for a channel | ![](weekly-summary/1-channel-1440.webp) | ![](weekly-summary/1-channel-390.webp) |
| The message, here a mail | ![](weekly-summary/2-message-1440.webp) | ![](weekly-summary/2-message-390.webp) |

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
| Hosts that are gone | offline for more than a day. Archived hosts do not count, and gone ones are in none of the other parts | the hosts |

- **Short:** each part has a count, at most three names, "and 2 more", and a link to its page. A part with nothing to tell is left out.
- **What is not known is said:** "No data on disks or updates: 2 of 18 hosts", with their names. Data on disks counts for a day, on updates
  for a week. Without this line, a host that is not checked would look healthy.
- **A week with nothing to do** gets one line: "Everything is in order, 18 hosts checked".
- Security updates are known on Linux only, as today.

| Channel | Form |
|---|---|
| Chat and mail | as in the picture, in the language of the channel. Where a service has no room for all, only the counts |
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

- Collecting, the time and the texts: `internal/alerts/summary.go`; storage: `internal/storage/weekly_summary.go`; the box in the dialog:
  `desktop/frontend/src/pages/alerts/WeeklySummary.tsx`.
- **Database:** migration 000138 adds the schedule and the next time to `alert_channels`, and what a summary says to `alert_deliveries`.
- No new operation: API, SDK and CLI get the field `weekly_summary` of the channel.

## Decided by the owner

1. **It is sent also when nothing needs attention.** Without it, silence could mean "all is well" or "the channel is broken".
2. **"Gone" is one day offline.** A laptop that was off over the weekend is then named on Monday. With 7 days, a server that failed on
   Friday would be missing from Monday's message too.

## The PDF of a mail (proposed)

**Status: built; the look and the texts wait for the owner.** A mail has only the numbers and the first three tasks, and a PDF has the whole lists. Without the PDF (switched off, a quiet
week, or it could not be made) the mail stays as it is now. The other kinds of channels stay as they are.

[The sample](weekly-summary/sample.pdf) has made-up data of 18 hosts.

| | |
|---|---|
| Cover, contents | ![Cover](weekly-summary/pdf-1-cover.webp) ![Contents](weekly-summary/pdf-2-contents.webp) |
| What a manager reads | ![Overview](weekly-summary/pdf-3-overview.webp) |
| Alerts | ![Alerts by day and rule](weekly-summary/pdf-5-alerts.webp) ![Open alerts, offline hosts, hosts without data](weekly-summary/pdf-6-open.webp) |

### The look of the mail

**Status: built as D, waits for the choice of the owner.** It is the look of the web UI: no fill, hairlines, one black button, and red only
where something is critical or high. The mails about alerts and the test mail have the same frame.

| | 1440 | 390 |
|---|---|---|
| C: the numbers as cells | ![C](weekly-summary/mail-c-1440.webp) | ![C](weekly-summary/mail-c-390.webp) |
| C in dark mode | ![C, dark](weekly-summary/mail-c-1440-dark.webp) | ![C, dark](weekly-summary/mail-c-390-dark.webp) |
| D: the numbers as a list | ![D](weekly-summary/mail-d-1440.webp) | ![D](weekly-summary/mail-d-390.webp) |
| D in dark mode | ![D, dark](weekly-summary/mail-d-1440-dark.webp) | ![D, dark](weekly-summary/mail-d-390-dark.webp) |
| An alert | ![Alert](weekly-summary/mail-alert-1440.webp) | ![Alert](weekly-summary/mail-alert-390.webp) |
| An alert in dark mode | ![Alert, dark](weekly-summary/mail-alert-1440-dark.webp) | |

- Tables and inline styles; the mark comes with the mail, so nothing is fetched and nobody learns that it was opened. A test
  refuses other elements, styles and addresses.
- Fonts are not loaded: Geist where it is installed, else that of the system.
- Outlook on Windows shows square corners, and its own dark colours, as Gmail does.

### The report

- **What to do first** has six tasks at most: critical alerts, disks from 95%, alerts of severity high, hosts that are offline, other full disks, updates.
- **Changes** need nothing new in the database: the alerts of the week before and the use of a disk 7 days ago are there already.
- A chapter without anything is left out; a list has 200 rows at most and says how many there are.
- **Open alerts** are all that are not over, also of earlier weeks, so that an old critical one is not missing. The number of the mail counts
  those of this week, and the chapter says how many are older.
- **The box** is a setting of the channel, `weekly_report`, as `host_details` is of a webhook. So the database stays as it is. The dialog ticks
  it with the summary; the API has it off unless it is given. It needs `hosts:read` and `inventory:read`.
- **Made when the mail is sent**, from the same data as the numbers of the mail, one at a time, and not kept. 10,000 hosts give less than 1 MB; more
  than 5 MB is not sent. If the PDF fails, the mail goes out with the names and says that the PDF is missing.
- **Changes** are left out for a project younger than two weeks, and where alerts are kept for less than two weeks.
- Layout: `internal/pdfbook`, shared with the [host report](host-report.md). Content: `internal/weeklyreport`. Data: `internal/alerts/weekly_report.go`.
