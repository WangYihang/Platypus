# Texts of the web UI

The web UI is in English and Chinese. No text for the user is written in the
code: it is in `desktop/frontend/src/i18n/locales`, one JSON file per area
and language, and the code names its key.

```tsx
import { useT } from "@/i18n";

const t = useT();
<Button>{t("hosts:tags.add")}</Button>
<p>{t("hosts:selected", { count })}</p>
```

`useT` is for components, which then follow a change of the language.
Functions outside of components import `t` from `@/i18n`. Never call `t`
where a module is loaded, such as in a constant table: the texts are not
there yet, and the language may change. Keep the key in the table, with the
type `TextKey`, or make the table in a function.

## Keys

- A namespace, which is a file, is an area of the UI: `hosts`, `alerts`,
  `settings`. `common` has what every page uses: *Save*, *Cancel*, the states
  of a host, the times, the shared components. Look there first.
- A key says where a text is and what it is for, not what it says:
  `alerts:rule.delete.title`. Two or three levels are enough.
- Always write the whole key, with its namespace. If its end is a value,
  the value is the last part: `` t(`alerts:state.${state}`) ``.
- A new namespace gets both files and a line in `src/i18n/keys.ts`.
- A page gets its texts with its code. In `routes.tsx` the namespaces are
  beside the import, `page(() => import("./pages/X"), "hosts")`; elsewhere it
  is `withTexts(() => import("./X"), "hosts")`. A test says which ones.

## Sentences

- One sentence is one text. Never put it together from pieces, and never add
  "s", "ed" or "the" in the code: the order of the words differs. Values go
  in as `{{name}}`; for two cases that differ in more than a value, write two
  texts.
- Elements inside of a sentence are tags in the text, filled in by
  `<Trans k="hosts:none" parts={{ to: <Link to="…" /> }} />` from
  `@/i18n/Trans`: `Nothing here. <to>Enroll a host</to>.` The names `link`,
  `source` and others that HTML never closes leave the element empty.
- What depends on a number has `count` and two forms in English,
  `hosts_one` and `hosts_other`. Chinese has only `hosts_other`. The code
  names `hosts`. For large numbers pass the written number as well:
  `t("hosts:found", { count, n: count.toLocaleString(locale("en-US")) })`.
- A component that is given a noun and builds sentences around it does not
  work in both languages. Give it the sentences. The exceptions are the
  shared tables and `StateView`: a table takes one of the nouns in
  `common.json`, `noun="SSH key"`, and `lib/nouns` counts them,
  `counted(t, "host", n)`; `what` of `StateView` is a text that also reads
  well in 正在加载主机…, 无法加载主机 and 你无权查看主机.

## Numbers, dates and lists

- `lib/time` has relative times, durations and times by the clock, `lib/format`
  sizes, `lib/listWords` "a, b and c". They follow the language.
- Anything else goes through `Intl` or `toLocaleString` with `locale()`, or
  `locale("en-GB")` if the English text has a fixed form.

## What the server and plugins send

The server, the agent and plugins answer in English, and the UI has words for
the values it knows: `word("security:severity", finding.severity)` looks up a
code, state, category or id, and shows the value itself, or the text of the
server given as the third argument, if there are none. Whole sentences of the
server, such as the descriptions of the permissions, go through
`translated(group, id, sent)`: English always shows what was sent. Never
compare or translate by the English text.

Every action of the activity log that the timeline of a host can show has words
in the group `kind` of `activities.json`, in both languages.
`TestActivitiesOfAHostHaveWords` (`internal/operations`) names those without.

Security findings have their Chinese in `findings.json`, by their id; there is
no such file in English. `lib/findingText` reads it, and keeps the text of the
server for an id it does not know. In an id `*` stands for a part that differs:
`kernel.mitigations.*` is for each vulnerability, `*.jwt` is the title of that
kind of secret wherever it was found. After a change of a rule in Go or of a
finding in the plugins `sys-security`, `sys-security-windows` and
`sys-config-audit`:

1. `go test ./scripts/finding_texts` names the texts that changed. Correct
   their Chinese, with the same commands, paths, values and conditions: a wrong
   remedy does harm.
2. `go test ./scripts/finding_texts -update` keeps the English it was written
   from, in `scripts/finding_texts/english.json`.

