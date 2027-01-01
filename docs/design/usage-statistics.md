# Usage statistics that people choose to share (#576)

**Status: accepted by the owner on 2027-01-01** for #578, #579 and #580, which are built on this branch. The receiver has been at Cloudflare since that day; no build has its address, so no server
asks or sends anything. [Downloads of plugins (#577)](#8-downloads-of-plugins-577) were agreed to on the same day. They are built too, and nobody counts until the owner sets up the key. Covers #578 (send), #579 (receive), #580 (website) and, apart from them, [#577](#8-downloads-of-plugins-577) (downloads of plugins).

**In short.** The first setup asks once whether the server may send a short message a week. Nothing is ticked, and no answer means no. The message has seven facts about the
server and no number that tells servers apart. A small Cloudflare Worker adds it to totals and does not keep it, so there is nothing to delete later. The website
shows the totals once 20 servers share. Downloads of plugins are another matter: Cloudflare counts them already, and we only read the number once a day.

## The decision of 2026-12-23 is replaced

On 2026-12-23 the owner accepted a design with **a random number for each server**. It was built on the branch `claude/576-review`, reviewed, and never merged.
**On 2027-01-01 this design replaced it: no number, no single messages, nothing to delete.** Also, the question is in the first setup and not after the first host.

| Of the earlier code | What is taken, by hand | What goes |
|---|---|---|
| `internal/usage`: list of fields | One file with fields, values and reasons in both languages, embedded; the check of each message against it | `id`, `oldest_agent`, `keep_days`; processors of the hosts; recordings |
| `internal/usage`: answer and state | A yes counts for one `format`; an answer may be there or not | Making, keeping and renewing the number. `admin_settings` as the place: now `server_state` |
| `internal/usage`: sending | The client: one try, 10 seconds, no redirect, `HTTPS_PROXY`, no connection shared. Noted before it is sent | The second try after 429, and the request to delete. The address of the website as the receiver's |
| `internal/storage` | The questions to the database for hosts, alerts, inspections and MCP | Versions of the agents |
| API and web UI | `GET` and `PUT /api/v1/admin/usage-statistics`; the structure of the card | `DELETE`; "delete what was sent"; the question after the first host |
| `website/receiver` | A Worker of its own, published by hand; the check of fields and values; the limit for each minute and each day; the rules for publishing; the cached answer with the totals | The table of documents, the 90 days, the daily clean-up, `DELETE`, how many servers stayed for 4 or 8 weeks |
| Website | The list of fields from the same file, the page in both languages | The paragraphs about the number and deletion |

## What a person sees

The pictures were made before the code, of a mock with invented data. The owner agreed to them. What was built looks like them; only the list of fields has one line for each, and the website has no page of the usage statistics until a release has the address.

| Page | English | Chinese |
|---|---|---|
| The question, second step of the first setup | [wide](usage-statistics/1-question-en-1440.webp), [narrow](usage-statistics/1-question-en-390.webp) | [wide](usage-statistics/1-question-zh-1440.webp), [narrow](usage-statistics/1-question-zh-390.webp) |
| The same with the message open | [wide](usage-statistics/2-message-en-1440.webp), [narrow](usage-statistics/2-message-en-390.webp) | [wide](usage-statistics/2-message-zh-1440.webp), [narrow](usage-statistics/2-message-zh-390.webp) |
| Admin → Server settings, off | [wide](usage-statistics/3-settings-off-en-1440.webp), [narrow](usage-statistics/3-settings-off-en-390.webp) | [wide](usage-statistics/3-settings-off-zh-1440.webp), [narrow](usage-statistics/3-settings-off-zh-390.webp) |
| The same, on, with the last message sent | [wide](usage-statistics/4-settings-on-en-1440.webp), [narrow](usage-statistics/4-settings-on-en-390.webp) | [wide](usage-statistics/4-settings-on-zh-1440.webp), [narrow](usage-statistics/4-settings-on-zh-390.webp) |
| The one hint for servers that exist, in Admin → Server status | [wide](usage-statistics/5-hint-en-1440.webp), [narrow](usage-statistics/5-hint-en-390.webp) | [wide](usage-statistics/5-hint-zh-1440.webp), [narrow](usage-statistics/5-hint-zh-390.webp) |
| The public page with few servers | [wide](usage-statistics/6-website-few-en-1440.webp), [narrow](usage-statistics/6-website-few-en-390.webp) | [wide](usage-statistics/6-website-few-zh-1440.webp), [narrow](usage-statistics/6-website-few-zh-390.webp) |
| The public page later, from 20 servers on | [wide](usage-statistics/7-website-later-en-1440.webp), [narrow](usage-statistics/7-website-later-en-390.webp) | [wide](usage-statistics/7-website-later-zh-1440.webp), [narrow](usage-statistics/7-website-later-zh-390.webp) |
| The page of a plugin below the minimum: as it is today | [wide](usage-statistics/8-plugin-without-en-1440.webp), [narrow](usage-statistics/8-plugin-without-en-390.webp) | [wide](usage-statistics/8-plugin-without-zh-1440.webp), [narrow](usage-statistics/8-plugin-without-zh-390.webp) |
| The same with the number of downloads | [wide](usage-statistics/9-plugin-with-en-1440.webp), [narrow](usage-statistics/9-plugin-with-en-390.webp) | [wide](usage-statistics/9-plugin-with-zh-1440.webp), [narrow](usage-statistics/9-plugin-with-zh-390.webp) |

## 1. What we want to know, and what is sent

```json
{ "format": 1, "version": "2.15.0", "system": "linux/amd64", "database": "sqlite", "hosts": "11-50",
  "host_systems": ["linux", "windows"], "age": "1-6 months", "features": ["alerts", "port_forwarding"] }
```

| Question | Field | Values, and no others |
|---|---|---|
| | `format` | `1`: how the receiver reads the message |
| How long do old versions need fixes? | `version` | a release such as `2.15.0`, else `other` |
| Which systems must the server be tested on? | `system` | `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`, `other` |
| Which database gets the work? | `database` | `sqlite`, `postgres` |
| How long do the lists get? | `hosts` | `0`, `1-10`, `11-50`, `51-200`, `over 200`; seen in the last 30 days |
| Is the agent needed beyond Linux? | `host_systems` | any of `linux`, `macos`, `windows`, `other`, without numbers |
| Do people stay, or only try it? | `age` | `under 1 month`, `1-6 months`, `over 6 months` since the database was made |
| What is used at all? | `features` | any of `alerts`, `inspections`, `remote_desktop`, `port_forwarding`, `mcp`, `relay`, `replicas`; set up, or used in the last 30 days |

There is no free text. One file lists fields, values and reasons; server, receiver and website read it, and the server refuses to send anything else.

**What could each reveal?** Alone, little: `over 200` hosts, a rare system or an old version are the ones that few servers have. Together they can be a pattern that only
one server has, and somebody who knows that server could recognise it. So the ranges are wide, the message is not kept, and the page shows each field for itself, never two together.

| Cut | Why |
|---|---|
| Versions of the agents | The server's version answers most of it. A list of versions is nearly a fingerprint |
| Processors of the hosts | The download counts of a release on GitHub answer part of it |
| Plugins and how often they are installed, number of other plugins | [Downloads](#8-downloads-of-plugins-577) are counted without any message. The set of plugins is a fingerprint |
| Recordings as a feature | On by default, so the answer is nearly always yes |
| Country, language, way of installing, exact numbers, errors | No question needs them |

### Is it anonymous?

**Nearly, and that is not enough to use the word.** The texts say what is true instead: no names, addresses or commands, no number for this server, not kept.

| | What is the case |
|---|---|
| The random number of #578 | It links all weeks of one server. That makes the data pseudonymous, not anonymous. **Left out** |
| The sender's IP address | The receiver neither reads nor stores it. But Cloudflare sees it, and shows the owner of the account figures about connections, with addresses, for [at least 31 days](https://developers.cloudflare.com/analytics/graphql-api/limits/). So the owner could see that an address sent something, not what |
| Small groups | See above. With five servers, whoever reads the totals can guess. Hence the minimum of [section 5](#5-the-receiver) |
| Cloudflare's copies of the database | They can show the totals of any minute of the last 7 days, and so the step that one message made. Only for somebody with the account |

Without the number three things are lost: a server is counted once only because it sends once, not because the receiver checks; we cannot follow how long a server stays, which `age` replaces; and
nobody can ask how two fields go together, such as the size of servers with PostgreSQL.

*Rejected:* a random number that changes each week. It only guards against double sending, which the server can do itself.

## 2. The question in the first setup

**A step of its own, right after *Protect the administrator account*, at the same address.** Protection comes first, as it matters more. Whoever presses *Not now* there gets to this one too.

| | English | Chinese |
|---|---|---|
| Title | Share usage statistics? | 共享使用统计 |
| What | If you agree, this server sends the developers of Platypus a short message once a week: its version, system and database, roughly how many hosts it has and their systems, how long it has been in use, and which of seven features are used. This shows what to improve. | 同意后，此服务端每周向 Platypus 开发者发送一条简短消息，包含版本、系统、数据库、主机数量范围及其系统、使用时长，以及七项功能的使用情况，用于确定改进方向。 |
| What not | The message has no names, addresses or commands, and no number for this server. It is added to totals and not kept. Our provider Cloudflare sees the IP address it comes from, as with every connection. | 消息不含名称、地址、命令，也不含此服务端的编号。消息计入汇总后不保留。与任何网络连接一样，我们使用的 Cloudflare 可以看到来源 IP 地址。 |
| To open | Show the message | 查看消息内容 |
| Later | You can change this at any time in Admin → Server settings. | 可随时在“管理 → 服务端设置”中更改。 |
| Buttons | Do not share / Share | 不共享 / 共享 |

- **Both buttons look the same** and have the same size. Neither has the focus, so Enter answers nothing.
- **The message** is made by the code that sends it, with the values of this server, and says what each field is for.
- **Closing the page means no.** The server notes *no* when the page opens, and only *Share* changes that. So nothing asks again.
- **After a yes the first message goes a day later**, so that a mistake can be undone.
- **A new yes is needed if the message changes.** The yes is stored with its `format`. With another one the server stops sending, and the hint of section 3 appears once. A no stays a no.
- **Size:** the setup is a page that is loaded when needed, so the first load of the web UI (282.8 of 283 kB) does not grow.

*Rejected:* a tick box on the step for the account, because it is overlooked and mixes two subjects; asking after the first host, as in the earlier design, because the owner wants it at the installation.

## 3. Servers that exist already

**One notice at the top of *Admin → Server status*, with the same words and buttons**, for whoever has `admin:settings`. That is where administrators look after an upgrade. The first answer of anybody
removes it for all, for ever. Until then it stays on that page and appears nowhere else: no dot, nothing in the status bar, no message to a channel. Without an answer nothing is sent.

It also covers servers set up by a script (`--bootstrap-admin-password`), where nobody saw the question. The changelog names it.

*Rejected:* the status bar, as it is on every page, which is nagging, and is part of the first load; no hint at all, as then only new servers are ever counted.

## 4. Turning it off, and sending

- **The switch** is in *Admin → Server settings*, with the message as it would be sent now, or the last one sent. It needs `admin:settings` and applies at once.
- **Deletion:** there is nothing to delete, as no single message is kept and none could be found. What was counted stays in the totals. The switch and the website say so.
- **For good:** `--usage-statistics=off`, `PLATYPUS_USAGE_STATISTICS=off`, or `DO_NOT_TRACK` with any value but `0`, `false` or nothing. Then there is no question and no hint, and the switch
  is grey and says why. Another value than `off` is refused at the start: **only a person in the web UI can say yes**, not a configuration that somebody copied. With several replicas set it on each.
  An earlier yes is kept: once the switch is gone, the server sends again. The settings say so for as long as it is set.
- **Activity log:** who turned it on or off, and when. Not each message, and not a no in the setup, which changed nothing.
- **Several replicas:** only the leader sends. It notes the calendar week (UTC) in the database *before* it sends, and sends nothing in a week that is noted. So a restart or another leader never sends twice.
- **When:** at a random time of the week that is chosen with the yes, so that not all servers send at once.
- **Without internet:** one try of 10 seconds a week, no second one, no queue. The settings say "The last attempt did not arrive", the log has one line at level info. No alert, no notice, no row in *Server status*.
- **A restored backup** brings back the answer of its day. The guide to backups says so.
- **Agents never send anything**, nor do the command line, the desktop app and the demo.

## 5. The receiver

A Worker of its own with a D1 database, in `website/receiver`. It is published by hand, not with the website.

**It adds and forgets.** A message raises the totals of its week (week, field, value, number), in one transaction. The message is never written down.

| Check | Limit |
|---|---|
| Size | 2 KB |
| Form | `POST` with exactly the fields and values of the list. Anything else gets 400 |
| A minute | 60 messages in each place of Cloudflare, with its [rate limit for Workers](https://developers.cloudflare.com/workers/runtime-apis/bindings/rate-limit/). It is approximate, and needs no address |
| A day | 5,000 messages, enough for 35,000 servers. This limits what a flood can write |
| Publishing | From 20 servers a week. A value that fewer than 5 have goes into `other`; if that is still below 5, the next smallest joins it. Of fields with several values, rare ones are left out |
| Rounding | Shares to 5%, the number of servers down to tens, so that two weeks cannot be compared to find the one that joined |

**What no limit helps against:** anyone can send invented messages. The page says so. A spoilt week can only be removed as a whole. Somebody who invents 20 servers can get a week published
and guess at the few real ones in it; they learn a pattern, not whose it is.

**What Cloudflare keeps:** its logs are [on by default for new Workers](https://developers.cloudflare.com/workers/observability/logs/workers-logs/) and last up to 7 days, so ours are switched off. The figures about connections
cannot be switched off. The database can be [taken back](https://developers.cloudflare.com/d1/reference/time-travel/) to any minute of the last 30 days, on the paid plan that we have.

**What it costs**, from the prices of [Workers](https://developers.cloudflare.com/workers/platform/pricing/) and [D1](https://developers.cloudflare.com/d1/platform/pricing/), read on 2027-01-01. A message writes at most 18 rows:

| | Included in the paid plan, a month | 100 servers | 10,000 servers |
|---|---|---|---|
| Requests | 10 million | 430 | 43,000 |
| Rows written | 50 million | 7,800 | 780,000 |
| Storage | 5 GB | below 1 MB | below 1 MB: it grows with weeks, not servers |
| **Price beyond the plan** | | **0** | **0** |

The account is on the **paid plan** of Workers, which is $5 a month whether the receiver exists or not. So a flood at the receiver stops neither the website nor the download of plugins. Instead it **costs money**: $0.30 for each million requests beyond
the 10 million that are included, for [all Workers of the account](https://developers.cloudflare.com/workers/platform/pricing/) together. Rows are limited by the 5,000 messages a day. Against a flood, the free plan of the domain has [one rule](https://developers.cloudflare.com/waf/rate-limiting-rules/) that limits an address before the Worker runs, and the
receiver has it. It slows a steady stream; 60 requests sent at the same moment passed in a test. A flood from many addresses passes it too. Cloudflare also offers a [spending limit](https://developers.cloudflare.com/workers/platform/spend-management/), which is not set by us: when it is reached, it can stop all Workers of the account.

**Address:** a name of its own, `platypus-usage.overflow.host`. A firewall can then block it without the website. Released servers keep it for years.

*Rejected:* KV, which cannot count; Analytics Engine, which keeps single points; a service such as PostHog, which collects far more.

## 6. Where the numbers are seen

| | First version | Can wait |
|---|---|---|
| Owner | `pnpm usage` in `website/receiver` prints the totals of the last weeks, also below 20 servers | a page with a sign-in |
| Everybody | One page in both languages: the fields, what is kept, how to turn it off, who is responsible. Above it the shares of the last full week, or "Fewer than 20 servers shared statistics last week" | the course over time, a picture for the README |

The page has to be there from the first day, as it is also the privacy notice. The website reads the totals in its daily build. Each number says that it counts only those who agreed.

With few servers **the owner learns little in the first months**. Most of it will come from new servers, and the page will say "fewer than 20" for a while.

## 7. Security and law

- **No way in.** The server opens the connection, to one address. It reads the status of the answer and nothing else: no text, no redirect, no version to install. It never shows what the receiver said.
- **TLS** is checked with the usual roots of the system; there is no setting to skip it. `HTTPS_PROXY` is used.
- **The address is not in the source.** The release build sets it, as it does the key for signatures, and only in this repository. A fork, a distribution or an own build has none:
  then there is no question, no hint and no switch, and nothing is sent. A fork that wants statistics sets its own.
- **Tests:** a new and an upgraded server open no connection; nothing is sent after a no, after closing the page, or with `DO_NOT_TRACK`; names and addresses that look real never get into a message; a field
  without an entry in the list fails.
- A security review comes before the release, as #576 asks.

**The privacy notice has to say** who is responsible, what is sent and why, that Cloudflare carries and stores it, how long, and how to stop. The draft is the public page, in `website/src/i18n/usage.*.yaml`. The website builds it only once `USAGE_ADDRESS` in `scripts/release.sh` is set, and a test refuses gaps from then on.

**For the owner or a lawyer. This document does not guess:**

1. Whether a postal address and a country have to be published. The notice names WangYihang and privacy@overflow.host, and nothing more; the owner has to set up that mailbox before the page is public.
2. Whether the message together with the IP address is personal data, and on what legal basis it is received. Asking first is what we do in any case.
3. Which laws apply besides that of the EU, such as that of China, as many users read Chinese and the receiver is outside China.
4. What rights people have by those laws, and the authority to complain to.
5. The contract with Cloudflare about processing data, and where it is processed.
6. Whether an administrator may agree for a company.
7. The date of the notice, when all this is filled in.

Not known either: whether the address can be reached from everywhere in China. If not, servers there are missing in the numbers.

## 8. Downloads of plugins (#577)

**Apart from everything above.** Nobody is asked, because no server sends anything for it: a server that installs a plugin fetches it from the website anyway. The list of plugins says so in a section of its own, at `/plugins/#downloads`, as soon as somebody counts: the page of the usage statistics may come much later.

**Cloudflare counts already, so we only read.** Its [analytics](https://developers.cloudflare.com/analytics/graphql-api/limits/) have the number of requests for each file, for at least 31 days, on the free plan too. Once a day a job reads yesterday's
numbers and keeps plugin, version, day and number for good. The download itself does not change at all, so a fault of the counter can neither stop nor slow it. If the job fails, it catches up within the 31 days.

A look at the figures of `overflow.host` on 2027-01-01, by file and program, without addresses:

| Since the first request on 28 December | |
|---|---|
| Requests for the code of the two plugins | 69 |
| of these from the builds of our own website (`platypus-website`) | 69 |
| from servers | **0** |

So **the number would be 0 today**, and a counter that does not leave out our builds would show about 35 for each plugin.

| | Read Cloudflare's figures: **agreed** | A Worker in front of the files, as #577 says |
|---|---|---|
| Download | as today | each goes through the Worker first |
| If the counter fails | the number is late | can be caught in the code |
| A flood | the files are [free and without a limit](https://developers.cloudflare.com/workers/static-assets/billing-and-limitations/) | each request for a file is one of the Worker, and costs money beyond 10 million a month |
| Delay | none | some, not measured |
| Cost | 0, one question a day | 0 at today's numbers, one request for each download |
| To look after | a job once a day | code in the way of every download |
| Exact | yes at today's numbers. With many requests Cloudflare [estimates from a sample](https://developers.cloudflare.com/analytics/graphql-api/sampling/); a question for 30 days at once was sampled already, for single days not. The job notes when it was | always |

An earlier version said that a flood could stop the installation of plugins with a Worker in front. That is so on the free plan only, and the account is on the paid one. Reading the figures stays the simpler way: nothing is in the way of a download.

**What one download is:** one `GET` of the `.wasm` file, answered with 200. The manifest and the signature are not counted. Counted are only requests whose program calls itself `Go-http-client`, as our servers do.
That leaves out the builds of the website, which call themselves `platypus-website`, browsers and most robots. The name of the program is used in the question and not kept. It can be faked, and repeated downloads cannot be told from each other without looking at addresses, which we do not.

**If a build or a test of ours fetches a package with Go's client**, it is counted as a server, and nothing tells the two apart afterwards: not the day, not the number. With two plugins and a build a day that would be 30 invented downloads
a month for each, and it would pass the minimum of 20 by itself. So whatever of ours fetches from the website gives a name of its own, and tests use a local address, as they do today. If it happens, the days in question have to be deleted by hand
from `downloads`; they leave a gap, as the rest cannot be told. The other way round, if the server ever gives itself a name, the count falls to 0; a test of the website fails then, so that `downloads.ts` is changed with it. Other programs
written in Go, such as a mirror, are counted too.

**Why "downloads" and never "installations":** a server keeps a version and can install it on many hosts. It also fetches it when somebody only opens the installation to read the permissions. A new version counts again. A copy of the directory in
a company's network counts once or not at all.

**Not one Worker and not one database with the receiver.** The receiver takes messages from anybody. The job has a key that can read the analytics, which include visitors' addresses. A hole in the one must not
lead to the other, and two subjects that we promise to keep apart should be apart. The job goes into the Worker of the website, whose daily run starts the build already: first count, then build, and build also if counting fails.
It needs a small D1 database, and a key that may only read the analytics of this domain; [website.md](website.md) has the steps. The build reads the totals at `/plugins/downloads.json`, or takes the last copy in the repository. That address has only the plugins with 20 or more.

**The answer there is kept for an hour**, so that a flood does not read the database each time; each request still counts for the Worker. The count drops the copy, but only in the data centre where it ran. Another one can keep a copy from before the count for up to an hour,
and the build may ask just there. At worst the website then shows **the numbers of the day before**, until the next daily build. A fault is not kept.

**The plugin's page** shows the sum of all versions from 20 downloads on, with the day since when. Below that it shows nothing, not even "fewer than 20": a small number says nothing about a plugin and looks like a judgement.
Built-in plugins have no number, as nobody downloads them. The list of plugins is not sorted by it.

*Rejected:* counting in the server, which would be a message nobody agreed to; Analytics Engine, which forgets after three months; GitHub's numbers, as servers do not fetch from there.

**For the owner or a lawyer:** the privacy notice has to name the analytics of Cloudflare for the whole website. They exist today already, without any of this.

## What the owner decided, and what is assumed

Decided on 2027-01-01: no number for a server (1), no word "anonymous" (2), one notice for existing servers (3), the step of its own in the first setup, the switch with the message, the list of fields, the receiver in the Cloudflare account of the website with its database in the EU (5, 6), and how downloads are counted and shown (8, 9).

The owner has not been asked about the rest. The code follows these proposals, and each is in one place:

| | Proposal | Where to change it | What the other answer costs |
|---|---|---|---|
| 4 | **The public page starts at 20 servers**, and 5 for a value | `publish` in `internal/usage/fields.json` | Lower: numbers sooner, but single servers can be guessed |
| | **The owner sees the totals with a command**, `pnpm usage` | `website/receiver` | A page needs a sign-in |
| 7 | **No release before the privacy notice has a name, and a lawyer has looked at section 7** | No build has the address | Faster, at the owner's own risk |

## Steps left for the owner

1. Fill in the gaps of the privacy notice, which is the page on the website.
2. Then give the release build the address. The security review is done. Only then do servers ask.
3. Apart from these: set up the count of downloads, as [website.md](website.md) says.
