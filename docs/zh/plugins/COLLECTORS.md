# 编写分页的采集插件

采集插件的方法要收集的数据，往往一次返回装不下：每个进程的环境变量、每个用户的 shell 历史、一个目录树下的每个文件。
本文介绍主机资产的采集插件使用的写法，以 `sys-env-linux` 和 `sys-command-history-linux`（在 `examples/plugins/system/` 下）为例。
请先读 [AUTHORS.md](AUTHORS.md)；服务端怎样使用这些数据，见[主机资产](../host-inventory.md)。

`examples/plugins/shared/collector` 是 Linux 采集插件共用的库，内容有：抽象为 trait 的文件调用，测试时可以换成假的实现；
`/etc/passwd` 和 `/home` 里的账号；文本清理；带有各种预算的分页；在一组命名来源上移动的 cursor；会保留警告的文件来源；
crontab 的行格式；以及 `/proc/net` 的套接字表和每个套接字所属的进程。使用它的插件有 `sys-ssh-audit-linux`、`sys-cron-linux`、
`sys-autostart-linux`、`sys-containers-linux`、`sys-credential-files-linux`、`sys-net-security-linux`、`sys-pkg-audit-linux`、
`sys-net-linux`、`sys-systemd-linux`、`sys-hardware-linux`、`sys-devtools-linux` 和 `sys-git-repos-linux`。

## 一页不能超过的限制

| 限制 | 数值 | 在哪里 |
|---|---|---|
| agent 连接上的一次 RPC 响应 | 1 MiB，包括插件的 JSON 和外面的 protobuf | `link.FrameMaxBytes` |
| 一次 `host_fs_read` | 默认 4 MiB；更大的文件会失败，错误是 `file_too_large` | agent 的插件加载器 |
| 一次调用 | 清单里的 `resources.max_invocation_ms`，以及调用者的 `timeout_ms` | 清单、调用者 |
| 内存 | 每个实例 `resources.max_memory_mb` | 清单 |

超过 1 MiB 的响应不会被截断：agent 写不出这个帧，流会关闭，调用者得到的是错误，没有数据。所以采集插件从不返回“全部内容”，
而是返回一页，并且事先算好这一页的大小，由调用者再来取下一页。

## 分页的约定

以 `collect_history` 为例，请求和响应是：

```json
{"cursor": "", "max_entries": 500, "max_bytes": 400000}
```

```json
{"entries": [...], "next_cursor": "3:120", "done": false,
 "truncated": false, "files_total": 42, "files_scanned": 4, "errors": []}
```

