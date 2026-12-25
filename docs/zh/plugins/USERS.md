# 安装和管理 Platypus 插件

这份指南写给**管理员**，也就是在主机的 agent 上安装插件的人。怎样编写插件见 [AUTHORS.md](../../plugins/AUTHORS.md)（英文），
安全模型见 [SECURITY.md](SECURITY.md)。

## 插件能做什么

插件给某一个 agent 增加可以远程调用的方法。在 agent A 上安装以后，服务端就能在 A 上调用插件导出的方法；
没有安装它的 agent B 会返回 `plugin_not_installed`。

每个插件在 WebAssembly 沙箱里运行，只能做它的清单声明过、并且你在安装时同意的事。插件作者还为每次调用设定了时间和内存的上限。
出错的插件跑不出沙箱，最坏的情况是返回错误，或者运行到超时。

## 信任发布者

每次安装都会随签名的 wasm 带上发布者的公钥，agent 用它验证签名。然后 agent 按 key id 固定这个公钥，第一次使用即信任：
某个 key id 第一次用来安装时，公钥保存到 `~/.platypus/agent/plugins/publishers/<keyid>.pub`；
以后的安装如果用同一个 key id 带来不同的公钥，就会被拒绝，错误是 `publisher_key_conflict`。
系统发布者的公钥编译在 agent 里，不能这样替换。

固定公钥并不能阻止 agent 接受一个新的 key id，所以服务端会先审核密钥（#475）：只安装由它信任的密钥签名的插件。
系统发布者的密钥，以及插件市场的索引为某个插件列出的密钥，不用另外设置就受信任；其他密钥要由服务端管理员
（`admin:settings`）设为信任。请从你信任的渠道（作者的网站、签名的邮件）取得发布者的 `.pub`，并先核对 key id。

管理员可以：

- **查看密钥**：`GET /api/v1/plugins/publishers` 列出系统密钥、插件市场的密钥，以及服务端见过的每个密钥
  （在某次安装里，或在某个 agent 上），还有它的状态（`system`、`trusted`、`marketplace`、`unknown`）和第一个使用它的人。
  结果分页（`?limit=`，默认 50，最多 200；`?cursor=` 填上一页的 `next_cursor`），系统密钥排在最前，其余按 key id 排序。
- **信任一个密钥**：`PUT /api/v1/plugins/publishers/<key_id>`，请求体
  `{"pubkey": "<contents of the .pub file>", "name": "Acme"}`。
- **不再信任它**：`DELETE /api/v1/plugins/publishers/<key_id>`。已安装的插件继续运行；新的安装会被拒绝，
  插件市场的索引用这个密钥列出的插件也一样。
- **允许未知发布者**（设置项 `plugins.allow_unknown_publishers`，在“服务端设置”的“插件”里）：全新部署默认关闭；
  如果部署是从还没有这份名单的版本升级来的，则是打开的。把主机上用到的密钥都设为信任以后，请关闭它。

在网页界面里，这些都在 **管理 → 插件发布者**：密钥和它们的状态、**信任…**（粘贴 `.pub` 的内容；对话框会从中读出 key id，
与列出的不一致就拒绝）、**不再信任**，以及**允许未知发布者**开关。

凡是显示插件的地方（主机的“插件”视图、插件市场和安装对话框），都有一个标记说明发布者的状态：**系统**、**受信任的发布者**、
**插件市场**或**未知发布者**。从插件市场安装的对话框显示**插件市场**，因为密钥由索引列出；**从文件安装**时会向服务端查询
（`POST /api/v1/plugins/inspect` 也返回 `publisher_status`）。

如果安装用的密钥不受服务端信任，会返回 409 `publisher_not_trusted`，并注明 key id，请让服务端管理员把它设为信任。
`publisher_key_conflict`（409）表示服务端已经知道这个 key id，但公钥不同。以 `com.platypus.` 开头的 ID 保留给 Platypus 自带的插件：
用这样的 ID 却用别的密钥签名，会返回 400，不管密钥是否受信任；索引里这样的条目会被忽略，服务端日志会写出它的名称。

## 安装到一个 agent

插件市场里的插件，在主机的**插件**标签页安装（**从插件市场安装**）。不论安装到一台还是多台主机，安装前都会有对话框列出这个版本要求的全部内容，
即已签名的清单里的每一条命令、每一个路径和地址。服务端只安装当时显示的文件；如果插件市场给出的文件已经不同，
服务端会拒绝（`build_changed`），请重新查看。

