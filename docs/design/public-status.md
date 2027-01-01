# A public status page (#683)

**Status: proposed.** Nothing is built. The pictures are of a mock with invented data. [Three questions](#questions-for-the-owner) are for the owner.

**In one sentence: a project can publish one page that says, under names of its own choice, whether chosen services and containers run, and says
"not known" whenever Platypus is not sure.**

It is off until somebody chooses what it shows and publishes it.

| Public page | 1440 | 390 | Chinese |
|---|---|---|---|
| All well | ![](public-status/1-well-1440.webp) | ![](public-status/1-well-390.webp) | [1440](public-status/1-well-1440-zh.webp), [390](public-status/1-well-390-zh.webp) |
| One problem, with a notice | ![](public-status/2-problem-1440.webp) | ![](public-status/2-problem-390.webp) | [1440](public-status/2-problem-1440-zh.webp), [390](public-status/2-problem-390-zh.webp) |
| A fact that is not known | ![](public-status/3-unknown-1440.webp) | ![](public-status/3-unknown-390.webp) | [1440](public-status/3-unknown-1440-zh.webp), [390](public-status/3-unknown-390-zh.webp) |
| Maintenance now, and a planned one | ![](public-status/4-maintenance-1440.webp) | ![](public-status/4-maintenance-390.webp) | [1440](public-status/4-maintenance-1440-zh.webp), [390](public-status/4-maintenance-390-zh.webp) |

| *Settings → Status page* | 1440 | 390 | Chinese |
|---|---|---|---|
| Not published | ![](public-status/5-off-1440.webp) | ![](public-status/5-off-390.webp) | [1440](public-status/5-off-1440-zh.webp), [390](public-status/5-off-390-zh.webp) |
| Published | ![](public-status/6-published-1440.webp) | ![](public-status/6-published-390.webp) | [1440](public-status/6-published-1440-zh.webp), [390](public-status/6-published-390-zh.webp) |
| Add a service | ![](public-status/7-line-1440.webp) | ![](public-status/7-line-390.webp) | [1440](public-status/7-line-1440-zh.webp), [390](public-status/7-line-390-zh.webp) |
| Write a notice | ![](public-status/8-notice-1440.webp) | ![](public-status/8-notice-390.webp) | [1440](public-status/8-notice-1440-zh.webp), [390](public-status/8-notice-390-zh.webp) |

## Decided, and left out

| Question | Recommended | Rejected |
|---|---|---|
| What a line rests on | one or more services and containers on Linux hosts | open alerts: a rule can be off, muted or for other hosts, and then silence would be green |
| The word | *Running*, not *Works* | *Operational*: Platypus does not know that |
| Names | typed for the public, empty at first | host names with a filter |
| The answer | a page made by the server from a type of its own | a route of the web UI and a JSON answer, where a field can slip in |
| Notices | one text with a start and an end | a thread of updates, templates, subscribers |
| Who publishes | `projects:settings`, if the server allows public pages | everybody who may change alerts |
| While Platypus is down | nothing of ours; the page is one file that a script can copy elsewhere | a second service |
| Load | the page is made at most every 15 s and sent from memory | a limit for each address |
| History | none | bars of 90 days from data that has gaps |

Also left out: a logo and colours, a domain of its own (a proxy can do that), several pages in a project, feeds, e-mail, an API for visitors, hosts on Windows and macOS.

## 1. What a line rests on

What Platypus knows today:

| Fact | How fresh | Used? |
|---|---|---|
| Agent connected (`hosts.last_seen_at`) | written every 20 s, *online* for 60 s | only to doubt the rest. It says that the agent is there, not that anything works |
| State of each systemd or OpenRC service (`hostservices`), with `service_failed` and `service_looping` | every 5 minutes (`inventory.services_interval_minutes`) | **yes**. Stored for all services, not only for those that failed |
| State of each container (`host_containers`) | once a day, on connect, and when somebody opens the page | **yes**, but the chosen hosts have to be asked every 5 minutes too |
| Open ports | every hour, stored; live on request | no: old, and says no more than the service does |
| *Reachability*: does an address answer, is its certificate valid | only when a person asks | no. The best fact, but repeating it is monitoring, a feature of its own: [question 1](#questions-for-the-owner) |
| Alerts | as fresh as the facts above | no, see the table above. The judgement of *failed* and *keeps restarting* is made before any rule and is reused |

**So "Running" means: at the last look, the programs behind this name ran.** A website whose program runs and answers only errors is green.
The page says so in its last line, and the dialog where lines are made does too. A notice is the way to tell visitors what Platypus cannot see.

Each thing behind a line has one of three states:

| State | Service | Container |
|---|---|---|
| runs | `active` with a process, or `started` with OpenRC, and does not keep restarting | `running` |
| does not run | `failed`, `crashed`, stopped, or keeps restarting | `exited`, `dead`, `paused`, `restarting` |
| not known | starting or stopping at that moment; not in the last collection; and all cases below | the same; the container runtime did not answer |

- **Not known, whatever was seen last:** the host is offline; the fact is older than three intervals (15 minutes; an hour at most, however long the interval); the
  last collection was incomplete for it; collection is off; the host was archived or removed.
- **A host that is offline is never a problem on the page**, only not known: Platypus cannot tell a dead machine from a cut line. Whoever knows more writes a notice.
- After a restart of the server, lines are not known until the agents are back, mostly within a minute.
- **A stopped service is a problem here**, though it is none for alerts: somebody has said that it has to run.

A line with several things says *all of them* or *at least one*:

| | Running | Problem | Not known |
|---|---|---|---|
| all of them | all run | one does not run | else |
| at least one | one runs | none runs, all are known | else |

Up to 20 lines with up to 10 things each. Only what runs at that moment with a process can be chosen. A container is found again by host, runtime and name, as its id changes with every update.
Containers of Kubernetes cannot be chosen: their names do not last.

**The sentence at the top** takes the first that fits: a service has a problem; an incident is announced; a state is not known; maintenance is in progress; all services are running.
Only the last is green.

**The time** at the bottom is that of the *oldest* look that a known line rests on, not of the page. Visitors can be up to 5 minutes late, and the page says that too.

## 2. What visitors get, and how it stays that way

**On the page:** title, names of the lines, their states, notices with their times, the time of the last look, the interval. **Nothing else:** no host, address,
project, person, reason, version, id, not even that Platypus makes it. Reasons are only in *Settings*.

- **A type of its own.** A new package `internal/statuspage` has the type `Page` with these fields and the template. It imports nothing of Platypus, and a rule of
  `depguard` keeps it so. So the template cannot reach a host, and a new field of a host does not arrive here by itself.
- **One place fills it**: an operation that takes the facts and returns a name, a state and a time for each line.
- **Two tests**, as for [displays](wall-display.md#what-it-may-read): a list of all fields of `Page`, which fails when one is added; and a server with a marked text in every column
  about hosts, people and projects, none of which may be in the page or its headers.
- **One route, `GET /status/<key>`,** and it answers with HTML only. It takes no session or token, sets no cookie, and every failure gives the same short page. Unknown and withdrawn links look the same, `404`.
- **What a person types can still give something away.** If a name or a notice has the name or address of a host of the project in it, the form says so before it is saved. It does not refuse: a host may be called `shop`.
- **The link shows the address of the Platypus server**, and visitors have to be able to reach it. Both are said before publishing. Who does not want that puts a proxy with another name before it that passes only
  `/status/`; the page asks for nothing else.

**It does not load the web UI.** The first load of that is at 282.8 of 283 kB. The server makes this page from a Go template, as the HTML of a [host report](host-report.md): one file with its few styles in it, the fonts
of the system, no script. The mock has 3 to 4 kB. It asks for itself again every 60 s with `<meta http-equiv="refresh">`, and has a strict content security policy of its own, without scripts.
Rejected: a second entry of the frontend build, which has to bring React and the texts for a page that only shows a list. *Settings → Status page* is loaded like any other page, and adds only its route and its name in the menu to
the first load; **that may be more than the 0.2 kB left**, so the step that builds it has to save a little elsewhere.

**Language:** that of the browser, Chinese or English, with a link to the other. Names and notices stay as they were typed. **Times** are in a zone chosen for the page, and say so; without a script the page cannot know that of the visitor.

## 3. Notices

One form for both kinds:

| | Maintenance | Incident |
|---|---|---|
| Text | up to 500 characters, plain | the same |
| Start | chosen; shown before as *planned* | now |
| End | must be given | in 24 hours, can be changed |
| Services | if chosen, one that does not run or is not known shows *Maintenance* during that time | only named |

- **Written by** whoever may publish the page. Visitors do not see who it was.
- **Every notice has an end, and disappears then.** A forgotten "we are working on it" is worse than none. *End now* ends it at once. An incident is not ended by a service that runs again: a person wrote it, and
  only a person knows.
- A service that runs during maintenance stays *Running*. After the end the facts count again.
- No list of past notices for visitors; the activity log has them. At most 10 at a time.

## 4. Publishing and withdrawing

- **Two keys.** The server setting *Public status pages* is off, and needs `admin:settings`. Once it is on, whoever has `projects:settings` and `inventory:read` can publish
  the page of their project, one for each project. Only a person in a browser, no access token, and the page asks [who they are](confirm-identity.md) when it is published. Turning the setting off takes all pages down.
- **Before publishing**, a dialog shows the page as visitors will see it, and the address.
- **The link** has 12 random characters. It is public, not a secret: it may be in logs. It only keeps people from finding pages by trying names. The page asks search engines not to list it.
- **Withdraw** ends it within 15 seconds on all replicas. A browser or proxy may keep a copy for 30 seconds more, and nobody can take back what was saved. Lines and notices stay for the next time.
- **An old link** gives the same `404` as one that never was. Publishing again brings the **same** link back, as it stands on websites and in mails. For a new one, delete the page and make another.
- **It does not end with who made it**, unlike a [display](wall-display.md#when-something-ends): it gives them nothing that others do not have, and a public page that goes dark because somebody left would alarm people.
- Deleting the project deletes it. **Restoring a backup withdraws it**, as it may have been withdrawn since. After a restore with the tools of PostgreSQL somebody has to look, as with displays.

**The activity log keeps** who published, withdrew or deleted the page, changed a line (before and after) or its title, and wrote, changed or ended a notice, with its text. It keeps no visits,
and Platypus counts none: addresses of visitors are personal data that nobody needs here.

## 5. While Platypus is down

**The page is down too.** Visitors see an error of their browser or of the proxy. An open page tries again within a minute and then shows that error as well, so it does not stay green. A status page on the
machine that has failed cannot say so; nothing we build into the server changes that.

Two things cost nothing, and the guide would have them:

- **A proxy before Platypus** can answer with a file of its own: "The status cannot be read at the moment." Two lines for nginx or Caddy.
- **A copy elsewhere.** The page is one file, so another machine can fetch it every minute and serve it:

  ```sh
  curl -fsS -m 10 https://platypus.example.com/status/7fq2m9xkw4tc -o new.html || cp down.html new.html
  mv new.html index.html
  ```

  If Platypus does not answer, `down.html` takes its place. This also keeps the address of Platypus private. If that machine stops copying, the copy stays as it was, green or not; only its time tells.

Rejected: a copy that the server sends to a bucket. When the server stops, the last copy stays green for ever.

## 6. Load

- **Made when somebody asks**, at most once in 15 s for each page and replica. All who ask meanwhile wait for the same one, as with [displays](wall-display.md#asking-and-the-limit); `displayCache` already does this.
  Without visitors it costs nothing. It reads at most 200 things by their keys, however many hosts there are.
- **Everybody else gets the finished bytes**, about 1.5 kB compressed, with `Cache-Control: public, max-age=30`, so a proxy or CDN can take all of it.
- **Keys that do not exist** cost no query: each replica keeps the list of published links, read at most every 15 s.
- **One limit for all visitors together**, 200 answers a second for each replica, then `503`. So they cannot take the server from the agents. No limit for each address: behind a proxy that is not in `--trusted-proxy` all visitors have
  the same one, and the page would fail exactly when many look. Against a flood of connections only a proxy or CDN before the server helps.
- **Replicas** need nothing new. Each makes the page from the database, so two can differ for up to 15 s.
- **If the database does not answer**, a replica sends the page with all lines *not known* and without notices, not the last one. If it does not know the links yet, it answers `503`.
- **Containers every 5 minutes** is the only new work on hosts, and only on those with a chosen container, once the page is published or open in *Settings*. What a collection costs on a host with 100 containers has to be measured before this is built.

## 7. History

**There is no data for it.** Of services and containers only the last collection is stored, and *Changes* leaves out the state of containers. Alerts have a start and an end, but only while
a rule was on, and nothing says when Platypus did not look. Bars of 90 days made from that would invent green days. So the page has none.

## What has to be stored

One additive migration: `status_pages` (project, link, title, time zone, published since), `status_page_lines` (name, order, *all* or *one*, its things), `status_page_notices` (kind, text, start, end, services, author). One server
setting. No state is stored: it follows from the facts.

## Steps, if this is accepted

1. The state of a line from services and containers, and containers every 5 minutes for chosen hosts.
2. The public route with its tests and limits.
3. *Settings → Status page*, notices, the server setting, the guide in both languages.

## Questions for the owner

1. **Is "the program runs" enough for a first version?**
   - **A (recommended): yes**, and the page says so.
   - B: also a check whether an address answers, every minute from a chosen host, with the code of [*Reachability*](reachability.md). Green would mean much more. But that is monitoring: a schedule, a store for results, and soon
     alerts on it. About as much work again. It fits in later as one more thing that a line can rest on.
2. **Who decides that something is public?**
   - **A (recommended): an administrator allows it once for the server, then those who may change a project publish its page.**
   - B: only administrators of the server publish. One thing less to explain, but they also have to write each notice, at night too.
3. **Does a problem appear by itself?**
   - **A (recommended): yes.** A page that waits for a person is green while everybody sleeps.
   - B: only after somebody confirms it. No false alarm in public, but somebody must be awake, and until then the page knows more than it says.
