# 安装和管理 Platypus 插件

本指南面向**管理员**，即在主机的 agent 上安装插件的人员。插件的编写方法见 [AUTHORS.md](../../plugins/AUTHORS.md)（英文），
安全模型见 [SECURITY.md](SECURITY.md)。

## 插件的功能

插件为单个 agent 增加可远程调用的方法。在 agent A 上安装后，服务端即可在 A 上调用插件导出的方法；
未安装该插件的 agent B 会返回 `plugin_not_installed`。

每个插件在 WebAssembly 沙箱中运行，只能执行清单中已声明、并在安装时获得同意的操作。插件作者还为每次调用设定了时间和内存上限。
出错的插件无法突破沙箱，最坏的情况是返回错误或运行超时。

## 信任发布者

每次安装都会随签名的 wasm 带上发布者的公钥，agent 用它验证签名。然后 agent 按 key id 固定这个公钥，第一次使用即信任：
某个 key id 第一次用来安装时，公钥保存到 `~/.platypus/agent/plugins/publishers/<keyid>.pub`；
以后的安装如果用同一个 key id 带来不同的公钥，就会被拒绝，错误是 `publisher_key_conflict`。
系统发布者的公钥编译在 agent 中，不能这样替换。

固定公钥并不能阻止 agent 接受一个新的 key id，所以服务端会先审核密钥（#475）：只安装由它信任的密钥签名的插件。
系统发布者的密钥，以及插件市场的索引为某个插件列出的密钥，不用另外设置就受信任；其他密钥要由服务端管理员
（`admin:settings`）设为信任。请从你信任的渠道（作者的网站、签名的邮件）取得发布者的 `.pub`，并先核对 key id。

管理员可以：

- **查看密钥**：`GET /api/v1/plugins/publishers` 列出系统密钥、插件市场的密钥，以及服务端遇到过的每个密钥
  （来自某次安装或某个 agent），并附有密钥的状态（`system`、`trusted`、`marketplace`、`unknown`）和第一个使用它的人。
  结果分页（`?limit=`，默认 50，最多 200；`?cursor=` 填上一页的 `next_cursor`），系统密钥排在最前，其余按 key id 排序。
- **信任一个密钥**：`PUT /api/v1/plugins/publishers/<key_id>`，请求体
  `{"pubkey": "<contents of the .pub file>", "name": "Acme"}`。
- **不再信任某个密钥**：`DELETE /api/v1/plugins/publishers/<key_id>`。已安装的插件继续运行；新的安装会被拒绝，
  包括插件市场的索引以该密钥列出的插件。
- **允许未知发布者**（设置项 `plugins.allow_unknown_publishers`，在“服务端设置”的“插件”中）：全新部署默认关闭；
  从尚无发布者列表的版本升级而来的部署默认开启。将主机上用到的密钥全部设为信任后，请关闭此设置。

在网页界面中，这些都在 **管理 → 插件发布者**：密钥和它们的状态、**信任…**（粘贴 `.pub` 的内容；对话框会从中读出 key id，
与列出的不一致就拒绝）、**不再信任**，以及**允许未知发布者**开关。

凡是显示插件的地方（主机的“插件”视图、插件市场和安装对话框），都有一个标记说明发布者的状态：**系统**、**受信任的发布者**、
**插件市场**或**未知发布者**。从插件市场安装的对话框显示**插件市场**，因为密钥由索引列出；**从文件安装**时会向服务端查询
（`POST /api/v1/plugins/inspect` 也返回 `publisher_status`）。

如果安装用的密钥不受服务端信任，会返回 409 `publisher_not_trusted`，并注明 key id，请让服务端管理员把它设为信任。
`publisher_key_conflict`（409）表示服务端已有该 key id 的记录，但公钥不同。以 `com.platypus.` 开头的 ID 保留给 Platypus 自带的插件：
使用此类 ID 但以其他密钥签名时，无论密钥是否受信任，均返回 400；索引中的此类条目会被忽略，其名称记入服务端日志。

## 安装到一个 agent

