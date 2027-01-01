# Usage statistics that people choose to share (#576)

**Status: a proposal. Nothing is built, and nothing exists at Cloudflare.** Covers #578 (send), #579 (receive) and #580 (website).

**In short.** The first setup asks once whether the server may send a short message a week. Nothing is ticked, and no answer means no. The message has seven facts about the
server and no number that tells servers apart. A small Cloudflare Worker adds it to totals and does not keep it, so there is nothing to delete later. The website
shows the totals once 20 servers share.

**There was a design before this one**, accepted on 2026-12-23, with code on the branch `claude/576-review` that was never merged. This one replaces it. It differs in four points:
the question is in the first setup, not after the first host; no random number; no single messages kept; fewer fields. Parts of that code can be carried over by hand,
since the branch is far behind.

## What a person sees

The pictures are of a mock with invented data, made from the parts of the web UI and the website.

| Page | English | Chinese |
|---|---|---|
| The question, second step of the first setup | [wide](usage-statistics/1-question-en-1440.webp), [narrow](usage-statistics/1-question-en-390.webp) | [wide](usage-statistics/1-question-zh-1440.webp), [narrow](usage-statistics/1-question-zh-390.webp) |
| The same with the message open | [wide](usage-statistics/2-message-en-1440.webp), [narrow](usage-statistics/2-message-en-390.webp) | [wide](usage-statistics/2-message-zh-1440.webp), [narrow](usage-statistics/2-message-zh-390.webp) |
| Admin → Server settings, off | [wide](usage-statistics/3-settings-off-en-1440.webp), [narrow](usage-statistics/3-settings-off-en-390.webp) | [wide](usage-statistics/3-settings-off-zh-1440.webp), [narrow](usage-statistics/3-settings-off-zh-390.webp) |
| The same, on, with the last message sent | [wide](usage-statistics/4-settings-on-en-1440.webp), [narrow](usage-statistics/4-settings-on-en-390.webp) | [wide](usage-statistics/4-settings-on-zh-1440.webp), [narrow](usage-statistics/4-settings-on-zh-390.webp) |
| The one hint for servers that exist, in Admin → Server status | [wide](usage-statistics/5-hint-en-1440.webp), [narrow](usage-statistics/5-hint-en-390.webp) | [wide](usage-statistics/5-hint-zh-1440.webp), [narrow](usage-statistics/5-hint-zh-390.webp) |
| The public page with few servers | [wide](usage-statistics/6-website-few-en-1440.webp), [narrow](usage-statistics/6-website-few-en-390.webp) | [wide](usage-statistics/6-website-few-zh-1440.webp), [narrow](usage-statistics/6-website-few-zh-390.webp) |
| The public page later, from 20 servers on | [wide](usage-statistics/7-website-later-en-1440.webp), [narrow](usage-statistics/7-website-later-en-390.webp) | [wide](usage-statistics/7-website-later-zh-1440.webp), [narrow](usage-statistics/7-website-later-zh-390.webp) |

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
| Plugins and how often they are installed, number of other plugins | Downloads of the directory can be counted without any message (#577). The set of plugins is a fingerprint |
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
| A day | 5,000 messages, enough for 35,000 servers. This keeps the database below its free limit |
| Publishing | From 20 servers a week. A value that fewer than 5 have goes into `other`; if that is still below 5, the next smallest joins it. Of fields with several values, rare ones are left out |
| Rounding | Shares to 5%, the number of servers down to tens, so that two weeks cannot be compared to find the one that joined |

**What no limit helps against:** anyone can send invented messages. The page says so. A spoilt week can only be removed as a whole. Somebody who invents 20 servers can get a week published
and guess at the few real ones in it; they learn a pattern, not whose it is.

**What Cloudflare keeps:** its logs are [on by default for new Workers](https://developers.cloudflare.com/workers/observability/logs/workers-logs/) and last up to 7 days, so ours are switched off. The figures about connections
cannot be switched off. The database can be [taken back](https://developers.cloudflare.com/d1/reference/time-travel/) 7 days, 30 on the paid plan.

**What it costs**, from the prices of [Workers](https://developers.cloudflare.com/workers/platform/pricing/) and [D1](https://developers.cloudflare.com/d1/platform/pricing/), read on 2027-01-01. A message writes at most 18 rows:

| | Free plan, a day | 100 servers | 10,000 servers |
|---|---|---|---|
| Requests | 100,000 | 15 | 1,430 |
| Rows written | 100,000 | 270 | 26,000 |
| Storage | 500 MB a database | below 1 MB | below 1 MB: it grows with weeks, not servers |
| **Price** | | **0** | **0** |

Beyond a free limit, requests fail and nothing is charged. The 100,000 requests are for [all Workers of the account](https://developers.cloudflare.com/workers/platform/limits/), and the website is one of them: **a flood could
stop its pages until midnight UTC.** Against that, the free plan has [one rule](https://developers.cloudflare.com/waf/rate-limiting-rules/) that limits an address before the Worker runs. If it ever happens, the paid plan
is $5 a month with 10 million requests.

**Address:** a name of its own, `platypus-usage.overflow.host` is the proposal. A firewall can then block it without the website. Released servers keep it for years.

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

**The privacy notice has to say** who is responsible, what is sent and why, that Cloudflare carries and stores it, how long, and how to stop. The draft is the public page.

**For the owner or a lawyer. This document does not guess:**

1. The name and address of who is responsible.
2. Whether the message together with the IP address is personal data, and on what legal basis it is received. Asking first is what we do in any case.
3. Which laws apply besides that of the EU, such as that of China, as many users read Chinese and the receiver is outside China.
4. The contract with Cloudflare about processing data.
5. Whether an administrator may agree for a company.

Not known either: whether the address can be reached from everywhere in China. If not, servers there are missing in the numbers.

## Steps

1. The list of fields, the message and the page on the website.
2. The receiver, tested without Cloudflare. The owner publishes it.
3. The question, the switch, the hint and the sending; the security review; then the release that has the address.

State is in `server_state`, so no migration is needed. New are one setup step, one card, one notice, one package and one Worker.

## Questions for the owner

| | Proposal | What the other answer costs |
|---|---|---|
| 1 | **No random number, no single messages.** On 2026-12-23 the decision was for a number | With a number we see who stays and can combine fields. It needs messages kept for 90 days, a way to delete them, a button for a new number and a contact for people who lost their server, and the data is clearly not anonymous |
| 2 | **Do not write "anonymous"**, but what is true | The word reads better. It is open to attack because of the IP address at Cloudflare, and a lawyer should agree first |
| 3 | **Existing servers get one notice** in *Server status* | None: fewer servers, and only new ones. In the status bar: more answers, but it nags, and the first load needs room |
| 4 | **The public page starts at 20 servers**, and 5 for a value | Lower: numbers sooner, but single servers can be guessed |
| 5 | **The receiver is in the Cloudflare account of the website**, at `platypus-usage.overflow.host`, with the one rule against floods | An account of its own protects the website fully, but needs another domain or an address at `workers.dev` |
| 6 | **The database is kept in the EU** (`--jurisdiction eu`). It can only be chosen when it is made | Without it Cloudflare chooses the place, and it cannot be moved later |
| 7 | **No release before the privacy notice has a name, and a lawyer has looked at section 7** | Faster, at the owner's own risk |
