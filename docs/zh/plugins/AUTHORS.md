# 编写 Platypus 插件

这份指南写给**插件作者**，也就是要开发新扩展、安装到 Platypus agent 上的人。给管理员的说明（浏览插件市场、安装到很多主机、
审查授予的权限）见 [USERS.md](USERS.md)，信任模型和沙箱的保证见 [SECURITY.md](SECURITY.md)。如果插件需要在安装时填写配置
（接口地址、凭据、允许的名单），用 `config:` 部分声明，见 [CONFIG_AUTHORING.md](CONFIG_AUTHORING.md)。

## 快速开始

```sh
platypus-cli plugin new
```

这个交互式向导会问 5 到 6 个问题（语言、插件 ID、权限、可选的 config 部分），然后生成一个可以构建的项目。
生成的 `plugin.yaml` 保证能通过 `platypus-cli plugin validate-manifest`；项目里的 README 按你的回答写好了构建、签名和安装的步骤。

不使用交互时（CI 或脚本），用参数给出所有必填的内容：

```sh
platypus-cli plugin new \
    --id com.example.my-plugin --name "My Plugin" \
    --author-name "Jane" --author-email jane@example.com \
    --capabilities log,sysinfo --with-config ./my-plugin
```

下文是完整的规范。等生成的项目不够用时再读。

## 概要

一个 Platypus 插件由一个 **WebAssembly 模块**和一份 `plugin.yaml` 清单组成，用 **minisign Ed25519** 签名。
同一份文件能在 agent 支持的所有平台上运行（linux/darwin/windows × amd64/arm64/arm/……），不需要为每个平台分别构建。

