# Usage statistics (#576)

A proposal for after v2.0.0; nothing is built. It covers #578 (send), #579 (receive) and #580 (website). Plugin downloads (#577) come later.

**In short:** a server whose administrator agrees sends one small document a week, without any id. The receiver adds it to totals and throws it away. The website shows the totals.

## What is sent

```json
{ "format": 1, "version": "2.1.0", "system": "linux/amd64", "database": "sqlite", "hosts": "11-50",
  "agent_systems": ["linux/amd64", "windows/amd64"], "oldest_agent": "2.0.0", "features": ["alerts", "recordings"] }
```

| Field | What it helps to decide |
|---|---|
| `format` | How to read documents of older servers |
| `version`, `oldest_agent` | How long old versions need support. Own builds send `other` |
| `system`, `agent_systems` | Which systems to build for and test |
| `database` | Whether SQLite or PostgreSQL gets the work |
| `hosts` | How long a list the pages must handle: 0, 1-10, 11-50, 51-200, 201-1000, more |
| `features` | What to improve: alerts, inspections, recordings, MCP, mesh, several replicas; used in the last 30 days |

There is no free text: every value is from a fixed list or a release number. **Left out:** names, addresses, users, commands, paths, projects and plugins, as well as country, language, errors and exact numbers. One file lists the fields, values and reasons; server, receiver and website all read it, and a test fails if anything else is sent.

## Asking, seeing, turning off

- Nothing is sent until an administrator switches it on, also after an upgrade.
- **Asked once:** a card for global administrators, when the first host is connected. It shows the document, "No thanks" and "Share". Closing it means no. One answer counts for all administrators and for all later versions.
- **Admin → Settings** has the switch, the document as it would be sent now, and the last one sent. The same code makes it for the page and for sending.
- The first document leaves a day after switching on, so a mistake can be undone.
- Turning it off stops sending at once. What was sent stays in the totals, because nobody can tell which part came from which server. The card says so beforehand.
- `PLATYPUS_USAGE_STATISTICS=off` or `DO_NOT_TRACK=1` turns it off for good, without a card. Changes of the switch are in the activity log.

## Once a week, without an id

One replica sends. It notes the next date **before** it sends, so a restart or a lost answer causes no second document. That counts a server once a week without identifying it. Only a server restored from a backup may count twice, which does not matter for trends.

It tries once, for 10 seconds. Without internet that week is missing: a line in the log and "last attempt failed" in the settings, no alert, and the next try a week later.

## The receiver

A small Cloudflare Worker of its own, with its code in this repository. [Free plan](https://developers.cloudflare.com/workers/platform/pricing/), read in December 2026:

| Storage | Free | Fit |
|---|---|---|
| **D1** (SQL) | 100,000 rows written a day, 5 GB | **Used**: adds to a total in one step, keeps it for good |
| KV | 1,000 writes a day | Two documents at once could lose a count |
| Analytics Engine | 100,000 points a day | Keeps data for three months only |

- **Stored:** week, field, value, number of servers. Single documents are never stored, so there is no raw data to keep or delete. The price: we cannot ask whether servers with PostgreSQL have more hosts.
- **Cost:** none. A document writes about 20 rows. At a limit, requests fail; nothing is charged.
- **Nonsense:** 4 KB at most, known fields and values only, a limit per minute, and 1,000 documents a day, enough for 7,000 servers. Anyone can still invent documents; the website says so, and a spoilt week can be removed.
- **IP addresses:** neither read nor stored. Cloudflare's logs, on by default for new Workers, can hold them for up to 7 days, so ours are switched off. Cloudflare itself sees every connection, as any host does.

## The website

One page in both languages: the share of each value in the last full week, its course over time, and the list of fields. It says how many servers a number is from and that only those who agreed are counted. The build fetches the totals, like the download figures. Below 20 servers it says "not enough servers yet"; values from fewer than 5 appear as "other".

**Privacy law**, without legal advice: European rules do not cover [anonymous information](https://gdpr-info.eu/recitals/no-26/), which the document is meant to be, but an IP address can be personal data. So we ask first, store no address, and name on the website who runs the receiver and that Cloudflare carries the connection.

## First version

1. The list of fields, and the document in the settings. Nothing can be sent yet.
2. The Worker, tested locally; the owner publishes it.
3. The switch, the card, the weekly sending, a test that new and upgraded servers send nothing, and the security review.
4. The website page, and a line in the hardening guide.

Different from the issues: no random id, so no deletion by id and no documents kept for 90 days; agent systems without numbers; no plugins yet.

**Looked at:** [Home Assistant](https://www.home-assistant.io/integrations/analytics/) also asks first and receives on Cloudflare, but daily and with an id. [Go](https://go.dev/doc/telemetry) asks first and sends weekly, but only to Google, for Go's own tools. [SHM](https://github.com/kolapsis/shm) is made for this, but needs a server with PostgreSQL and gives each installation an id. PostHog and Umami record what visitors do, far more than eight fields. We take the ideas; our own part is one table.

## Decisions for the owner

1. **Should each server have a random number?** Example: a company stops sharing and asks us to delete its data.
   - *No (recommended).* We hold only totals, so there is nothing of theirs to find. We never learn whether servers stay.
   - *Yes.* We can delete it and see who stays, but must store every document for some time, and people must trust us with that.
2. **Do we ask which features are used?** Example: "30 of 100 servers use recordings".
   - *Yes, six features, yes or no (recommended).* Shows where work pays off. Some will find it too curious and decline.
   - *No.* Easier to agree to, but we learn only versions, systems and sizes.
3. **When do people get the question?** Example: someone tries Platypus for the first time.
   - *After the first host is connected (recommended).* They know the product by then, and upgraded servers get the same question. Who never connects a host is never asked.
   - *When creating the first administrator.* All new servers see it, but too early to judge, and upgraded ones need a second place.
4. **From how many servers on do we show numbers?** Example: three servers share, one runs on Windows.
   - *20 (recommended).* No "33% Windows" because of one server. The page may be empty for months.
   - *One.* Something to see at once, but misleading, and people may guess whose server it is.
5. **Which address do servers send to?** Example: a server installed in 2027 still uses its built-in address in 2030.
   - *A domain of our own (recommended).* The receiver can move. About 10 to 15 dollars a year, for as long as old servers send.
   - *The free workers.dev address, like the website.* Nothing to pay, but tied to that account, and reportedly hard to reach from mainland China (not tested), so servers there could be missing.