### 服务端自带的插件

Platypus 的大多数插件在每台主机上都有。[Web 服务器](WEB_SERVERS.md)和[数据库](DATABASES.md)也随服务端提供，但由你选择主机：
在主机**插件**标签页的“可安装”列表里点击**安装**，或者从**插件市场**页面的“服务端自带的插件”开始，没有设置插件市场时也可以。
安装之前，对话框会显示每一条命令和每一个路径，并且全部勾选：不希望插件做的，可以取消勾选。以后可以从它菜单里的**权限…** 再次打开这个对话框；
已安装的插件如果缺少某项权限，也会在列表里说明。

新版本随新的服务端提供。如果新版本要求的不比已安装的多，已有这个插件的主机会自动得到它。如果有新的命令、路径或权限，或者插件被关掉了，
主机保留原来的版本，点击**更新**可以查看变化并批准。

### 你或同事构建的插件

你或同事自己构建并签名的插件
（见英文的 [AUTHORS.md](../../plugins/AUTHORS.md)）是四个文件：

- `plugin.yaml`，即清单
- `<name>.wasm`
- `<name>.wasm.minisig`，它的签名
- 发布者的公钥，也就是 `platypus-cli plugin keygen` 生成的 `.pub`。清单里只写了密钥的名称（`signature.key_id`），
  所以公钥要和这些文件放在一起。