插件用 **Rust** 和 [Extism PDK](https://extism.org/docs/concepts/pdk) 编写：文件最小，启动最快，类型系统最强。
脚手架（`platypus-cli plugin new`）和自带的所有例子（`examples/plugins/echo/`、`examples/plugins/system/*`）都使用 Rust；
自带的工具链需要 `cargo build --release --target wasm32-unknown-unknown` 生成的文件。

## 1. 建立项目

最简单的方法是复制 `examples/plugins/echo/`。Rust 插件的目录结构是：

```
your-plugin/
  Cargo.toml          # crate-type=cdylib, depends on extism-pdk
  plugin.yaml         # Platypus manifest (id, version, capabilities, …)
  src/lib.rs          # one or more #[plugin_fn] exports
  README.md
```

需要的工具：

```
rustup target add wasm32-unknown-unknown
go build -o build/platypus-cli ./cmd/platypus-cli   # for sign + verify
```

## 2. 编写代码

每个 RPC 方法是一个 `#[plugin_fn]` 函数：

```rust
use extism_pdk::*;
use serde::{Deserialize, Serialize};

#[derive(Deserialize)]
pub struct PingRequest { pub greeting: String }

#[derive(Serialize)]
pub struct PingResponse { pub reply: String }

#[plugin_fn]
pub fn ping(req: Json<PingRequest>) -> FnResult<Json<PingResponse>> {
    Ok(Json(PingResponse {
        reply: format!("hello, {}!", req.0.greeting),
    }))
}
```

函数名（`ping`）就是服务端用 `RpcRequest.plugin_call.method` 调用的**方法**名。导出的每个方法都要写进 `plugin.yaml` 的 `rpc:`：
没有在那里声明的方法，即使 wasm 导出了，也会在进入 wasm 运行时之前被拒绝。

### 调用主机函数

agent 在 `platypus` 命名空间里提供一小组主机函数，由权限控制。每个函数都需要清单里有对应的权限，并且安装时由管理员确认：

| 主机函数 | 权限 | 作用 |
|---|---|---|
| `host_log` | `log` | 写一条结构化日志（总是授予） |
| `host_kv_get` / `host_kv_put` | `kv` | 每个插件在磁盘上有自己的键值存储：每个值 256 KiB，1024 个键，总共 64 MiB |
| `host_fs_read` | `fs.read` | 读取清单允许的路径下的文件 |
| `host_fs_listdir_page` | `fs.read` | 分页列出目录，每次一页（见下文） |
| `host_fs_listdir` | `fs.read` | 旧函数：只有第一页，返回一个数组 |
| `host_fs_stat` | `fs.read` | 对路径执行 stat，允许的范围相同（unix 上有所有者 `uid`/`gid`，见 [COLLECTORS.md](COLLECTORS.md#文件的所有者)） |
| `host_fs_readlink` | `fs.read` | 读取符号链接的目标，不跟随它（见下文） |
| `host_exec` | `exec` | 运行清单里按完整路径列出的命令 |
| `host_sysinfo` | `sysinfo` | 主机信息的只读快照 |
| `host_home_dir` | `sysinfo` | 运行 agent 的用户的主目录，返回 `{"home": "..."}` |
| `host_http` | `net.http` | 向清单允许的主机发送 HTTP 请求 |

表里没有列出全部：写文件（`fs.write`）、启动进程（`process`）和 TCP 连接（`net.dial`、`net.listen`）也有各自的主机函数，
见 `internal/agent/plugin/host_*.go`。

在 Rust 里用 `extism_pdk::host_fn!` 绑定它们。如果一次调用里要使用几百次，请改为当作普通函数导入，并释放每个结果，
做法见 `examples/plugins/shared/collector/src/wasm.rs`：`host_fn!` 不释放任何结果，没有释放的越多，每次调用就越慢。

```rust
extism_pdk::host_fn!("platypus" "host_log" (level: i32, msg: u64));
extism_pdk::host_fn!("platypus" "host_fs_read" (path: u64) -> u64);
```

输入和输出的偏移量，按照 extism 自己的 PDK 约定传递，见它的文档。

### 运行命令并获取输出

`host_exec` 运行一条清单里按完整路径允许的命令，用一个 JSON 对象返回退出码、stdout 和 stderr。每个输出流都有大小限制：
请求里可以写 `max_output_bytes`，agent 对每个流只保留这么多字节。不写时（有这个限制之前构建的插件都是这样），agent 使用宽松的
默认值 16 MiB。所以输出很多的命令（软件包列表、`journalctl`、`log show`、Windows 事件日志）不会再让 agent 的内存无限增长。

**保留的是末尾。** 输出超过限制时，agent 丢掉*开头*，保留最后 `max_output_bytes` 字节，因为插件需要的几乎总是命令输出的末尾
（最后几行日志，或导致命令结束的错误）。这时响应会设置 `stdout_truncated` / `stderr_truncated`，让你知道发生了截断。
截断后的输出可能从一行的中间开始，解析时要能容忍这一点（跳过第一个不完整的行），自带的系统插件就是这样做的。

```json
{ "command": "/usr/bin/journalctl", "args": ["-o", "json"],
  "timeout_ms": 25000, "max_output_bytes": 4194304 }
```

对旧的 agent 来说，`max_output_bytes` 不起作用：有这个限制之前的版本会忽略这个字段，不做任何限制，也从不设置截断标志。
如果你的插件*必须*有这个限制，或者必须读取截断标志，请要求功能标志 `exec_max_output`（见下文）。
如果只是为了保险而调低默认值，旧 agent 忽略它也没有关系，就不用要求。

### 列出目录

`host_fs_listdir_page` 接受一个 JSON 请求，返回一页条目，默认按名称的字节顺序排序：

```json
{"path": "/var/log", "cursor": "", "limit": 1000}
```

```json
{"entries": [{"name": "a.log", "is_dir": false, "size": 12, "mtime_unix": 1700000000, "mode": 420}],
 "next_cursor": "djE6YS5sb2c"}
```

`limit` 默认 1,000，最多 10,000。把 `next_cursor` 作为 `cursor` 传回，就得到下一页；最后一页的 `next_cursor` 为空。
cursor 的内容不用理解，它表示排序后的一个位置，所以两次调用之间增加或删除了条目，它仍然有效。一直循环到 `next_cursor` 为空，
或者插件已经得到足够的条目；这样插件的内存只取决于一页的大小，与目录大小无关。

按名称排序是有代价的：每一页 agent 都要重新读取整个目录，所以把有 n 个条目的目录按每页 k 个读完，需要 O(n²/k)。
如果插件只需要把每个条目读一遍（扫描、审计、`/proc`），请改用文件系统的顺序：

```json
{"path": "/proc", "order": "fs", "cursor": "", "limit": 1000}
```

```json
{"entries": [...], "next_cursor": "czE6NDI6Nw", "order": "fs"}
```

agent 在第一次请求时打开目录，在这次插件调用结束之前一直开着，直接从 `readdir` 返回每一页。
所以完整读一遍时，每个条目只读一次（O(n)），内存里只有一页。规则如下：

- 条目没有特定的顺序。如果输出不应该取决于顺序，请自己排序。
- `next_cursor` 只在同一次插件调用里有效。调用返回、失败或超时时，所有还开着的目录都会关闭，所以 cursor 不能保存下来，
  留到以后的调用或可续传任务的下一段里使用（请把需要的内容，例如 pid 列表，保存在自己的数据里）。
  其他调用的 cursor 会被拒绝，错误是 `invalid_cursor`。
- 一次调用里最多同时打开 64 个目录，再打开就会失败，错误是 `too_many_open_listings`。读到末尾（`next_cursor` 为空）的目录会自己关闭。
  如果提前停止，用 `{"path": ..., "order": "fs", "cursor": "<next_cursor>", "close": true}` 释放它，
  但只有返回的页里写着 `"order": "fs"` 时才这样做。
- 权限检查与按名称排序时相同：解析符号链接以后，路径必须在 `fs.read` 之内。
- 不认识 `order` 的 agent 会忽略它，按名称顺序返回，cursor 也是名称的，响应里没有 `order` 字段。
  只要不去理解 `next_cursor` 的内容，一直循环到它为空，同样的代码就能用于两种 agent，只是在旧 agent 上慢一些。
  cursor 没有变化不表示已经结束：2.0.0-rc.1 及之前的 agent 每一页都给出相同的 cursor。支持它的 agent 会报告功能标志
  `listdir_stream`；你不需要要求它。

系统插件的辅助函数 `walk_dir_pages`（例如 `examples/plugins/system/sys-info/src/lib.rs` 里的）实现了这个循环，也包括提前停止时的释放。

如果要跨多次调用浏览目录（文件浏览器里排好序的页面，有总数，可以跳到某一页），请使用浏览快照：

```json
{"path": "/var/log", "order": "snapshot", "snapshot": "", "offset": 0, "limit": 100,
 "sort": "size", "desc": true, "dirs_first": true, "hide_hidden": false, "filter": "log"}
```

```json
{"entries": [...], "order": "snapshot", "snapshot": "b1.…", "total": 289113, "dir_total": 289200,
 "offset": 0, "taken_at_unix_nano": 1765880000000000000, "has_more": true}
```

agent 把目录读一次，为每个条目保存 `{name, type}`，按名称排序（自然顺序，不区分大小写），保存在插件之外。
把返回的 `snapshot` 传回去，就能读取同一时刻内容的其他页：每一页是其中的一段，再对这些条目执行一次 `lstat`。
`sort` 可以是 `name`（默认）、`size`、`mtime`、`mode` 或 `type`；按 `size`、`mtime` 和 `mode` 排序时，要为每个快照把所有条目都 `lstat` 一次。
`filter`（包含的文本，不区分大小写）和 `hide_hidden` 对整个快照有效，`total` 是符合条件的数量。快照有上限
（每个 1,000,000 个条目；所有快照共 64 MiB，超出时淘汰最久没有使用的；闲置 90 秒后过期）。ID 过期或被淘汰后，
会自动重新生成，响应里带有新的 ID。快照只能用于生成它的那个插件、路径和 `fs.read` 允许的范围。
目录超过上限时，返回 `"too_large": true` 和一页按文件系统顺序的内容；请用 `"fs_order": true` 和 `offset` 继续，
这种方式不能排序、筛选或计数。支持快照的 agent 会报告功能标志 `listdir_snapshot`；其他 agent 按名称顺序返回，没有 `"order"`。

`host_fs_listdir`（传入普通的路径，返回一个数组）是为旧插件保留的。它只按名称顺序返回前 10,000 个条目，没有 cursor；
新插件请使用 `host_fs_listdir_page`。

### 读取符号链接

`host_fs_readlink` 接受一个绝对路径（普通字符串，与 `host_fs_stat` 相同），返回链接的内容，与 readlink(2) 给出的完全一样：

```json
{"target": "/srv/app"}
```

目标不会被跟随，也不会被检查：它可以是相对路径，可以不存在，也可以在你允许的范围之外；对于 `/proc` 里的特殊链接，
它可能根本不是路径（`pipe:[123]`、`mnt:[4026531840]`），或者以 ` (deleted)` 结尾。
要读取它指向的内容，需要另外调用 `host_fs_*`，并经过平常的检查。

检查针对的是链接自己的路径。路径先规范化（所以 `..` 不能跳出允许的范围），再解析链接上面的每一级目录；
解析后的目录加上链接自己的名称，必须在 `fs.read.paths` 之内。所以，允许的目录下的链接，不管指向哪里都能读取；
而 `/allowed/dir-symlink/link`，如果 `dir-symlink` 指向允许的范围之外，就会被拒绝。可能的错误有：
`not_a_symlink`、`readlink: ... no such file or directory`、`capability_denied: ...`。

`host_fs_readlink` 比其他 `fs` 函数更新。导入它以后，插件就不能装到没有这个函数的 agent 上（见下一节）。

### 主机函数和旧的 agent

agent 在加载插件时解析它的导入，所以导入了 agent 没有的主机函数，插件就无法加载。为此，每个 agent 都会报告自己有哪些主机函数，
以及几个功能标志（`internal/agent/plugin/support.go`）。服务端读取 wasm 的导入部分，如果 agent 缺少其中某一项，就不会在上面安装。
agent 继续使用已有的版本，插件页面会显示原因，例如 `v2.0.3 held back: needs agent upgrade: missing host_fs_listdir_page`。
什么也没有报告的 agent（在这项检查之前构建的），会被当作除 `host_fs_listdir_page` 以外的主机函数都有。
手动安装、从插件市场安装或安装系统插件时，这样的插件会被拒绝，返回 HTTP 409 和 `"code": "needs_agent_upgrade"`。
从 `extism:host/user` 或其他未知模块导入的插件，所有 agent 都会拒绝。代码在 `internal/plugincompat`。

所以，每导入一个新的主机函数，插件需要的 agent 版本就会提高。

有些依赖不会表现为导入，例如 typed 响应里的新字段，旧 agent 的 bridge 会拒绝它。请在 `plugin.yaml` 里用功能标志声明这些依赖，
服务端会用同样的方式检查（`missing feature <name>`）：

```yaml
requires_features:
  - typed_response_unknown_fields   # agent ignores unknown response fields
  - plugin_continuation             # agent knows the resumable-job field
  - exec_max_output                 # host_exec enforces max_output_bytes + truncated flags
  - fs_stat_owner                   # host_fs_stat / listdir entries carry uid and gid (unix)
```

已有的标志是 `internal/plugincompat/support.go` 里以 `Feature*` 命名的常量。agent 会忽略这个键，所以在任何版本的 agent 上声明它都没有问题。

### 沙箱里不能做什么

因为 WebAssembly 只有线性内存，没有通过主机函数提供的事都做不到。具体来说：

- **没有文件系统调用**，只有 `host_fs_*`。
- **没有网络**，只有 `host_http` 和 `host_net_*`。
- **不能运行命令**，除非清单里允许（`host_exec`、`host_process_*`）。
- **没有线程**（完全单线程执行）。
- **没有时钟**，只有 extism 运行时提供的。

如果需要别的功能，请在 `WangYihang/Platypus` 提一个 issue，建议增加新的主机函数。

## 3. 编写清单

`plugin.yaml` 是插件和管理员之间的约定。所有与安全有关的字段，管理员在安装时都能看到。

```yaml
api_version: 1                              # only 1 is accepted today
id: com.acme.disk-monitor                   # reverse-DNS, globally unique; not com.platypus.*
name: Disk Monitor
version: 1.4.2                              # strict semver MAJOR.MINOR.PATCH
author:
  name: Acme Corp
  email: plugins@acme.example
license: Apache-2.0
homepage: https://github.com/acme/platypus-disk-monitor
description: |
  Watches disk usage on every mounted filesystem and reports
  thresholds back via the Platypus event stream.

runtime:
  type: wasm
  entry: disk_monitor.wasm                  # built artefact filename
  abi: extism/1

rpc:
  - name: scan
    request:  { proto: ScanRequest }
    response: { proto: ScanResponse }
    proto_descriptor: descriptor.binpb      # optional; informational

capabilities:
  fs.read:
    paths: [/proc/mounts, /sys/block]       # exact paths or directory roots
  net.http:
    hosts: [stats.acme.example]             # bare hostnames; no scheme/port

resources:
  max_memory_mb: 32                         # wazero memory cap, per instance
  max_invocation_ms: 5000                   # per-call ceiling
  # max_instances: 1                        # optional, see below

signature:
  algo: minisign-ed25519                    # only algorithm in MVP
  key_id: <16-hex-chars>                    # your publisher key id
  sig_file: disk_monitor.wasm.minisig
```

**同时有几个实例运行你的插件。** agent 把每个插件编译一次，然后在一小组 wasm 实例（默认 4 个）上执行调用和流，
所以长时间的流不会耽误短的调用。每个实例有自己的线性内存：wasm 里的 `static`、`thread_local!` 或其他全局变量，
属于一个实例，而不是整个插件；下一次调用可能落在另一个实例上。任何实例都能重新建立的缓存（编译好的正则表达式、
“只记一次日志”的集合）没有问题。需要在多次调用之间共享的数据，要放在 KV 存储里（`host_kv_get` / `host_kv_put`）。
不能这样工作的插件，设置 `resources.max_instances: 1`（最大可以是 16）：这时所有调用和流都在一个实例上依次执行。
agent 还会限制实例数量，使实例数 × `max_memory_mb` 不超过 512 MiB；调用失败（trap、超时或返回错误）的实例会被丢弃，不再使用。

**没有人使用的插件会被卸下。** 最后一次调用或流结束五分钟后，agent 会丢弃它的实例和编译好的模块，全局变量的内容也就没有了。
下次调用时会重新加载，小的插件大约需要 0.1 秒。如果设置了 `max_instances: 1`，或者它打开的进程或连接还开着，就会一直保持加载。
请关闭不再需要的进程和连接：每个实例最多同时打开 128 个进程，以及 128 个连接和监听，超出时得到 `too_many_open_handles`。

**声明的权限只是上限。** 管理员安装你的插件时，会逐项勾选权限。如果不授予 `net.http`，即使清单里请求了，
host_http 也会返回 `capability_denied`。所以只请求确实需要的权限。

`capabilities.fs.write.paths` 可以写绝对路径，也可以用 `~/...` 开头（例如 `~/.platypus`），运行时按 `host_home_dir` 返回的主目录展开。
检查之前会先解析符号链接；`~/...` 条目里如果有 `..`，在检查清单时就会被拒绝。

## 4. 生成发布者密钥

如果你还没有密钥：

```
platypus-cli plugin keygen \
    --out-secret  ~/.platypus/keys/me.secret \
    --out-public  ~/.platypus/keys/me.pub
```

命令会显示公钥的 ID，把它写进清单的 `signature.key_id`。私钥留在你构建用的机器上，绝不要提交到仓库，也不要公开。

公钥（`me.pub`）随每次安装一起发送：agent 用它验证你的签名，并在第一次使用时把它和 key id 固定下来。
以后如果用同一个 key id 带来不同的公钥，安装会被拒绝（`publisher_key_conflict`）。所以一个 key id 始终使用同一个密钥；
要更换密钥，请生成新的一对，它有新的 key id。系统插件用系统发布者的密钥签名，公钥编译在 agent 里
（`internal/server/sysplugins/embedded/system-plugins/publisher.pub`）。

## 5. 构建、签名和发布

```
# Build to WebAssembly
cargo build --release --target wasm32-unknown-unknown

# Validate the manifest
platypus-cli plugin validate-manifest plugin.yaml

# Sign the manifest and the artefact together
platypus-cli plugin sign \
    --key  ~/.platypus/keys/me.secret \
    --manifest plugin.yaml \
    --wasm target/wasm32-unknown-unknown/release/disk_monitor.wasm
```

签名也包括 `plugin.yaml`：发布时要用签名的那一份，一个字节也不能改；改动以后要换新的 `version` 并重新签名。`--set-key-id`
会先把你的密钥 ID 写进清单。`platypus-cli plugin verify` 按服务端的方式检查结果。

也可以用 [minisign(1)](https://jedisct1.github.io/minisign/) 和它自己的密钥签名。对 wasm 签名，可信注释必须正好是这种格式：

```
minisign -S -s me.key -m disk_monitor.wasm \
    -t "platypus-plugin:1 com.acme.disk-monitor@1.4.2 manifest-sha256:$(sha256sum plugin.yaml | cut -d' ' -f1)"
```

现在有三个文件可以发布了：

```
plugin.yaml
disk_monitor.wasm
disk_monitor.wasm.minisig
```

发布的途径：

- **直接安装**到一个 agent，由你自己或有 `plugins:manage` 权限的管理员进行：需要这三个文件和你的 `me.pub`。
  可以在主机的**插件**视图里安装（**从文件安装**：选择或拖入四个文件，查看清单，授予权限），也可以用命令行：

  ```
  export PLATYPUS_TOKEN=pat_...   # Account → Tokens in the web UI
  platypus-cli plugin install \
      --server https://platypus.example.com \
      --project <project-id> --agent <agent-id> \
      --pubkey ~/.platypus/keys/me.pub --grant all \
      .
  ```

  令牌在网页界面的 *账号 → 令牌*里创建。命令行会在本地检查签名和 `signature.key_id`，只有写了 `--grant` 才授予权限
  （`all` 或用逗号分隔的几项），并显示 agent 安装的各个阶段。如果 `.pub` 的 key id 不是清单里的 `signature.key_id`，两种方法都会拒绝。
  它们用的都是 [USERS.md](USERS.md#安装到一个-agent) 里说明的 REST 接口，你也可以自己调用。

- **批量安装**同样的四个文件：安装到主机列表里勾选的主机（**安装插件…**），或带有某个标签的所有主机，
  见 [USERS.md](USERS.md#安装到多个-agent)。

- **插件市场**（还没有开放）：提交一个 pull request，经过自动检查和人工审核后，你的插件会加入 Platypus 网站的插件目录，
  见 [PUBLISHING.md](PUBLISHING.md)。

- **系统插件**（如果你是 Platypus 的维护者）：把三个文件放到源代码的
  `internal/server/sysplugins/embedded/system-plugins/<plugin_id>/<version>/` 下。用这份源代码构建的服务端，
  会在 agent 连接时自动安装它。

wasm 最大 64 MiB，清单最大 1 MiB，签名最大 8 KiB；超过时，服务端在发给 agent 之前就会拒绝。

## 6. 继续开发

安装以后，可以用 REST 接口 `GET .../plugins/:id/logs` 读取插件的日志，也就是你用 `host_log` 写的所有内容。
开发时请用它查看插件在沙箱里做了什么，不要靠猜。

版本会严格比较：要覆盖升级，必须提高清单里的 `version`。运行时会关闭旧的 wasm 实例，再启动新的，agent 不用重新连接服务端。

## 相关文档

- [USERS.md](USERS.md)：管理员怎样安装和管理插件
- [SECURITY.md](SECURITY.md)：信任模型和沙箱的保证
- [COLLECTORS.md](COLLECTORS.md)：怎样编写分页的采集插件，让每次返回都不超过 1 MiB（cursor、字节预算、测试），
  以 `sys-env-linux` 和 `sys-command-history-linux` 为例
- [CROSS_PLATFORM.md](../../plugins/CROSS_PLATFORM.md)：各操作系统的插件对照表，以及可以参考的实现：选择多种后端（M5a `sys-pkg-linux`）、
  运行命令并按列解析（M4a `sys-services-darwin`）、用 `host_fs_read` 读取并解析结构化文本（M3a `sys-net-linux`），
  以及能防止注入的 PowerShell 字符串拼接（M4b `sys-services-windows`）
- `examples/plugins/echo/`：最小的完整例子
- [Extism Rust PDK](https://extism.org/docs/concepts/pdk)：工具链使用的 PDK 的文档
