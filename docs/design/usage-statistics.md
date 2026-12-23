# Usage statistics (#576)

**Status: accepted** (2026-12-23), for a release after v2.0.0. Covers #578 (send), #579 (receive) and #580 (website). Plugin downloads (#577) come later.

**In short:** a server whose administrator agrees sends one small document a week, with a random number that belongs to nothing else. The receiver keeps it for 90 days and makes totals from it. The website shows the totals.

## What is sent

```json
{ "format": 1, "id": "5f0c…(32 characters)", "version": "2.1.0", "system": "linux/amd64", "database": "sqlite",
  "hosts": "11-50", "agent_systems": ["linux/amd64", "windows/amd64"], "oldest_agent": "2.0.0", "features": ["alerts"] }
```

| Field | What it is for |
|---|---|
| `format` | How to read documents of older servers |
| `id` | The random number: count a server once, see how many stay, delete on request |
| `version`, `oldest_agent` | How long old versions need support. Own builds send `other` |
| `system`, `agent_systems` | Which systems to build for and test |
| `database` | Whether SQLite or PostgreSQL gets the work |
| `hosts` | How long a list the pages must handle: 0, 1-10, 11-50, 51-200, 201-1000, more |
| `features` | What to improve: alerts, inspections, recordings, MCP, mesh, several replicas; set up or used in the last 30 days |

Hosts count if they were seen in the last 30 days. There is no free text: every value but the number is from a fixed list or a release number. **Left out:** names, addresses, users, commands, paths, projects and plugins, as well as country, language, errors and exact numbers. `internal/usage/fields.json` lists fields, values and reasons; server, receiver and website all read it, and the server refuses to send anything else.

## Asking, seeing, turning off

- Nothing is sent until an administrator switches it on, also after an upgrade.
- **Asked once:** a card for global administrators, when the first host is connected. It shows the document, says that there is a number and what for, and offers "No thanks" and "Share". There is no third way out, and both buttons look alike. One answer counts for all administrators and for later versions.
- **Asked again** after a yes if what is sent changes: the answer is stored with the `format` of the document that was shown, and nothing goes out before a new yes. A no stays a no. A test fails if fields or values change without a new `format`.
- **Admin → Settings** has the switch, the number, the document as it would be sent now, and the last one sent. The same code makes it for the page and for sending.
- The first document leaves a day after switching on, so a mistake can be undone.
- **Turning off** stops sending at once and offers "delete what was sent": the server asks the receiver by its number, which is in the body of the request: Cloudflare's analytics show addresses of pages next to IP addresses. If that fails, the page says so and keeps the number, so that one can try again. Totals of past weeks stay; they contain no number.
- **A new number** first deletes what was sent under the old one, which nobody could find afterwards.
- `PLATYPUS_USAGE_STATISTICS=false` or `DO_NOT_TRACK=1` turns it off for good, without a card; with several replicas, on each of them. Answers and deletions are in the activity log.

**The number** is 128 random bits, made when sharing is switched on, derived from nothing and used nowhere else. It is in the database:

- **A restored backup** brings back the number of its day, and counts as the same server, which it is. It also brings back the answer: a backup from before "turn off" shares again, so look at the switch after restoring one.
- **A copy that runs beside the original** has the same number. The later document of a week replaces the earlier, so both count as one, and deleting deletes for both. Make a new number on the copy.

## Once a week

One replica sends. It notes the next date before it sends, so a restart causes no second document. It tries once, for 10 seconds, and follows no redirect. Only if the receiver says that there were too many (429) does it try a second time, 1 to 24 hours later: its limits are per minute and per day. Without internet that week is missing: a line in the log and "last attempt failed" in the settings, no alert, and the next try a week later.

## The receiver