插件市场中的插件，在主机的**插件**标签页安装（**从插件市场安装**）。不论安装到一台还是多台主机，安装前都会有对话框列出这个版本要求的全部内容，
即已签名的清单中的每一条命令、每一个路径和地址。服务端只安装当时显示的文件；如果插件市场给出的文件已经不同，
服务端会拒绝（`build_changed`），请重新检查。

在终端中，一条命令就可以安装到一台或多台主机（[详情](../command-line.md#安装插件)）：

```bash
platypus-cli plugin install fail2ban --host web-1
platypus-cli plugin install fail2ban --tag role=web
```

### 服务端自带的插件

Platypus 的大多数插件在每台主机上都有。[Web 服务器](WEB_SERVERS.md)和[数据库](DATABASES.md)也随服务端提供，但由你选择主机：
在主机**插件**标签页的“可安装”列表中点击**安装**，或者从**插件市场**页面的“服务端自带的插件”开始，没有设置插件市场时也可以；
也可以运行 `platypus-cli plugin install sys-databases-linux --host HOST`。
安装之前，对话框会显示每一条命令和每一个路径，并且全部勾选：不希望授予的项可以取消勾选。以后可从插件菜单中的**权限…** 再次打开该对话框；
已安装的插件如果缺少某项权限，列表中也会注明。

新版本随新的服务端提供。如果新版本要求的权限不多于已安装的版本，已安装该插件的主机会自动升级。如果有新的命令、路径或权限，或插件已停用，
主机保留原来的版本，点击**更新**可以查看变化并批准。

### 自行构建的插件

自行构建并签名的插件
（见英文的 [AUTHORS.md](../../plugins/AUTHORS.md)）包含四个文件：

- `plugin.yaml`，即清单
- `<name>.wasm`
- `<name>.wasm.minisig`，它的签名
- 发布者的公钥，也就是 `platypus-cli plugin keygen` 生成的 `.pub`。清单中只写了密钥的名称（`signature.key_id`），
  所以公钥要和这些文件放在一起。

安装方法有三种：网页界面、`platypus-cli` 和 REST。它们用的是同一个接口，都需要项目中的 `plugins:manage` 权限
（内置角色中是 Admin，见[权限和角色](../permissions.md)）。要一次安装到很多 agent，见[下文](#安装到多个-agent)。

### 网页界面

在主机的**插件**视图中点击**从文件安装**，选择或拖入四个文件（可以一次全选，也可以逐个添加，按扩展名识别）。
对话框显示从清单中读出的插件 ID、版本、发布者的 key id 和请求的权限；如果 `.pub` 的 key id 与清单中的不一致，则会拒绝。
点击**查看权限**会打开权限对话框，未勾选的权限不会授予。如果 agent 版本过低，无法运行该插件（HTTP 409 `needs_agent_upgrade`），
对话框会说明原因。否则安装会成为一个[任务](../hosts.md#任务)，对话框关闭并打开任务页面，失败时在那里说明原因，例如签名错误，或密钥与 agent 已固定的密钥冲突。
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

令牌在网页界面的 *账号 → 令牌*中创建。可以用 `--host web-1`（主机名称）代替 `--agent`。最后的参数是插件目录：命令读取其中的 `plugin.yaml`，再读取它写明的
`runtime.entry`（wasm）和 `signature.sig_file`；没有给出 `--pubkey` 时，还会使用目录中唯一的 `*.pub`。也可以直接列出这几个文件。
只有写了 `--grant` 才会授予权限：`all` 表示清单请求的全部，也可以用逗号列出几项；不写时，插件安装后没有任何权限，命令会说明这一点。
上传之前，命令先在本地检查签名和清单中的 key id；安装时显示 agent 的各个阶段，任何失败都以非 0 退出。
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

服务端通过 `STREAM_TYPE_PLUGIN_MGMT` 流把文件发给 agent。agent 逐步安装，并把进度传回来；响应体中是完整的过程；请求带有 `"async": true` 时，
响应体是执行安装的[任务](../hosts.md#任务)：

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

真正**起作用**的是 `granted_capabilities`，而不是清单中请求的权限。例如，清单请求 `["fs.read", "net.http", "exec"]`，
而安装时写的是 `granted_capabilities: ["fs.read"]`，那么：

- 安装会成功（授予的没有超出请求的）。
- `host_fs_*` 调用成功（限于允许的路径）。
- `host_http` 和 `host_exec` 返回 `capability_denied`。

即使你信任作者，也应该这样做：只授予插件工作所需的最少权限，如果之后发现功能不可用，再增加权限。

`granted_capabilities` 中如果有清单没有请求的权限，agent 会拒绝安装（`capability_overgrant`）：授予的只能比请求的少，不能多。

## 设置插件市场

新装的服务端没有插件索引，**插件市场**页面会说明这一点。自 v2.10.0 起，也可以在该页面开启[官方目录](#官方目录)。内置插件会自动安装到主机上，
不需要插件市场；[从文件安装](#网页界面)的插件也不需要。

要在插件市场中列出自己的插件，请发布一个索引，并将 `PLATYPUS_PLUGIN_INDEX`（或 `--plugin-index`）设为该索引的 `https://`、`http://` 或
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

插件文件由服务端下载，因此存放位置有限制：可以在索引所在的主机上（包括内网镜像），也可以在公网地址上，
重定向同样按此规则检查。文件在另一台内网主机上时，用 [`--allow-internal-address`](../configuration.md) 允许它的地址。
只有索引本身是 `file://` 时，里面才能用 `file://` URL，而且只能指向索引所在目录中的文件。索引最大 16 MiB。
服务端在 `HTTPS_PROXY` 后面时，会检查它能解析的地址，其他名称交给代理处理。

索引中的每个版本都要有 `wasm_sha256_hex`；没有时，这个版本仍会列出，但不能安装。写了 `manifest_sha256_hex` 时，
服务端也会核对 `plugin.yaml`。文件的地址可以是相对于索引地址的。

页面会显示索引是否已签名。自己的索引可以不签名；用自己的密钥签名的索引仍视为未签名。但是，如果服务端曾从某个地址获取过
由 Platypus 签名的索引，此后只接受该地址上带有此签名的索引。

索引列出的密钥，对它列出的插件来说就是受信任的（见[服务端信任哪些发布者](SECURITY.md#服务端信任哪些发布者)），
因此请使用由自己控制的索引。服务端改用其他索引或不使用索引启动后，这种信任即失效，之前的索引列出的密钥不再受信任。
已安装的插件继续运行；要再安装或升级它们，需要管理员信任它们的密钥，或由新的索引列出。

### 官方目录

官方目录列出未随服务端提供的插件，包括其他人开发的插件。每个插件均经过[审查](../../plugins/PUBLISHING.md#for-the-reviewer)（英文），但不保证无害。
自 v2.10.0 起：

- 默认关闭，直到服务端管理员在**插件市场**页面点击**使用官方目录**。对应的设置项是 `plugins.official_index`。
- 开启后，服务端每天向 Platypus 网站获取一次列表，安装插件时再下载它的文件。网站可获知服务端的地址、访问时间和所下载的插件。
  不会发送服务端的 ID、名称或版本。
- 关闭后，列表会移除，对列表中那些密钥的信任也随之结束。已安装的插件继续运行，已撤回的版本不再有提示。
- 只有带有 Platypus 的签名、并且不比上一份旧的列表，服务端才会接受。否则页面会说明原因，服务端继续使用原来的列表。
- 无法访问网站或网站尚无列表时，页面会说明情况，其他功能不受影响。服务端每小时重试一次。
- 如果设置了 `PLATYPUS_PLUGIN_INDEX`，就使用那个索引，不使用官方目录。

### 已撤回的版本

索引可以撤回一个版本，例如因为它有害。使用这个索引的服务端不再提供这个版本，并在这些地方说明撤回的原因：

- **概览**，有权管理插件的人可以看到；
- **主机**列表上方，带有运行它的主机的链接；
- 主机的**插件**视图，带有卸载它的按钮；
- 从文件安装它之前。

服务端不会自动卸载任何插件，卸载之前插件会继续运行。不再使用该索引后，这些提示随之消失。在自己的索引中，按以下格式填写：

```json
"withdrawn": [{"plugin_id": "com.example.hello", "version": "1.0.0", "reason": "sends data away"}]
```

Platypus 自带的插件不能这样撤回。

### 无法访问互联网时使用副本

无法访问互联网的服务端可以使用索引的副本：将 `index.json`、`index.json.minisig` 和各个插件包的目录置于同一位置，
放在内网主机上或服务端的一个目录中，再将 `PLATYPUS_PLUGIN_INDEX` 设为 `index.json` 的地址。签名的检查方式相同。

## 安装到多个 agent

要把同一份插件安装到一组主机上，在主机列表中勾选它们，选择**安装插件…**；或者先按标签筛选，再用
**批量操作 → 安装插件…**。选择插件市场中的一个版本，或与**从文件安装**相同的四个文件，为所有主机授予一次权限，
取消勾选不想安装的主机，然后确认。服务端每次发给四个 agent（每次调用最多 500 个）。这次安装是一个[任务](../hosts.md#任务)：
它在 *活动 → 任务*中的页面显示每台主机的结果；关闭标签页或重启服务端后任务仍会继续，未安装成功的主机可稍后重试。
REST 接口是 `POST /api/v1/projects/:pid/agents/bulk/install_plugin`，文件字段与上面的单台安装相同，另外还有 `agent_ids` 和 `source`
（`inline`、`marketplace`，或表示服务端自带插件的 `system`）；带有 `"dry_run": true` 时，只返回每台主机会有的结果，不会安装。
它需要 `plugins:manage`，并且所有 agent 都要在这个项目中。详细说明、各种状态和例子见[主机：安装插件](../hosts.md#安装插件)。

## 升级和回滚

升级是指在已安装某个插件的主机上，安装插件市场中的另一个版本；回滚使用相同的调用，但版本更旧。
两者均需要 `plugins:manage`，并须通过上述发布者检查。

**哪些插件有更新。** 服务端为每台主机保存一份插件列表的快照，每次列出 agent 的插件时更新
（查看插件列表、agent 连接、安装、升级或卸载）。快照仅用于显示概况；判断是否升级时，每次均实时向 agent 查询。

```
GET /api/v1/projects/:pid/plugins/updates?limit=50&cursor=…
```

需要 `plugins:read`。对每个插件和发布者密钥，返回：项目中的主机运行着哪些版本，每个版本有多少台（从新到旧）；
插件市场中由**同一个密钥**签名的最新版本；以及有多少台主机版本更旧。版本按 semver 比较（`1.10.0` 比 `1.9.0` 新）。
如果索引没有为这个插件列出已安装版本所用的密钥，则不会提示更新，因此索引无法通过该列表更换已安装插件的发布者。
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

**预览。** 更改之前，先预览该版本在一个 agent 上带来的变化：

```
POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade_preview
{ "version": "1.5.0", "granted_capabilities": [] }
```

响应（需要 `plugins:read`）中有 `from_version`、`to_version`、`direction`（`upgrade`、`downgrade` 或 `reinstall`）、
发布者密钥的状态和是否允许使用、agent 是否能运行该插件（`compatible`、`incompatible`）、`scope_change` 和 `needs_approval`。

**已授予的权限。** 升级后，主机已授予的权限，只要新版本仍然请求，就会保留。新版本第一次请求的权限类别
（`scope_change.newly_declared`）不会授予，除非你在 `granted_capabilities` 中列出；已授予但新版本不再请求的，会去掉（`revoked`）。

**批准。** 如果新版本的权限范围大于已安装的版本，升级需要批准，包括以下情况：第一次授予某个权限类别（`added_families`）；
已授予的类别涉及新的路径、命令或主机（`widened`）；发布者密钥不同（`publisher_changed`）；或者 agent 没有报告已安装插件的权限范围
（早于此功能的 agent：`known: false`，这时 `scopes` 列出全部新的范围）。没有批准时，服务端返回

```
409 { "error": "…", "code": "scope_change_needs_approval",
      "plugin_id": "…", "version": "1.5.0", "scope_change": { …, "digest": "3f2a…" } }
```

且不向主机发送任何内容。查看变化后，带上 `"confirm_scope_change": true` 重新发送请求，并将 `"scope_digest"` 设为已查看的
`scope_change.digest`：

```
POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade
{ "version": "1.5.0", "confirm_scope_change": true, "scope_digest": "3f2a…" }
```

digest 只对应这一种变化（版本、密钥、授予的类别和每个新增项）：如果主机在此期间发生变化，digest 不再匹配，
服务端会再次返回 409 和新的变化。权限范围缩小或不变时不需要批准。每台主机都有的系统插件是例外：服务端在 agent 连接时直接升级它们，
权限范围扩大时留下记录（见 [SECURITY.md](SECURITY.md#升级时权限范围的变化)）。用安装接口覆盖已安装的插件，也算升级，同样需要批准。

升级的响应与安装相同，另外还有 `from_version` 和实际生效的 `scope_change`；活动日志中记为 `plugin.upgrade`。

**很多主机。** `POST /api/v1/projects/:pid/agents/bulk/upgrade_plugin` 接受 `agent_ids`、`plugin_id`、`version`、
`granted_capabilities` 和批准用的字段。它只下载一次插件文件，然后像单台升级那样逐台升级，每台保留自己已授予的权限。
除了批量安装的那些状态，主机还可能是：`up_to_date`（已经在运行同一密钥签名的这个版本）；`needs_approval`（变化需要批准，
但还没有批准，这一行带有 `from_version` 和 `scope_change`）；或者 `failed`，代码为 `plugin_not_installed`。
在批量调用中，`confirm_scope_change` 必须带有 `scope_digest`：它只批准变化与该 digest 相同的主机，
其他权限范围会扩大的主机均返回 `needs_approval`，不会向其发送任何内容。运行同一版本且授予的权限相同的主机，digest 相同，
因此只需查看一次。活动日志中记为 `plugin.upgrade.bulk`。

批量升级也是[任务](../hosts.md#任务)。带 `"async": true` 时，调用立即返回 202 和该任务，
任务中各主机的结果与上文格式相同。之后用 `POST /api/v1/projects/:pid/bulk_tasks/:id/retry`，带上 `confirm_scope_change` 和一个 `scope_digest`，
即可批准该 digest 对应的变化，并用同一份插件文件只升级等待此批准的主机。升级每台主机之前，服务端会重新检查发布者密钥和该主机的权限范围变化：
如果密钥在此期间不再受信任，结果是 `failed`，代码为 `publisher_not_trusted`。

**网页界面。** 在主机的**插件**视图中，如果插件市场有同一密钥签名的更新版本，插件旁会显示**更新到 v…**；
该行菜单中的**更换版本…** 打开同一个对话框，可以选择列出的任何版本（选更旧的就是回滚）。对话框会在 agent 上预览这个版本，
显示发布者、agent 是否能运行该版本，以及权限范围的变化。扩大权限的内容排在最前面：原范围未知、发布者变更、新授予的类别、
已有类别的新增项。权限会扩大时，必须先勾选**我已看过这些变化…**，才能发送升级请求，请求中带有这种变化的 digest。
**主机**页面上有一个**插件**面板（数据来自 `GET .../plugins/updates`），每个插件有一个**全部升级**：
它打开批量升级对话框，列出版本落后的主机，确认后转到[任务](../hosts.md#任务)的页面。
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
通过 MCP，只读工具 `list_plugins` 分页返回同样的列表，`plugin_updates` 列出项目中的插件更新；
MCP 不能安装或升级插件，也不能信任密钥（[MCP 工具](../mcp.md)）。

系统插件（随 Platypus 自带的）也在这个列表中，网页界面会用标记把它们区分开。

### 插件报告

不是每台主机都有的插件，在侧边栏中没有自己的页面。如果插件有 `report` 方法，其所在行会显示**查看报告**按钮。
查看报告需要 `rpc:invoke` 权限；每次均实时向主机查询，调用会记入活动日志。[Web 服务器](WEB_SERVERS.md)和[数据库](DATABASES.md)就是这样的插件。

## 设置和密钥

如果插件提供设置项，主机“插件”页面中该插件的菜单中会有“设置…”。设置仅对这台主机上的这个插件生效。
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
插件失控时，可先将其停用而无需卸载，日志和数据均会保留，便于查找原因。

## 卸载

```
DELETE /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor
Body (optional): { "purge_state": true }
```

把插件从目录中去掉，关闭它的 wasm 运行时，并删除安装目录。`purge_state: true` 表示同时清除插件的 `state/` 目录；按设计，
默认应该保留它，供重新安装后使用。但目前（Phase 2 的已知限制）`state/` 就在安装目录中，所以两种情况下都会删除；
`purge_state` 是为以后的版本预留的。

每台主机都有的插件在卸载后，会在 agent 下次连接时重新安装。如不需要，请将其停用。

## 查看插件日志

在主机页面打开底部面板的**日志**，然后选择插件；也可以在插件的菜单中点击**查看日志**。
这里有插件写的日志，以及服务端安装和升级它的时间。插件通常只在遇到问题时才写日志，所以没有日志不代表一切正常。
哪些级别的日志会显示，见[日志转发](../observability.md#agent-日志转发)。通过 API 查看需要 `hosts:logs` 权限：

```
GET /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor/logs?tail=100
```

从插件在内存中的日志缓冲区返回最近 N 条（插件每次调用 `host_log`，都写到这里）。`tail=0` 或不写时，
返回目前缓冲区中的全部内容（数量由 agent 限制）。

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

`correlation_id` 与产生这条日志的 RPC 对应，所以可以在活动日志和各个插件的日志中追踪同一次操作。

## 审计

每次安装、卸载、启用和调用插件时，agent 都会写入自身的结构化日志，包括 `plugin_id`、`granted_capabilities`、
`correlation_id` 和操作者（`actor`）。
服务端的活动日志中也有安装、卸载和启用的记录，可以用来查看所有主机的情况。

## 排查问题

| 现象 | 可能的原因 |
|---|---|
| 安装时 `publisher_not_trusted`（409） | 服务端不信任签名用的密钥：由服务端管理员在“插件发布者”中信任它 |
| 安装时 `publisher_key_conflict`（409） | 服务端已有该 key id 的记录，但公钥不同：用原来的密钥签名，或生成新的密钥 |
| 安装或升级时 `scope_change_needs_approval`（409） | 新版本的权限范围大于已安装的版本：先查看 `scope_change`，再用其中的 `digest` 确认 |
| 安装时 `signature_mismatch` | agent 上的发布者公钥与 .minisig 不匹配：重新分发 .pub 文件 |
| 安装时 `manifest_changed`，“the signature is for another plugin.yaml” | 作者签名以后，`plugin.yaml` 又被改过：找到原来的文件，或请作者重新签名 |
| 安装时 `manifest_not_signed` | 签名只包含 wasm，不包含 `plugin.yaml`：请作者重新签名 |
| 安装时 `capability_overgrant` | `granted_capabilities` 中有清单没有请求的权限：去掉多余的 |
| 安装时 `manifest_id_mismatch` | `plugin.yaml` 中的 ID 与安装请求的 `plugin_id` 字段不一致 |
| 调用时 `plugin_not_installed` | 这个 agent 上没有这个插件：先安装 |
| 调用时 `plugin_disabled` | 插件已停用：曾通过 PATCH 设置 `enabled: false` |
| 调用时 `method_not_declared` | 这个方法不在清单的 `rpc:` 列表中：加上它，提高版本号，重新安装 |
| 插件返回 `capability_denied: fs.read` | 安装时没有授予 `fs.read`，或者路径不在清单允许的范围中 |

## 相关文档

- [AUTHORS.md](../../plugins/AUTHORS.md)：自己构建插件（英文）
- [SECURITY.md](SECURITY.md)：信任模型和沙箱的保证
- [主机](../hosts.md)：标签和批量操作（执行命令、升级、安装）
