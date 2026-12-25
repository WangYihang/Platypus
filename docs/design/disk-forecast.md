# When a disk will be full (#670)

**Status: accepted** for v2.4.0; the owner's decisions are at the end. "At this rate `/var/lib/pgsql` on mes-01 is full in about 6 days", while it is at 87% and before anything fails.
The rule is silent rather than wrong: it speaks only about disks that have grown steadily for more than two weeks.

| Picture | 1440 | 390 |
|---|---|---|
| Usage of a host | ![](disk-forecast/1-usage-1440.webp) | ![](disk-forecast/1-usage-390.webp) |
| Disk space of a host | ![](disk-forecast/2-disk-space-1440.webp) | ![](disk-forecast/2-disk-space-390.webp) |
| The alert | ![](disk-forecast/3-alert-1440.webp) | ![](disk-forecast/3-alert-390.webp) |
| The rule | ![](disk-forecast/4-rule-1440.webp) | ![](disk-forecast/4-rule-390.webp) |
| Weekly summary | ![](disk-forecast/5-weekly-1440.webp) | ![](disk-forecast/5-weekly-390.webp) |
| Its PDF, page 4 | ![](disk-forecast/6-weekly-pdf.webp) | |

The pictures show the browser demo, which has made-up hosts, and a mail as the server makes it.

## 1. The rule

Stored today: how full each file system was at most, in tenths of a percent, per minute for 7 days and per hour for ever. The hours are enough.

1. Take the highest value of each of the last 17 whole days (UTC).
2. Compare each of the last 10 days with the same weekday a week before. That gives 10 weekly growths.
3. Say something only if the smallest is at least 1 point **and** at least half of the largest.
4. Days left = what is free, divided by the middle growth per day. Say it only up to 14 days.

- **Same weekday:** nightly backups, quiet weekends and a cleanup each Sunday cancel out.
- **Ten comparisons:** a jump raises only seven of them (eight if it spans midnight), so it never looks like growth.
- **Nothing is said** with fewer than 8 of the 10 comparisons (new host, long gaps), or when the newest hour is more than 2 points below the lowest
  hour of the day before yesterday: somebody has just cleaned up.

## 2. Does it hold?

Made-up series, one value an hour, 30 days from the first record, 1,000 of each kind with random sizes, checked once a day.
*Wrong*: the real day is off by more than 2 days and by more than a third. *False alert*: not full within 14 days, twice what the alert says.
A later jump or cleanup does not count against what was said before it. *Announced*: of the disks that were full on day 18 to 30, how many had an alert before, and the median time left.

| Series | Says something | First on day | Wrong statements | False alerts | Announced |
|---|---|---|---|---|---|
| Steady growth, less at weekends | 51% | 17 | 11% | 0 of 436 | 306 of 311, 4.7 days before |
| A backup each week, all kept | 18% | 23 | 32%: it grows in steps | 0 of 94 | 36 of 36, 6.1 days |
| Growth with a jump | 38% | 23 | 25% | 1 of 256 | 138 of 335, 5.1 days |
| Growth, host offline at times | 37% | 18 | 28% | 1 of 287 | 194 of 381, 3.8 days |
| Growth, cleaned once by hand | 44% | 17 | 12% | 0 of 293 | 110 of 113, 3.6 days |
| **A log that runs away in hours or days** | 1% | 24 | 0% | 0 of 8 | **6 of 480** |
| Logs with rotation | never | | | 0 | |
| Backups that come and go | never | | | 0 | |
| A jump, then flat | never | | | 0 | |
| Cleaned each Sunday | never | | | 0 | |
| Full (91 to 99%) but stable | never | | | 0 | |
| Up and down without a trend | 1 of 1,000 | 27 | 1 of 1 | 0 | |
| New host, filled with data, then flat | never | | | 0 | |
| `/boot`, a kernel now and then, 3 kept | never | | | 0 | |
| A cache that grows up to its limit | 1 of 1,000 | 17 | 1 of 1 | 0 | |
| **New logs, deleted after 30 days** | 10% | 26 | all | 19 of 19 | |