安装方法有三种：网页界面、`platypus-cli` 和 REST。它们用的是同一个接口，都需要项目里的 `plugins:manage` 权限
（内置角色里是 Admin，见[权限和角色](../permissions.md)）。要一次安装到很多 agent，见[下文](#安装到多个-agent)。

### 网页界面

在主机的**插件**视图里点击**从文件安装**，选择或拖入四个文件（可以一次全选，也可以逐个添加，按扩展名识别）。
对话框显示从清单里读出的插件 ID、版本、发布者的 key id 和请求的权限；如果 `.pub` 的 key id 不是清单里写的那个，就会拒绝。
点击**查看权限**，会打开平常的权限对话框，没有勾选的权限不会授予。结果里列出 agent 安装的各个阶段，失败时说明原因：
签名错误，密钥与 agent 已固定的冲突，或者 agent 太旧，不能运行这个插件（HTTP 409 `needs_agent_upgrade`）。
如果主机上已经有这个插件，而这次安装会扩大它的权限范围，对话框会显示有哪些变化，并请你批准（见[批准](#升级和回滚)）。

### 命令行

```sh
export PLATYPUS_TOKEN=pat_...      # Account → Tokens in the web UI
platypus-cli plugin install \
    --server https://platypus.example.com \
    --project <project-id> --agent <agent-id> \
    --pubkey ~/.platypus/keys/me.pub \
    --grant fs.read,net.http \
    ./disk-monitor
```

令牌在网页界面的 *账号 → 令牌*里创建。最后的参数是插件目录：命令读取其中的 `plugin.yaml`，再读取它写明的
`runtime.entry`（wasm）和 `signature.sig_file`；没有给出 `--pubkey` 时，还会使用目录里唯一的 `*.pub`。也可以直接列出这几个文件。
只有写了 `--grant` 才会授予权限：`all` 表示清单请求的全部，也可以用逗号列出几项；不写时，插件安装后没有任何权限，命令会说明这一点。
上传之前，命令先在本地检查签名和清单里的 key id；安装时显示 agent 的各个阶段，任何失败都以非 0 退出。
`--ca <file.pem>` 用来信任签发服务端证书的私有 CA；可以用 `PLATYPUS_SERVER` 代替 `--server`。

### REST

接口是 `POST /api/v1/projects/:pid/agents/:agent_id/plugins`。请求体如下（三个文件的内容都是 base64）：

```json
{
  "plugin_id": "com.acme.disk-monitor",
  "version": "1.4.2",
  "publisher_pubkey": "untrusted comment: ...\n<base64>\n",
  "manifest_b64": "<base64 of plugin.yaml>",
  "wasm_b64": "<base64 of disk_monitor.wasm>",
  "signature_b64": "<base64 of disk_monitor.wasm.minisig>",
  "granted_capabilities": ["fs.read", "net.http"]
}
```

服务端通过 `STREAM_TYPE_PLUGIN_MGMT` 流把文件发给 agent。agent 逐步安装，并把进度传回来；响应体里是完整的过程：

```json
{
  "status": "installed",
  "plugin_id": "com.acme.disk-monitor",
  "version": "1.4.2",
  "progress": [
    { "phase": "PHASE_RECEIVE" },
    { "phase": "PHASE_VERIFY_SHA", "bytes_done": 81920, "bytes_total": 81920 },
    { "phase": "PHASE_VERIFY_SIG" },
    { "phase": "PHASE_EXTRACT" },
    { "phase": "PHASE_LOAD" },
    { "phase": "PHASE_INSTALLED" }
  ]
}
```

`status` 是 `installed`、`failed` 或 `in_progress`。失败时，最后一项带有 `error_code` 和 `error_message`
（例如 `signature_mismatch`、`manifest_changed`、`manifest_invalid`、`capability_overgrant`）。

### 用 curl 安装

```sh
curl -X POST https://platypus.example/api/v1/projects/proj-abc/agents/agent-123/plugins \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d @<(jq -n \
    --arg pid "com.acme.disk-monitor" \
    --arg ver "1.4.2" \
    --arg pub "$(cat me.pub)" \
    --arg man "$(base64 -w0 plugin.yaml)" \
    --arg wasm "$(base64 -w0 disk_monitor.wasm)" \
    --arg sig "$(base64 -w0 disk_monitor.wasm.minisig)" \
    '{ plugin_id: $pid, version: $ver, publisher_pubkey: $pub,
       manifest_b64: $man, wasm_b64: $wasm, signature_b64: $sig,
       granted_capabilities: ["fs.read", "net.http"] }')
```

### 确认权限

真正**起作用**的是 `granted_capabilities`，而不是清单里请求的权限。例如，清单请求 `["fs.read", "net.http", "exec"]`，
而安装时写的是 `granted_capabilities: ["fs.read"]`，那么：

- 安装会成功（授予的没有超出请求的）。
- `host_fs_*` 调用成功（限于允许的路径）。
- `host_http` 和 `host_exec` 返回 `capability_denied`。

即使你信任作者，也应该这样做：只授予插件工作所需的最少权限，以后发现有功能不能用，再增加。

`granted_capabilities` 里如果有清单没有请求的权限，agent 会拒绝安装（`capability_overgrant`）：授予的只能比请求的少，不能多。

## 设置插件市场

[官方目录](#官方目录)还没有开放，新装的服务端也没有插件索引，它的**插件市场**页面会说明这一点。内置插件会自动安装到主机上，
不需要插件市场；[从文件安装](#网页界面)的插件也不需要。

要在那里列出你自己的插件，请发布一个索引，并把 `PLATYPUS_PLUGIN_INDEX`（或 `--plugin-index`）设为它的 `https://`、`http://` 或
`file://` 地址，再启动服务端。服务端在启动时获取索引，之后每隔 `PLATYPUS_PLUGIN_INDEX_REFRESH_INTERVAL`（15 分钟）获取一次；
服务端管理员点击页面上的**同步索引**，会立刻获取。索引是一个 JSON 文件，每个插件的每个版本一项：

```json
{
  "plugins": [
    {
      "plugin_id": "com.example.hello",
      "version": "1.0.0",
      "latest_version": "1.0.0",
      "name": "Hello",
      "publisher_key_id": "<key id>",
      "publisher_pubkey_b64": "<base64 of the .pub file>",
      "manifest_url": "https://plugins.example.com/hello/1.0.0/plugin.yaml",
      "wasm_url": "https://plugins.example.com/hello/1.0.0/hello.wasm",
      "signature_url": "https://plugins.example.com/hello/1.0.0/hello.wasm.minisig",
      "wasm_sha256_hex": "<sha256>",
      "capabilities": ["fs.read"]
    }
  ]
}
```

插件文件由服务端自己下载，所以它们能放在哪里是有限制的：索引所在的主机上，不管那是哪里（内网镜像也可以）；或者公网地址，
重定向也按这个规则检查。文件在另一台内网主机上时，用 [`--allow-internal-address`](../configuration.md) 允许它的地址。
只有索引本身是 `file://` 时，里面才能用 `file://` URL，而且只能指向索引所在目录里的文件。索引最大 16 MiB。
服务端在 `HTTPS_PROXY` 后面时，会检查它能解析的地址，其他名称交给代理处理。

索引里的每个版本都要有 `wasm_sha256_hex`；没有时，这个版本仍会列出，但不能安装。写了 `manifest_sha256_hex` 时，
服务端也会核对 `plugin.yaml`。文件的地址可以是相对于索引地址的。

页面会显示索引有没有签名。你自己的索引可以不签名，用你自己的密钥签名也不算。但是，如果服务端曾经从某个地址得到过
Platypus 签名的索引，以后就只接受那里带有这种签名的索引。

索引列出的密钥，对它列出的插件来说就是受信任的（见[服务端信任哪些发布者](SECURITY.md#服务端信任哪些发布者)），
所以请使用你自己能控制的索引。服务端换用另一个索引，或不带索引启动后，这种信任就结束了：它会忘掉之前的索引列出的密钥。
已安装的插件继续运行；要再安装或升级它们，需要管理员信任它们的密钥，或由新的索引列出。

### 官方目录

官方目录列出其他人开发的插件。每个插件都有人[审查](../../plugins/PUBLISHING.md#for-the-reviewer)过（英文），但这不保证它们无害。
目录还没有开放，在那之前服务端里看不到它。开放以后：

- 默认关闭，直到服务端管理员在**插件市场**页面点击**使用官方目录**。对应的设置项是 `plugins.official_index`。
- 开启后，服务端每天向 Platypus 网站获取一次列表，安装插件时再下载它的文件。网站会看到服务端的地址、时间和是哪个插件。
  不会发送 ID、名称或版本。
- 关闭后，列表会移除，对列表里那些密钥的信任也随之结束。已安装的插件继续运行。
- 只有带有 Platypus 的签名、并且不比上一份旧的列表，服务端才会接受。否则页面会说明哪里不对，服务端继续使用原来的列表。
- 如果设置了 `PLATYPUS_PLUGIN_INDEX`，就使用那个索引，不使用官方目录。

### 已撤回的版本

索引可以撤回一个版本，例如因为它有害。使用这个索引的服务端不再提供这个版本，并在这些地方说明撤回的原因：

- **概览**，有权管理插件的人可以看到；
- **主机**列表上方，带有运行它的主机的链接；
- 主机的**插件**视图，带有卸载它的按钮；
- 从文件安装它之前。

服务端不会自动卸载任何插件，在你卸载之前，它会继续运行。不再使用这个索引以后，这些提示就会消失。在你自己的索引里，这样写：

```json
"withdrawn": [{"plugin_id": "com.example.hello", "version": "1.0.0", "reason": "sends data away"}]
```

Platypus 自带的插件不能这样撤回。

### 不能上网时使用副本

不能上网的服务端可以使用一份副本：把 `index.json`、`index.json.minisig` 和各个插件包的目录放在一起，
放在内网的主机上或服务端的一个目录里，再把 `PLATYPUS_PLUGIN_INDEX` 设为 `index.json` 的地址。签名的检查方式相同。

## 安装到多个 agent

要把同一份插件安装到一组主机上，在主机列表里勾选它们，选择**安装插件…**；或者先按标签筛选，再用
**批量操作 → 安装插件…**。选择插件市场里的一个版本，或与**从文件安装**相同的四个文件，为所有主机授予一次权限，
取消勾选不想安装的主机，然后确认。服务端每次发给四个 agent（每次调用最多 500 个）。这次安装是一个[批量任务](../hosts.md#批量任务)：
它在 *活动 → 任务*里的页面显示每台主机的结果；关闭标签页或重启服务端后仍会继续，没装上的主机以后可以重试。
REST 接口是 `POST /api/v1/projects/:pid/agents/bulk/install_plugin`，文件字段与上面的单台安装相同，另外还有 `agent_ids` 和 `source`；
它需要 `plugins:manage`，并且所有 agent 都要在这个项目里。详细说明、各种状态和例子见[主机：安装插件](../hosts.md#安装插件)。

## 升级和回滚

升级就是给已经装有某个插件的主机，换上插件市场里的另一个版本；回滚是同样的调用，只是版本更旧。
两者都需要 `plugins:manage`，也都要通过上面的发布者检查。

**哪些插件有更新。** 服务端为每台主机保存一份插件列表的快照，每次列出 agent 的插件时更新
（查看插件列表、agent 连接、安装、升级或卸载）。它只用来显示概况；决定要不要升级时，每次都实时向 agent 查询。

```
GET /api/v1/projects/:pid/plugins/updates?limit=50&cursor=…
```

需要 `plugins:read`。对每个插件和发布者密钥，返回：项目里的主机运行着哪些版本，每个版本有多少台（从新到旧）；
插件市场里由**同一个密钥**签名的最新版本；以及有多少台主机版本更旧。版本按 semver 比较（`1.10.0` 比 `1.9.0` 新）。
如果索引没有为这个插件列出已安装版本所用的密钥，就不会提示更新，所以索引不能借这个列表换掉已安装插件的发布者。
`behind_agent_ids` 是这些主机的 agent（最多 500 个，按 agent ID 排序），客户端可以用一次批量调用升级它们；
`online_hosts_behind` 是其中在线的数量。

```json
{
  "plugins": [
    {
      "plugin_id": "com.acme.disk-monitor",
      "publisher_key_id": "abcdef1234567890",
      "publisher_status": "marketplace",
      "installed": [{ "version": "1.4.2", "hosts": 3 }, { "version": "1.3.0", "hosts": 1 }],
      "latest_version": "1.5.0",
      "hosts_behind": 4,
      "online_hosts_behind": 3,
      "behind_agent_ids": ["a1", "a2", "a3", "a4"]
    }
  ],
  "next_cursor": "…"
}
```

**预览。** 在改动之前，先看看这个版本在一个 agent 上会带来什么变化：

```
POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade_preview
{ "version": "1.5.0", "granted_capabilities": [] }
```

响应（需要 `plugins:read`）里有 `from_version`、`to_version`、`direction`（`upgrade`、`downgrade` 或 `reinstall`）、
发布者密钥的状态和是否允许使用、agent 能不能运行这份插件（`compatible`、`incompatible`）、`scope_change` 和 `needs_approval`。

**已授予的权限。** 升级后，主机已授予的权限，只要新版本仍然请求，就会保留。新版本第一次请求的权限类别
（`scope_change.newly_declared`）不会授予，除非你在 `granted_capabilities` 里列出；已授予但新版本不再请求的，会去掉（`revoked`）。

**批准。** 如果新版本能做的事比已安装的多，升级就需要你批准。包括：第一次授予某个权限类别（`added_families`）；
已授予的类别涉及新的路径、命令或主机（`widened`）；发布者密钥不同（`publisher_changed`）；或者 agent 没有报告已安装插件的权限范围
（这个功能出现之前的 agent：`known: false`，这时 `scopes` 列出全部新的范围）。没有批准时，服务端返回

```
409 { "error": "…", "code": "scope_change_needs_approval",
      "plugin_id": "…", "version": "1.5.0", "scope_change": { …, "digest": "3f2a…" } }
```

并且什么也不发送。看过变化以后，带上 `"confirm_scope_change": true` 再发送一次，并把 `"scope_digest"` 设为你看过的那个
`scope_change.digest`：

```
POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade
{ "version": "1.5.0", "confirm_scope_change": true, "scope_digest": "3f2a…" }
```

digest 只对应这一种变化（版本、密钥、授予的类别和每个新增项）：如果主机在这期间变了，digest 就对不上，
你会再次得到 409 和新的变化。权限范围缩小或不变时不需要批准。每台主机都有的系统插件是例外：服务端在 agent 连接时直接升级它们，
权限范围扩大时留下记录（见 [SECURITY.md](SECURITY.md#升级时权限范围的变化)）。用安装接口覆盖已安装的插件，也算升级，同样需要批准。

升级的响应与安装相同，另外还有 `from_version` 和实际生效的 `scope_change`；活动日志里记为 `plugin.upgrade`。

**很多主机。** `POST /api/v1/projects/:pid/agents/bulk/upgrade_plugin` 接受 `agent_ids`、`plugin_id`、`version`、
`granted_capabilities` 和批准用的字段。它只下载一次插件文件，然后像单台升级那样逐台升级，每台保留自己已授予的权限。
除了批量安装的那些状态，主机还可能是：`up_to_date`（已经在运行同一密钥签名的这个版本）；`needs_approval`（变化需要批准，
但还没有批准，这一行带有 `from_version` 和 `scope_change`）；或者 `failed`，代码为 `plugin_not_installed`。
在批量调用里，`confirm_scope_change` 必须带有 `scope_digest`：它只批准变化与这个 digest 相同的主机，
其他权限范围会扩大的主机都返回 `needs_approval`，什么也不会收到。运行同一版本、授予的权限也相同的主机，digest 相同，
所以看一次就够了。活动日志里记为 `plugin.upgrade.bulk`。

批量升级也是[批量任务](../hosts.md#批量任务)。带 `"async": true` 时，调用立刻返回 202 和这个任务，
任务里的主机带有同样的那些行。之后用 `POST /api/v1/projects/:pid/bulk_tasks/:id/retry`，带上 `confirm_scope_change` 和一个 `scope_digest`，
就能批准那种变化，并且只用同一份插件文件升级等待它的主机。轮到每台主机时，服务端会重新检查发布者密钥和这台主机的权限范围变化：
如果密钥这期间不再受信任，结果是 `failed`，代码为 `publisher_not_trusted`。

**网页界面。** 在主机的**插件**视图里，如果插件市场有同一密钥签名的更新版本，插件旁会显示**更新到 v…**；
该行菜单里的**更换版本…** 打开同一个对话框，可以选择列出的任何版本（选更旧的就是回滚）。对话框会在 agent 上预览这个版本，
显示发布者、agent 能不能运行它，以及权限范围的变化。扩大权限的内容排在最前面：不知道原来的范围、发布者变了、新授予的类别、
已有类别新增的项。权限会扩大时，要先勾选**我已看过这些变化…**，才能发送升级请求，请求里带有这种变化的 digest。
**主机**页面上有一个**插件**面板（数据来自 `GET .../plugins/updates`），每个插件有一个**全部升级**：
它打开批量升级对话框，列出版本落后的主机，确认后转到[批量任务](../hosts.md#批量任务)的页面。
变化需要批准的主机，在那里按 digest 分组；批准一组，就会用一个新任务只升级这些主机。

## 查看已安装的插件

```
GET /api/v1/projects/:pid/agents/:agent_id/plugins
```

返回

```json
{
  "plugins": [
    {
      "id": "com.acme.disk-monitor",
      "name": "Disk Monitor",
      "version": "1.4.2",
      "author": "Acme Corp",
      "enabled": true,
      "granted_capabilities": ["fs.read", "net.http"],
      "install_unix": 1714737600,
      "publisher_key_id": "ABCDEF1234567890",
      "publisher_status": "trusted",
      "methods": ["report"]
    }
  ]
}
```

`publisher_status` 是服务端对发布者密钥的判断（`system`、`trusted`、`marketplace` 或 `unknown`，见[信任发布者](#信任发布者)）。
通过 MCP，只读工具 `list_plugins` 分页返回同样的列表，`plugin_updates` 列出项目里的插件更新；
MCP 不能安装或升级插件，也不能信任密钥（[MCP 工具](../mcp.md)）。

系统插件（随 Platypus 自带的）也在这个列表里，网页界面会用标记把它们区分开。

### 插件发现了什么

不是每台主机都有的插件，在侧边栏里没有自己的页面。如果它有 `report` 方法，它所在的行会有**查看报告**按钮。
这需要 `rpc:invoke` 权限；每次都会询问主机，调用会记入审计日志。[Web 服务器](WEB_SERVERS.md)和[数据库](DATABASES.md)就是这样的插件。

## 设置和密钥

如果插件提供设置项，主机“插件”页面中该插件的菜单里会有“设置…”。设置仅对这台主机上的这个插件生效。
密码或令牌要从项目密钥中按名称选择，除 `plugins:manage` 外还需要 `projects:secrets`。

- **插件会得到密钥的值**，能够控制这台主机的人也能读取。对话框会列出插件可以访问的内容。
  如果对话框打开期间插件发生了变化，保存会被拒绝，请重新确认。
- 要更换密钥，请先吊销，再用相同的名称新建。原来使用它的所有插件都会得到新值。
- **吊销密钥后，还必须在其所属的服务中更改对应的密码或令牌。** 离线主机在重新连接之前仍保留旧值，插件也可能已经保存了它。

## 停用和重新启用

```
PATCH /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor
Body: { "enabled": false }
```

停用的插件仍然保持加载（几乎不占资源），但每次 `Invoke` 都直接返回 `plugin_disabled`，不会进入 wasm 运行时。
插件失控时，可以先这样停下它，不用卸载，日志和数据都留着供你查找原因。

## 卸载

```
DELETE /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor
Body (optional): { "purge_state": true }
```

把插件从目录中去掉，关闭它的 wasm 运行时，并删除安装目录。`purge_state: true` 表示同时清除插件的 `state/` 目录；按设计，
默认应该保留它，供重新安装后使用。但目前（Phase 2 的已知限制）`state/` 就在安装目录里，所以两种情况下都会删除；
`purge_state` 是为以后的版本预留的。

每台主机都有的插件，卸载后下次 agent 连接时会重新安装。不想用它，可以把它关掉。

## 查看插件日志

在主机页面打开底部面板的**日志**，然后选择插件；也可以在插件的菜单里点击**查看日志**。
这里有插件写的日志，以及服务端安装和升级它的时间。插件通常只在遇到问题时才写日志，所以没有日志不代表一切正常。
哪些级别的日志会显示，见[日志转发](../observability.md#agent-日志转发)。通过 API 查看需要 `hosts:logs` 权限：

```
GET /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor/logs?tail=100
```

从插件在内存里的日志缓冲区返回最近 N 条（插件每次调用 `host_log`，都写到这里）。`tail=0` 或不写时，
返回目前缓冲区里的全部内容（数量由 agent 限制）。

```json
{
  "entries": [
    {
      "unix_nano": 1714737612345678901,
      "level": "info",
      "message": "scanning /proc/mounts",
      "correlation_id": "rpc-abc-1"
    }
  ]
}
```

`correlation_id` 与产生这条日志的 RPC 对应，所以可以在活动日志和各个插件的日志里追踪同一次操作。

## 审计

每次安装、卸载、启用和调用插件，agent 都会写入自己的结构化日志，包括 `plugin_id`、`granted_capabilities`、
`correlation_id`，以及操作的人（`actor`）。
服务端的活动日志里也有安装、卸载和启用的记录，可以用来查看所有主机的情况。

## 排查问题

| 现象 | 可能的原因 |
|---|---|
| 安装时 `publisher_not_trusted`（409） | 服务端不信任签名用的密钥：由服务端管理员在“插件发布者”里信任它 |
| 安装时 `publisher_key_conflict`（409） | 服务端知道这个 key id，但公钥不同：用原来的密钥签名，或生成新的密钥 |
| 安装或升级时 `scope_change_needs_approval`（409） | 新版本能做的事比已安装的多：先看 `scope_change`，再用它的 `digest` 确认 |
| 安装时 `signature_mismatch` | agent 上的发布者公钥与 .minisig 不匹配：重新分发 .pub 文件 |
| 安装时 `manifest_changed`，“the signature is for another plugin.yaml” | 作者签名以后，`plugin.yaml` 又被改过：找到原来的文件，或请作者重新签名 |
| 安装时 `manifest_not_signed` | 签名只包含 wasm，不包含 `plugin.yaml`：请作者重新签名 |
| 安装时 `capability_overgrant` | `granted_capabilities` 里有清单没有请求的权限：去掉多余的 |
| 安装时 `manifest_id_mismatch` | `plugin.yaml` 里的 ID 与安装请求的 `plugin_id` 字段不一致 |
| 调用时 `plugin_not_installed` | 这个 agent 上没有这个插件：先安装 |
| 调用时 `plugin_disabled` | 有人用 PATCH 设置了 `enabled: false` |
| 调用时 `method_not_declared` | 这个方法不在清单的 `rpc:` 列表里：加上它，提高版本号，重新安装 |
| 插件返回 `capability_denied: fs.read` | 安装时没有授予 `fs.read`，或者路径不在清单允许的范围里 |

## 相关文档

- [AUTHORS.md](../../plugins/AUTHORS.md)：自己构建插件（英文）
- [SECURITY.md](SECURITY.md)：信任模型和沙箱的保证
- [主机](../hosts.md)：标签和批量操作（运行命令、升级、安装）