A small Cloudflare Worker of its own, in `website/receiver`. [Free plan](https://developers.cloudflare.com/workers/platform/pricing/), read in December 2026:

| Storage | Free | Fit |
|---|---|---|
| **D1** (SQL) | 100,000 rows written a day, 5 GB | **Used**: replaces, deletes and counts by number |
| KV | 1,000 writes a day | Cannot count |
| Analytics Engine | 100,000 points a day | Cannot delete a single server's data |

- **Single documents** are kept for 90 days, by number and week. Comparing a week with the one 8 weeks before needs 63; the rest is time to repair the job that counts. It runs daily, and deletes before it counts.
- **Totals** stay for good: week, field, value, number of servers; also how many are still there after 4 and 8 weeks. A deleted document is gone at once, but Cloudflare can restore the database for 7 more days (30 on the paid plan, which is what the texts for people say), which cannot be switched off.
- **Cost:** none. A document writes 3 rows. At a limit, requests fail; nothing is charged. The 100,000 requests a day of the free plan are for all Workers of the account together, so a flood here stops the others too; static files are not counted.
- **Nonsense:** 4 KB at most, known fields and values only, a limit per minute in each of Cloudflare's locations, and 1,000 documents a day, enough for 7,000 servers. Anyone can still invent documents; the website says so, and a spoilt week can be removed.
- **Few servers, and what that costs:** the limits of 20 servers and 5 per value hide a small number from readers, not from somebody who invents documents. With 20 of their own they get the week published, subtract them, and have the totals of the real servers; if only one real server shares, that is its document. They get no number and no address, and nothing says whose it is. No limit helps, as the receiver cannot tell the two apart; random noise would, but makes small numbers useless.
- **IP addresses:** neither read nor stored. Cloudflare's logs, on by default for new Workers, can hold them for up to 7 days, so ours are switched off. The [analytics](https://developers.cloudflare.com/analytics/graphql-api/limits/) of the domain cannot be: for at least 31 days they show its owner requests with IP address and path, though not what was sent. Cloudflare itself sees every connection, as any host does.

**The address** follows from that of the website, `Address` in `internal/website`, which the plugin directory (#552) needs too. It is empty until there is a domain, and then there is no card and no switch, and nothing is sent. The receiver answers on a path of the same domain.

## The website

One page in both languages: the share of each value in the last full week, its course over time, how many servers stay, and the list of fields. It says how many servers a number is from and that only those who agreed are counted. The build fetches the totals, like the download figures. Below 20 servers it says "not enough servers yet"; values from fewer than 5 appear as "other".

**Privacy law**, without legal advice: the document names nobody, but its number links the weeks of one server, so it is not clearly [anonymous](https://gdpr-info.eu/recitals/no-26/). We treat it as personal data: ask first, keep it for a stated time, delete it on request, and store no IP address, which can be personal data too. The website names who runs the receiver and that Cloudflare carries the connection and holds the data.

## Steps

1. The list of fields, and the document in the settings. Nothing can be sent yet.
2. The Worker, tested locally; the owner publishes it.
3. The switch, the card, the weekly sending, a test that new and upgraded servers send nothing, and the security review.
4. The website page, and a line in the hardening guide.

Different from the issues: agent systems and the oldest agent instead of numbers per agent version; no plugins yet.

**Looked at:** [Home Assistant](https://www.home-assistant.io/integrations/analytics/) also asks first, has a random number and receives on Cloudflare, but sends daily. [Go](https://go.dev/doc/telemetry) asks first and sends weekly, but only to Google, for Go's own tools. [SHM](https://github.com/kolapsis/shm) is made for this, but needs a server with PostgreSQL. PostHog and Umami record what visitors do, far more than nine fields. We take the ideas; our own part is three small tables.

## Before the first release

For the owner:

1. **A private contact address** for the website: issues are public, and whoever has lost their server cannot ask for deletion otherwise.
2. **An account of its own at Cloudflare, or a rate-limiting rule** for `/api/usage` in front of the Worker, so that a flood does not stop the other Workers.
3. **Where the data is:** `--jurisdiction eu` keeps the database in the EU. It can only be chosen when the database is created.
4. **Privacy law**, to be checked by somebody who knows it: who is responsible, by name and address; the legal basis (consent); the right to complain to an authority; Cloudflare as a US company, and the contract with it. The website says none of this yet.

Known and left as it is, in the code:

- **A document that arrives during a deletion** is deleted by a second request. If that one fails, the document stays for up to 90 days, under a number that the server has forgotten.
- **When `format` first changes**, the receiver has to accept the old and the new documents for a while. Today it accepts one format only, and would refuse those of older servers.

## Decisions

1. A random number per server (owner): it shows who stays and makes deleting possible.
2. The six features, used or not used (owner).
3. The question comes after the first host is connected.
4. Numbers from 20 servers on.
5. A domain of our own.

## Changelog entry

To move to `CHANGELOG.md`, under *Unreleased*, *Added*, when this is merged, and then to delete here:

> - (server) **Usage statistics, only if an administrator agrees.** Once the first host is connected, the web UI asks once. After a yes the server sends one small document a week: versions, systems, the database, a range for the number of hosts, six features used or not, and a random number. *Admin → Settings → Usage statistics* shows the document, switches it off and deletes what was sent. After an upgrade, too, nothing is sent without a yes, and if what is sent changes, it asks again. `PLATYPUS_USAGE_STATISTICS=false` or `DO_NOT_TRACK=1` stops the question. [What is sent and why](https://platypus.execve.workers.dev/usage-statistics/).