**Simpler rules are worse.** False alerts on the 10,000 disks of the last ten rows, which never fill: a line through 7 days 3,164, a line through
14 days with a good fit (R² of 0.9) 444, this rule 19.

What it cannot do:

- **Sudden growth.** A log that fills a disk in two days gets no estimate. That is the job of *High usage* (decision 2).
- **A limit it does not know.** New logs that are kept for 30 days grow like any others until day 30.
- After a jump or a cleanup it is silent for up to 17 days, and so is a new host.
- The series are invented and the rule was chosen on others of the same kinds, so real disks will differ. The order of the rules is more certain than the percentages.

## 3. Where it is shown

| Place | |
|---|---|
| Host → *Usage*, under the chart of the disks | Yes, a line for each disk with an estimate. Otherwise nothing, not even "no estimate" |
| Host → *Disk space* | Yes, the same line for the chosen file system: here somebody looks for what to delete |
| Overview | No new element. The open alert is counted there |
| List of hosts | No. The estimate would have to be stored for each host. The list of alerts can be filtered by this rule |
| Weekly summary | Yes: "Disks full within 14 days" (磁盘预计 14 天内写满). A disk from 90% stays under *Disks nearly full* and gets the date there. The PDF gets a column |
| Message that a host is online or offline | No. It is about the connection, and its disk value is the sum of all disks |

- **Text:** 按最近 17 天的增长，`/var/lib/pgsql` 约 6 天后写满（12月31日前后）。 Always "about", whole days, with the date. Colour only for "about 6 days".
- **Several file systems:** each is judged alone. Tmpfs, squashfs, network file systems and container layers are not recorded today, and a device mounted twice is
  recorded once. `/boot` needs no exception: one that really fills up is worth an alert.

## 4. The alert

- A new kind `disk_filling`, *Disk filling up* (磁盘即将写满), severity medium, **on**, 7 days (1 to 14 can be set). As with every rule, no channel gets it until somebody chooses one.
- **Checked once a day**, after midnight UTC. One alert for each disk; a new estimate changes nothing. The title has the date, not the days left, so it does not go stale.
- **It ends** when there is no estimate any more: cleaned up, enlarged, or no longer growing. Open ones are checked each hour, so it ends soon after a cleanup. While data is missing it
  stays, and from 98% too, because a full disk no longer grows. In the test 15 of about 1,350 disks with an alert got a second one.
- **With *High usage*:** a disk that has an open alert there gets none here. The other way round there can be two, first "full around 31 December", then "90% full".
- After the upgrade, disks with 17 days of data can alert at once, all in one message.

## 5. What is new

| Part | Lines, about |
|---|---|
| The rule and reading the days (`internal/hostmetrics/forecast.go`) | 110 |
| Alert kind, daily check, end, preview | 130 |
| `disk_forecasts` in the answers for usage and disk space: API, SDK, CLI, MCP | 40 |
| Weekly summary, mail and PDF | 70 |
| Web UI, demo, texts in two languages | 150 |
| Tests, among them the series of section 2 as fixed examples | 250 |

**No migration:** nothing is stored, and the kinds of rules are not a list in the database. Number 153 stays free. Reading 17 days of 1,000 hosts took 1.8 s on SQLite, so about 9 s a day for
5,000. The whole daily look took about 2 s on PostgreSQL 16, with 90 days of hours (2.1 million rows) and cold caches on a fast disk; the hourly look at 20 open alerts
took 0.06 s. The primary key is the index it needs. If `metrics.hours_retention_days` is less than 17, there are no estimates.

**Stays out:** a dotted line into the future, estimates for memory or inodes, "at this rate full in 5 hours", estimates over 14 days, a setting for the rule itself, machine learning.

## Decisions of the owner

1. **On by default.** On disks that grow, 2 of 1,366 alerts were false.
2. ***High usage* (90%) is on by default too, for new projects only.** Existing projects keep what they have. Example: a debug log fills `/` from 40% to 100% in two days. This rule
   says nothing, and without *High usage* nobody hears of it.
3. **14 days ahead, not 30.** Example: a new service that keeps its logs for 30 days. With 30 days about 4 in 10 such hosts would get a wrong estimate, with 14 days 1 in 10.