Alerts and the reasons of inspections are sentences of the server. It makes
them with `sentence.Of(code, format, name, value, ...)` (`internal/sentence`),
which keeps the code and the values beside the English, and `lib/sentence`
makes the Chinese from the group `sentence` of the same file. A code has one
format; for another sentence take another code. The group `warning` has the
warnings of the collectors whose code always comes with the same words; others
are shown as they are sent. The same test covers both groups.

The server makes the PDF and the HTML of a [host report](../host-report.md) in
the reader's language itself. The texts of its own are in
`internal/hostreport/texts/zh-CN.json`, by the English that the code has. The
sections, findings and words are those of the web UI, copied to
`internal/translate/web-ui.zh-CN.json` by `go test ./scripts/finding_texts -update`; that test fails while the copy is
old.

The messages of alert channels take their sentences from the same copy. Words of
their own are in `internal/alerts/words.go`, and those of the server's Feishu bot
in `internal/notify/words.go`, each with its English and Chinese side by side:
`translate.Both("Open host", "查看主机")`. The details of
problems, which `internal/hostfacts` writes and the database keeps in English, have
their forms in `details.json` beside `findings.json`, for the web UI (`lib/detailText`)
and, copied by `go test ./scripts/finding_texts -update`, for the server. The tests of the
collectors name those that are missing. `%_` in a form stands for technical text that the Chinese leaves out. A form needs an example in
`internal/translate/testdata/details.json`, with which both are tested. The group
`changes` has the titles of changes on a host, which `internal/changes` writes; their
examples are in `changes.json` there. After adding a kind of alert or an event:

1. Give it an example in `internal/alerts/words_test.go`; the test names the kinds
   and events that have none, and the lines without Chinese.
2. `go test ./internal/alerts -run WordsInBothLanguages -update` writes all messages
   in both languages to `internal/alerts/testdata/messages.txt`. Read them there.

## What stays as it is

Names of products and programs, commands and their output, code, paths,
settings keys, permissions (`hosts:exec`), identifiers, and what users wrote.
Names of products that are found as text are in `src/i18n/names.json`. For the
few other cases a comment on the line or above it says why:
`// i18n-ignore: a shell command`.

## Checks

- `tsc` fails on a key that does not exist.
- `src/i18n/texts.test.ts`: both languages have the same keys, values, tags and
  plural forms, every key is used, and every page loads its namespaces.
- `scripts/finding_texts` fails if the English of a finding or a sentence of the
  server changed and its Chinese did not follow, or has other values.
- `src/i18n/visibleText.test.ts` fails on text written in the code.
- All other tests run in English and fail on a key or value that is missing.

Not tested: the language that the web view of the desktop app reports on
macOS, where it may depend on what `Info.plist` declares. The language can
also be chosen on the login page.

## Chinese

The UI, the messages, the reports and the guides have one style, the same as
the website: written, precise, neutral product language. The rules, with
examples of before and after, are in [中文文案规范](../design/chinese-style.md)
(in Chinese). Read the English for what it means and write that; do not follow
its sentences.

- Short and plain, but not as one speaks: 无法连接, not 连不上; 例如, not 比如;
  重试, not 再试. No advertising, no exclamation marks, nothing bureaucratic.
- Programs do not know, see or tell: 无法确定, 读取, 提示.
- 你, never 您, and left out where the sentence is clear without it. 请 where
  the reader is asked to do something, not before every sentence.
- 中, not 里: `项目中的主机`.
- Titles, columns and options are not questions: 处理方法, not 怎么办.
- Buttons are verbs: 保存, 删除, 批准. A title of a dialog names the action:
  删除主机.
- A space between Chinese and Latin letters or numbers, none next to
  punctuation: `在 3 台主机上执行`. Punctuation in sentences is Chinese（，。：？）;
  "…" stays one character. No full stop after labels, buttons and titles.
- A relative time may start with a number or not (`3 天前`, `几秒前`), and so may
  `今天 12:18`. Put it after "：", "，" or "（", where neither has a space:
  `创建时间：{{time}}`, not `创建于 {{time}}`.
- Counters: 台主机, 个插件, 条告警, 次登录, 个文件, 项.