- **继续的位置。** `collect_history` 使用不需要调用者理解的 cursor（`"<file index>:<entry index>"`）；`collect_env` 使用
  它返回的最后一个 pid（`after_pid` / `next_after_pid`，如果一页在某个进程中间结束，还有 `continuation`，
  见[把一项拆到多页](#把一项拆到多页)）；`collect_env_files` 使用文件列表里的偏移量。没有给出时，从头开始。
- **两个上限，都有允许的范围。** 一个是条目数（`max_entries`、`max_items`），一个是字节预算（`max_bytes`）。
  自带的采集插件默认使用 400 000 字节，调用者给出的值会限制在 16 384 – 700 000 之间，所以不管调用者发来什么，
  都给外层留出了空间，不会超过 1 MiB。
- **`done`**，这样调用者不用根据空的一页来猜。
- **`truncated`**：只要为了装下而截断或跳过了内容，就设置它；被截断的条目自己也有标志（`environment_truncated` 和
  `omitted_variables`，或条目的 `truncated`）。
- **错误也是数据。** 读不了的文件或进程会报告出来（放在有上限的 `errors` 列表里，或条目的 `environment_error` 里），然后跳过，
  不会让整页失败。错误列表也要有上限：历史采集插件最多保留 20 个错误，每个 240 字节。

## 选择 cursor

| 种类 | 例子 | 两页之间数据变化时，是否稳定 |
|---|---|---|
| 键 | `after_pid`：下一页从已返回的最后一个 pid 之后开始 | 是：新增或退出的进程不会影响其他进程的位置。需要能排序的键。 |
| 生成的列表里的位置 | `offset`、`"<file>:<entry>"` | 只有列表不变时才稳定。生成的结果必须是确定的（采集插件用 `BTreeMap` 给路径排序），这样每次调用都得到相同的列表。 |

每一页都是单独的一次插件调用，可能在另一个 wasm 实例上执行（见 AUTHORS.md 里的“同时有几个实例运行你的插件”）。
所以内存里的内容不会留到下一页，每次调用都要根据 cursor 重新生成输入列表。也正因为这样，按文件系统顺序的
`host_fs_listdir_page` cursor 不能放进你自己的 cursor 里，它只在打开目录的那次调用里有效。请使用按名称排序的列表，
或者重新生成需要的内容，两个采集插件里的 `list_entries` 就是这样做的。

## 按字节填满一页

加入一项之前，先计算它序列化后的大小，下一项放不下就停止。`collect_history` 的做法（简化后）是：

```rust
let max_entries = clamp_entries(req.max_entries);
let max_bytes = clamp_bytes(req.max_bytes);
let (mut file_idx, mut entry_offset) = parse_cursor(&req.cursor);
let mut bytes_used = 64; // the response's own fields
while file_idx < candidates.len() {
    let parsed = parse_history(/* file file_idx */);
    while entry_offset < parsed.len() && entries.len() < max_entries {
        let remaining = max_bytes.saturating_sub(bytes_used);
        match fit_entry(&parsed[entry_offset], &candidates[file_idx], entry_offset, remaining) {
            Some((entry, size, trunc)) => {
                truncated |= trunc;
                entries.push(entry);
                bytes_used += size;
                entry_offset += 1;
            }
            // Nothing fits even in an empty page: skip it, or the
            // caller would ask for the same position forever.
            None if entries.is_empty() => { truncated = true; entry_offset += 1; }
            None => break, // full: this entry starts the next page
        }
    }
    if entry_offset < parsed.len() { break; } // page full mid-file
    file_idx += 1;
    entry_offset = 0;
}
```

`fit_entry` 用 `serde_json::to_string(...).len()` 计算条目的大小，截断超过 64 KiB 的命令；如果是一页的第一个条目，
还会把放不下的条目缩短到能放下为止，所以每一页都有进展。

一定要保证每一页都向前推进：空的一页也放不下的条目，必须拆开、缩短或跳过，绝不能留给下一页，否则调用者会一直请求同一个位置。
缩短或跳过的条目要做标记，并在这一页的 `errors` 里说明丢掉了什么，这样结果不完整时，总能看出来。

## 把一项拆到多页

缩短会丢失数据。如果一项的大小有上限，但可能比一页大，就把它拆开。`collect_env` 对进程就是这样做的
（Linux 允许大约 2 MB 的命令行和环境变量，而一页是 400 KB）（#521）：

- 一页里放得下的进程，整个放进去。剩余的空间放不下、但空的一页放得下的，从下一页开始。更大的就拆开：这一页带有进程的基本信息，
  再依次放入命令行和环境变量（按键排序），能放多少放多少。预算用完时，从参数或值的中间截断，
  截断处在字符边界上，并把 JSON 转义算在内（`cut_json_str`）。
- 这一页以 `continuation` 和 `done: false` 结束；`next_after_pid` 就是这个进程的 pid：

  ```json
  {"processes": [..., {"pid": 812, "name": "java", "cmdline": ["java", "-cp", "/opt/a.jar:/op"], ...}],
   "next_after_pid": 812, "done": false,
   "continuation": {"pid": 812, "start_ticks": 1234567, "digest": "9f0c...",
                    "field": "cmdline", "index": 2, "offset": 14}}
  ```

  `field` 是 `cmdline` 或 `environment`；`index` 是第几个参数（或按键排序后的第几个变量）；
  `offset` 是剩余部分从其中（变量则是从它的值里）第几个字节开始。
- 调用者在下一次请求里原样传回 continuation（`{"after_pid": 812, "continuation": {...}, ...}`）。下一页的开头是一个标有
  `"continued": true` 的片段，只有 pid 以及命令行和环境变量的下一部分；然后继续后面的进程，或者再次在同一个进程里结束。
- 调用者把片段接起来：如果 continuation 的 `field` 是 `cmdline`，并且 `offset` 大于 0，片段的第一个参数就接在上一个参数后面，
  其他参数依次追加；已经存在的变量，接在它的值后面（只有被分页截断的那个变量会出现两次），其他变量直接加入。
- 每一页都会重新读取 `/proc`，所以 continuation 带有进程的启动时间（`start_ticks`，来自 `/proc/<pid>/stat`），以及命令行和环境变量的
  FNV-1a `digest`。如果进程已退出、pid 已属于另一个进程、命令行或环境变量变了，或者位置对不上，插件就不再继续这个进程：
  它在 `errors` 里写明原因，然后从这个 pid 之后继续。

服务端（`internal/inventory/collect.go` 里的 `collectEnvProcesses`）在传回 continuation 之前会先检查：它必须属于这一页的最后一个进程，
并且这个进程已被保留；`field` 是已知的，位置是向前的（`pid`、`start_ticks` 和 `digest` 与上一个相同，位置更靠后；或者 pid 更大）；
并且这一页不是 `done`。如果 continuation 没有通过检查，下一页的开头不是预期的片段，或者达到了页数或快照大小的上限，
这个进程就到此为止：保存已经收到的部分，标为不完整（`cmdline_truncated` 和 `environment_truncated`；如果命令行是完整的，只有后者），
并在快照的错误里写明。接下来的请求从这个 pid 之后的进程开始，所以插件绝不会继续服务端已经拒绝的内容。

仍然不能拆分的内容会丢掉，并写明原因：名称本身就超过半页的变量（`omitted_variables`），或者空的一页也放不下基本信息
（可执行文件、工作目录）的进程。

## 调用者的循环

服务端在 `internal/inventory/collect.go` 里调用采集插件。如果由别的程序来调用你的插件，也要用同样的方式限制循环：

- 限制总页数，以及条目或字节的总数；提前停止时，把结果标为截断（采集环境变量时，上限是 128 页、4 096 个进程、2 048 个文件或
  16 MiB；历史记录是 200 页或 50 000 条）。计算页数上限时，要把拆开的条目算进去：128 页够放 4 096 个进程（每页 64 个），
  再加上 16 MiB 的大进程（每段 400 KB）；
- 检查有没有进展：cursor 没有变化就停止（对 `collect_env` 来说，是 `next_after_pid` 和 continuation 都没有前进）；
- 每次调用有超时（`timeout_ms`，这里是 30 秒，与清单的 `max_invocation_ms` 一致），整个采集也有超时（2 分钟）；
- 处理错误：`plugin_not_installed` 和 `plugin_disabled` 表示“这里不能用”，其他的都算失败。

### 手动试一页

`POST /api/v1/projects/{pid}/agents/bulk/plugin_call`（`rpc:invoke`）调用一个方法；`payload` 在请求和响应里都是 base64。
它不能调用系统插件的采集方法，因为它们的结果要按主机资产的策略脱敏（见[权限和角色](../permissions.md#按-id-和方法调用插件)），
所以请用你自己的 `id` 安装要试用的插件：

```sh
req=$(printf '{"cursor":"","max_entries":50,"max_bytes":65536}' | base64 -w0)
curl -s -X POST -H "Authorization: Bearer $PLATYPUS_TOKEN" \
  "$API/agents/bulk/plugin_call" \
  -d '{"agent_ids":["'$AGENT'"],"plugin_id":"com.example.my-history",
       "method":"collect_history","payload":"'$req'","timeout_ms":30000}' |
  jq -r '.results[0].payload' | base64 -d |
  jq '{next_cursor, done, truncated, n: (.entries | length), errors}'
```

把 `next_cursor` 作为 `cursor` 传回，直到 `done` 为 `true`。有 `error` 的行（agent 离线、没有安装插件、超时）没有 payload；
要查看错误，去掉最后两个过滤步骤。

## 权限和 `fs.read` 的范围

声明能包含所需数据的最小路径。环境变量的采集插件请求 `/proc`、`/etc`、`/home` 和 `/root`。历史采集插件请求 `/etc/passwd`、`/home`、`/root`；
对于其他位置的主目录（`/var/lib/postgresql`、`/srv/...`），它为每种标准的历史文件名写一个通配符
（`/**/.bash_history`、`/**/.psql_history` 等）：`*` 只在一级名称之内，`**` 可以跨越多级。所以在那些主目录里，插件只能读取历史文件，
而不是整个 `/var/lib`（#512）。agent 先解析符号链接，再检查允许的范围（见 [SECURITY.md](SECURITY.md#允许的路径怎样匹配fsread)），
所以指向范围之外的路径会被拒绝。读不了的内容要报告出来，不要当作文件不存在：如果某个主目录不允许访问，某个文件解析后在范围之外，
或者文件超过读取上限，历史采集插件会在这一页的 `errors` 里写一条说明（只有文件不存在时才不说明），服务端把它们显示为状态里的 `warnings`。

路径范围属于清单，而不是管理员授予的内容（授予的是 `fs.read` 这样的权限名称），所以新版本扩大了路径，安装后就会生效。
系统插件在服务端升级后，由服务端安装到每个 agent 上，不会重新询问，所以请在更新日志里写明。路径能缩小就缩小：
历史采集插件只读取 `/etc/passwd`，所以不再请求整个 `/etc`。

`host_fs_readlink` 检查的是链接的路径，而不是目标。所以 `sys-env-linux` 能读取 `/proc/<pid>/exe` 和 `/proc/<pid>/cwd`，
而不需要把目标放进允许的范围。两个采集插件都导入了 `host_fs_listdir_page`，所以服务端不会把它们装到没有这个函数的旧 agent 上
（见 [AUTHORS.md](AUTHORS.md#主机函数和旧的-agent)）。

## 文件的所有者

`host_fs_stat` 和 `host_fs_listdir(_page)` 的每个条目都返回 `name`、`is_dir`、`size`、`mtime_unix` 和 `mode`
（权限位，加上 setuid、setgid 和 sticky）。在报告了 `fs_stat_owner` 功能的 unix agent 上，还会返回 lstat(2) 给出的所有者的数字 `uid` 和 `gid`，例如
`{"name":"authorized_keys","is_dir":false,"size":402,"mtime_unix":1766300000,"mode":384,"uid":1000,"gid":1000}`。
Windows 的 agent 和更早构建的 agent 没有这两个字段。`0` 就是 root，所以要检查字段是否存在，而不是值是否为零；
没有时，报告所有者未知。不要只为了读取它就在 `requires_features` 里写 `fs_stat_owner`，否则旧的 agent 会完全用不了这个采集插件。

链接带有 `"is_link": true`，目标在 `link_target` 里，大小和 mode 是链接自己的。#566 之前的 agent 没有这两个字段（链接看起来像文件），
并且在 `mode` 为 0 时会省略它，所以没有 `mode` 时，要当作未知。

## 例子：多种条目和一条命令

`sys-ssh-audit-linux`（#444）是第三个例子。服务端的部分在 `internal/inventory/ssh_audit.go`。

- `collect_ssh_config` 返回一页，最多 400 KB。每个列表分到这一页的一部分，放不下的数量写在 `response_truncated` 警告里。
  实际生效的设置来自 `sshd -T`。如果它失败了（例如 `/run/sshd` 不存在），`effective.source` 就是 `derived`：
  根据配置文件和 sshd_config(5) 里的默认值推算出来，没有算法列表。
- `collect_ssh_keys` 返回几种类型的 `items`，用 `kind` 区分，按账号名称排序。它的 cursor 里有账号名称，所以两页之间增加或删除了账号，
  不会影响其他账号；还有 `authorized_keys` 文件里的字节偏移量，所以不用每一页都从头解析这个文件。
  两页之间发生变化的文件，会有 `file_changed` 警告。单个文件的问题是 `warning` 条目，而不是放在 `errors` 里，所以不会因为那个列表的上限而丢失。
  与账号无关的警告，`user` 为空，排在最前面。`errors` 里只有与整台主机有关的少数几条，每一页都会重复。
  读取了 100 个账号或大约 16 MiB 以后，一页也会结束，所以可能只有很少的条目，甚至没有，而 `done: false`：只要 `next_cursor` 有变化，就继续。
- 请求里的 `skip_user` 让服务端放弃内容太多的账号，继续下一个：如果 cursor 在这个账号里，这一页就从它之后开始。
  如果只有总量上限，排在它后面的账号就都读不到了。
- 用户能控制的文本有长度上限，并去掉控制字符。无法解析的行，只报告行号和原因，绝不报告内容，因为它可能是私钥的一行。
- 所有省略的内容都会报告。超过 32 KiB 的设置值会截断，并有 `value_truncated` 警告，写明是哪个关键字。`/etc/passwd` 里没有使用的行，
  按格式错误、名称重复、字段过长和 NIS 条目各用一条警告计数（`passwd_malformed_lines`、`passwd_duplicate_accounts`、
  `passwd_oversized_fields`、`passwd_nis_entries`），带有行号，但没有内容。其他被截断的文本，旁边有 `truncated` 标志，或者以 `...[cut]` 结尾。
- 大小为 0 的文件不会打开。`host_fs_stat` 分不清 FIFO 和空文件，而如果用户在 `~/.ssh` 里留下一个 FIFO，打开它会把 agent 卡住。
- `host_fs_listdir_page` 返回符号链接自己的 mode（始终是 0777）；`host_fs_stat` 返回它指向的文件的 mode。
- 不带通配符的 `fs.read` 路径，包括它下面的所有内容。如果只想允许目录自己的 mode 和名称，不允许里面的内容，
  清单里要用只匹配一级名称的通配符：`/home/*` 匹配每个主目录，`/roo?` 匹配 `/root`。

## 例子：每一项运行一条命令

`sys-hardware-linux` 用 `smartctl` 查询每个磁盘，而磁盘损坏时，命令可能卡住。`src/smart.rs` 给每次调用 8 秒，并计入这一页的工作量
（`page.charge`）。所以一页最多查询三个磁盘，能在 `max_invocation_ms` 之内结束，调用者再请求下一页。命令没能给出的信息，
写成条目的一个值并带有原因（`"missing": "standby"`），而不是警告：这样服务端会保留原来知道的内容。
`testdata/README.md` 写明了里面的输出哪些是真实录制的。

## 例子：从后往前读日志

`sys-logins-linux`（#445）采集登录、失败的登录、sudo 和 su。服务端的部分在 `internal/inventory/auth_events.go`。
它只有一个方法 `collect_auth_events`，适合用来说明这样一种数据：没有尽头，但有时间，从新到旧读取：

```json
{"sources": ["wtmp", "journal"], "since": {"wtmp": 1766300000},
 "now": 1766387000, "cursor": "", "max_items": 1000, "max_bytes": 400000}
```

```json
{"events": [{"event_key": "6435dc312497e676c6771674f61d9252", "source": "journal",
   "kind": "login", "ts_us": 1766386990123456, "service": "sshd",
   "user": "alice", "user_known": true, "success": true,
   "remote_ip": "192.0.2.1", "remote_port": 50022, "pid": 4242,
   "method": "publickey", "key_type": "ED25519", "key_fingerprint": "SHA256:..."}],
 "next_cursor": "eyJ...", "done": false, "truncated": false, "errors": [],
 "sources_status": [{"source": "journal", "path": "/usr/bin/journalctl",
   "available": true, "reason": "records start at 2025-12-19T08:00:00Z",
   "covers_from_ts": 1766131200}]}
```

- **请求。** `sources` 可以是 `utmp`、`journal`、`auth_log`、`wtmp` 和 `btmp`，为空时表示全部。`since` 按来源分别给出，
  是 1970 年以来的秒数，包含这个时刻；没有给出时是 `now` 之前 30 天（utmp 是全部），0 表示全部。插件没有时钟：没有 `now` 时，
  使用它在主机上找到的最新时间。带有 `cursor` 的请求会忽略这三项。`without_failed: true` 会略去失败的登录尝试。
  它不属于 cursor，所以调用者可以从任何一页开始不要这些内容。
- **分页。** 一页可能没有事件，而 `done: false`。每个来源的状态只出现一次，在读完它的那一页上。
- **`covers_from_ts`** 说明一个来源覆盖到多早：从那个时刻起，它有的内容都已读取。单位是秒，与 `since` 相同；等于或早于 `since`，
  表示请求的时间全部覆盖了（读到那里就停止）。如果比 `since` 晚，`reason` 会说明原因，而 `available: true`，因为这不算错误：
  可能日志只有这么久，也可能更早的轮转文件用了插件不会去找的名称（“records start at ...; older rotated files were not found”）。
  如果有内容读不了（没有权限、`.xz`、超过 128 MiB 的 gzip 文件、轮转文件中间缺了一个编号），时间就停在比它新的最旧的记录上，
  `reason` 是 “not everything older could be read”。对日志来说，这个时间是最旧记录的时间，或者最后写入早于 `since` 的轮转文件的时间；
  对 journal 来说，是 `since` 之前最多一周内 root 的一条记录的时间，没有的话，就是系统 journal 文件的第一条记录。
  这些情况下它是 `null`：来源不可用，没有记录，不知道从什么时候开始，agent 只能看到一部分 journal，用 journal 代替了文本日志，
  以及 utmp（它不是历史记录）。有两种情况无法发现：两个带日期的文件之间缺了一个；日志最旧的记录里时钟是错的，但晚于 2000 年。
- **`event_key`** 是记录及其来源的哈希值，所以再次采集时，即使分页不同，或日志已经轮转，得到的键也相同。
  精确到秒都完全相同的记录会编号。同一次登录出现在两个来源里（wtmp 和 journal），就是两个事件，有两个键。
  所以 `since` 可以重叠：按键保存，已有的忽略。
- **`kind`** 是 `login`、`login_failed`、`logout`、`session_active`（utmp）、`boot`、`shutdown`、`sudo`、`su`；来自 sshd 的还有
  `invalid_user`、`login_denied`、`max_attempts`、`disconnect`、`session_opened`、`session_closed`、`pam_auth_failed`（sudo 和 su 也有）。
  一次失败的尝试可能产生其中几个。没有值的字段会省略：`success`、`target_user`、`target_group`、`remote_host`、`tty`、`cwd`、
  `command`、`reason`、`count`（日志说明发生了不止一次时）、`log_host`（文本日志一行里的主机名，因为日志里可能有其他主机的行）。
- **`flags`**：`<field>_truncated`；`ambiguous`，消息有两种读法，例如用户名看起来像 sshd 消息的结尾（这时地址取 sshd 最后写的那个）；
  `env_omitted`，传给 sudo 的变量，它们从不返回；`unverified_sender`，这条 journal 记录不是它所写的那个程序发出的。
  文本日志的行无法这样检查：任何本地用户都能用 `logger` 写入一行。
- **当作用户名输入的，可能是密码。** `user_known: false` 表示这个名称不在 `/etc/passwd` 里。
- **文件从末尾开始读**，连续 200 条记录都早于 `since` 时停止。所以即使 btmp 有几 GB，读取的量也只取决于请求的时间范围。
  只有一条旧记录是不够的：没有时钟电池的机器，开机时是 1970 年。cursor 里有偏移量，以及偏移量之后字节的哈希值；如果对不上，
  说明文件已经轮转，插件会按其他名称去找它；找不到就从头读这个日志，最多两次。
- **轮转的文件按名称查找**（`.1` 到 `.99`；`-YYYYMMDD`，最多往前 400 天；每种都包括 `.gz`），因为清单不允许列出 `/var/log`。
- **journal** 用 `journalctl --reverse -n N --until` 读取。agent 保留的是命令输出的末尾，所以输出太大时，丢失的是最新的条目；
  这时会减少行数再查询一次。与分页边界时间相同的条目，用 journalctl 自己的 cursor 区分。文本日志只读取 journal 第一条记录之前的时间；
  如果 journal 里没有这些程序，或者 agent 不能看到全部内容，就读取整个文本日志。
- **传统的 syslog 时间**没有年份，也没有时区。年份先根据文件的修改时间确定，再逐行推算；时区来自 `/etc/localtime`。
  这样的事件带有 `ts_inferred: true`。

以下内容不会读取，也不会报告没有读取：写入这些日志的其他程序（login、cron、显示管理器）；wtmp 和 utmp 里 getty、运行级别和
修改时钟的记录；没有用户名的 sshd 行；sshd 的 “Disconnecting ...” 行（尝试次数太多时，另有单独的一行）；sudo 和 su 的 PAM 会话行；
以及多因素登录中只完成了一部分的。如果把 sshd 或 sudo 设置为写入 auth 和 authpriv 以外的 facility，在 journal 里就找不到它们。

## 在服务端增加一种资产

每种主机资产，服务端都会在 agent 连接时、按计划和有人要求时采集，记录它的状态，并遵守策略里关闭自动采集的开关。
这些都按照同一份注册表进行，即 `internal/inventory/kinds.go` 里的 `registry`。增加一种资产需要：

1. 一个 `storage.InventoryKind*` 常量（它是 `host_inventory_status.kind` 和策略的 `collect` 里使用的名称）；
2. 策略的开关：一个迁移，给 `inventory_policies` 加上 `collect_<kind> INTEGER NOT NULL DEFAULT 1`，
   再在 `inventoryPolicyColumns`（`internal/storage/inventory_policy.go`）里加一项；
3. 一个 `KindSpec` 条目：每种主机操作系统用哪个采集插件（`""` 用于其他系统），以及一个 `Collect` 函数，
   它逐页调用插件，保存结果，并返回采集插件的警告；
4. 开关在 `COLLECT_KINDS`（`desktop/frontend/src/pages/settings/InventoryPolicyCard.tsx`）里的名称，
   以及 `desktop/frontend/src/lib/api/hosts.ts` 里的 `InventoryKind` 类型。

如果注册的某种资产没有策略开关，`TestRegistry_Complete` 会失败。每台主机只保存一份快照的资产，可以用
`snapshotStore`（`internal/storage/host_snapshot.go`）保存：创建一个与 `host_env_snapshots` 列相同的表，
再像 `EnvSnapshotRepo` 那样包装它。512 字节及以上的内容用 gzip 压缩保存；内容哈希值没有变化的快照，只更新时间。

## 检查清单

1. 把解析和分页预算写成普通函数，把主机函数的调用放在 `#[cfg(target_arch = "wasm32")]` 后面，这样就能用本机的 `cargo test` 测试
   （两个采集插件都以 `#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]` 开头）。
   至少要测试：过大的第一项仍能放下；一页从不超过 `max_bytes`；cursor 编码后能还原；以及每种输入格式。
2. `scripts/task test -- rust` 运行所有插件 crate 的测试；`scripts/task lint -- rust` 为 wasm32 构建它们，并把警告当作错误。
3. 用上面的 `plugin_call` 循环，在真实的 agent 上试用（使用你自己的 ID）。要包括这些情况：分页预算小到必须分成很多页；
   主机上有读不了的文件；主机上有特别大的条目。系统插件的方法还要加入 `systemPluginRules`
   （`internal/operations/plugin_calls.go`），并标明需要脱敏。
4. 提高 `plugin.yaml` 里的 `version`；agent 只会用更新的版本替换插件。
5. 签名和发布：
   - 你自己的插件：`platypus-cli plugin sign`（或者设置 `PLATYPUS_PUBLISHER_KEY` 后运行 `scripts/task plugins -- <crate>`），
     然后从文件安装到一台主机，没有问题后，再用批量安装装到一组带标签的主机上（见 [USERS.md](USERS.md#安装到多个-agent)）；
   - 系统插件：`scripts/task plugins:stage` 构建 `examples/plugins/system/` 下的所有 crate，用系统密钥
     （`scripts/.system-signing.secret`）签名，并放到 `internal/server/sysplugins/embedded/system-plugins/<id>/<version>/` 下。
     步骤见 [SIGNING.md](SIGNING.md)。在这之前，主机上不会有新的采集插件；请把它的 ID 加入
     `TestReconcileSystemPlugins_PrebuiltEmbed`（`internal/api/plugin_sync_test.go`）里的两个列表。