| English | Chinese | Note |
|---|---|---|
| host | 主机 | |
| server | 服务端 | Platypus itself; 服务器 for any other machine |
| agent | agent | in lower case; AI agent: AI 客户端 |
| plugin | 插件 | |
| project | 项目 | |
| enroll, enrollment | 注册 | *Enroll agent*: 添加主机 where it is about the host; enrollment token: 注册令牌 |
| approve, reject, pending | 批准, 拒绝, 待批准 | |
| token | 令牌 | |
| user, member, role, permission | 用户, 成员, 角色, 权限 | |
| account | 账号 | 账户 only in 用户账户控制 and Azure 存储账户 |
| second factor | 第二步验证 | |
| activity log | 活动日志 | one entry: 活动 |
| run a command | 执行命令 | 运行 in instructions: 在主机上运行以下命令 |
| web UI | 网页界面 | |
| edition | 版本类型 | or its name, 开源版; never 发行版, which is a Linux distribution |
| Admin, Operator, Viewer | Admin, Operator, Viewer | with 管理员, 操作员, 只读 as a gloss where it helps |
| session | 会话 | of a user's login: 登录 |
| terminal, recording | 终端, 录像 | the saved file; the action and the function: 录制 |
| port forwarding, tunnel | 端口转发, 隧道 | the function; one connection |
| file transfer, upload, download | 文件传输, 上传, 下载 | |
| alert, rule, channel | 告警, 规则, 渠道 | |
| open, acknowledged, resolved | 未确认, 已确认, 已结束 | of an alert; a host that is back: 恢复在线 |
| inventory | 主机资产 | |
| task | 任务 | |
| tag, note | 标签, 备注 | |
| finding | 安全问题 | |
| scan, check | 扫描, 检查项 | |
| severity: critical, high, medium, low, info | 严重, 高, 中, 低, 提示 | in a sentence: 3 个高危 |
| secret (of any kind), passphrase | 机密信息, 密码短语 | |
| mitigation | 缓解措施 | |
| evidence, remediation | 证据, 处理方法 | |
| inspection, run | 巡检, 运行 | |
| collect, collection | 采集 | |
| redacted | 脱敏 | |
| retention | 保留时间 | |
| overview, activity, event | 概览, 活动, 事件 | |
| topology, map | 拓扑, 地图 | |
| service, process, container | 服务, 进程, 容器 | |
| package | 软件包 | |
| port, listening | 端口, 监听 | |
| scope (of a token) | 权限范围 | |
| recipient (of an alert) | 接收方 | |
| revoke, archive, restore | 吊销, 归档, 恢复 | |
| exit code | 退出码 | |
| command history | 命令历史 | |
| compare | 对比 | |
| login (record) | 登录记录 | |
| online, offline, last seen | 在线, 离线, 最后在线 | |
| upgrade | 升级 | |
| settings, preferences | 设置, 偏好设置 | |
| marketplace, publisher | 插件市场, 发布者 | |
| expires | 过期时间 | |
| report | 报告 | |
| enable, disable | 启用, 停用 | rules, channels, plugins; functions and settings: 开启, 关闭 |
| too old | 版本过低, 过旧 | programs; data and backups |
| severity, level | 严重程度, 级别 | 级别 only of logs |
| disk is nearly full | 磁盘空间不足, 即将写满 | now; as a forecast |
| scheduled task | 计划任务, 定时运行 | of the host; of scripts |
| uninstall, kill | 卸载, 终止 | a plugin; a process |
| retry, refresh, cancel, close | 重试, 刷新, 取消, 关闭 | |
| capability (of a plugin) | 权限 | as a permission of a user; the Linux ones stay capabilities |
| manifest | 清单 | |
| roll back | 回滚 | |
| channel (of releases) | 发布渠道 | |
| issue (a token) | 签发 | |
| baseline | 基线 | |
| credential files | 凭据文件 | |
| watched file | 受监控的文件 | |
| autostart entry | 自启动项 | |
| neighbours | 网络邻居 | |
| repository | 软件源, 代码仓库 | of packages; of Git |
| flag (on an entry) | 风险标记 | |
| timeline | 时间线 | |
| review | 审核 | |
| snapshot | 快照 | |
| fingerprint | 指纹 | |
