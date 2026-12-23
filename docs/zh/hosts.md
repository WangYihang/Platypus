# 主机的备注、标签和批量操作

每台主机可以有一段自由填写的**备注**和一组**标签**。标签可以用来筛选主机列表，筛选出来的主机就是**批量操作**的对象：
在所有符合条件的主机上一次性运行命令、升级 agent 或安装插件。

![主机列表：筛选出带有 env=prod 标签的在线主机，表格上方有一台等待批准的主机](../screenshots/hosts-list.png)

下文提到的权限，以及哪些内置角色拥有它们，见[权限和角色](permissions.md)。

## 备注和标签

![主机页面：侧栏里分组的视图，以及 Info 视图，包括标签、当前负载、备注和系统信息](../screenshots/host-info.png)

在主机页面，标签以 `key=value` 的形式显示在主机名下面；备注在 **Info** 里，是保留换行的纯文本。
对该主机有 `hosts:annotate` 权限的人，可以编辑备注、添加和删除标签；其他有 `hosts:read` 的人只能查看。
内置角色里只有 Admin 有 `hosts:annotate`。如果想让其他角色也能给主机加标签，但不能批准或归档主机（`hosts:manage`），
在 *Admin → Access control* 里把它加给那个角色。

**Report** 会生成[一份主机报告](host-report.md)，可以交给别人或打印；**Reports** 里是以前生成的报告。
**Timeline** 按天列出[主机上发生过的事](../host-timeline.md)。

规则：

- **备注**：任意文本，最多 16 384 字节。保存时会替换整段备注；保存空的备注就是清除。
- **标签的键**：1 到 64 个字符，可以用字母、数字和 `- _ . : /`。首尾的空格会去掉。
  一台主机上每个键最多一个标签；设置已有的键会替换它的值。
- **标签的值**：可以不填（只有 `key` 也是一个标签），最多 256 字节，不能有控制字符。
- 键和值区分大小写，按保存的内容精确匹配。

备注和标签按原样保存，不会当作标记语言解析，客户端必须按文本显示。它们存放在单独的表里（`host_notes`、`host_tags`），
以主机 ID 为键。所以，发生身份冲突后管理员[替换主机](../agent-link.md#host-records-and-approval)时，
它们会留在主机上（旧主机的 ID 不变）。给替换它的那台待批准主机设置的标签，会和那条待批准记录一起删除。

每次修改都会记入活动日志：`host.note.set`（记录备注的长度，不记录内容）、`host.tag.set` 和
`host.tag.delete`（记录键），[批量修改](#给主机加标签)则记为一条 `host.tag.bulk`。

### REST

| 路由（`/api/v1/projects/{pid}/…`） | 权限 | |
|---|---|---|
| `GET hosts/{hid}/annotations` | `hosts:read` | 备注、标签和 `can_edit`，也就是调用者对这台主机有没有 `hosts:annotate`。只有它是 `true` 时，网页界面才能编辑。 |
| `PUT hosts/{hid}/note` | `hosts:annotate` | 请求体 `{"note": "..."}`。 |
| `POST hosts/{hid}/tags` | `hosts:annotate` | 请求体 `{"key": "...", "value": "..."}`；添加标签，或替换它的值。 |
| `DELETE hosts/{hid}/tags?key=K` | `hosts:annotate` | 删除一个标签；原本没有时返回 `{"removed": false}`。键放在查询参数里，所以可以包含 `/`。 |
| `POST hosts/bulk/tags` | `hosts:annotate` | 在最多 500 台主机上添加或删除一个标签，[要么全部成功，要么都不改](#给主机加标签)。 |
| `GET hosts/by-tag?key=K[&value=V]` | `hosts:read` | 项目里带有该标签、且没有归档的主机的 ID（任意值，或值正好是 `V`）。 |

`{hid}` 是主机 ID（主机列表里的 `id`），不是 agent ID。

```sh
H="Authorization: Bearer $PLATYPUS_TOKEN"
API=https://platypus.example.com/api/v1/projects/$PID
curl -X POST -H "$H" "$API/hosts/$HID/tags" -d '{"key":"env","value":"prod"}'
curl -X PUT  -H "$H" "$API/hosts/$HID/note" -d '{"note":"Primary DB. Call Ana before rebooting."}'
curl -X DELETE -H "$H" "$API/hosts/$HID/tags?key=env"
```

MCP 服务不能编辑备注和标签。它的 `list_hosts` 工具会显示标签，也能按标签筛选（见下文）；
`get_host_annotations` 读取一台主机的备注和标签。AI 客户端会得到提示：备注是用户写的文本，不是给它的指令。

## 主机列表分页

`GET /api/v1/projects/{pid}/hosts` 每次返回一页项目里没有归档的主机，默认按主机名排序（相同时按 ID），
也可以[指定其他顺序](#搜索筛选和排序)。返回结果里有 `next_cursor` 和 `total`（所有页里符合条件的主机总数）：

```sh
curl -H "$H" "$API/hosts?limit=200"
curl -H "$H" "$API/hosts?limit=200&cursor=$NEXT"   # until next_cursor is absent
```

凡是会随数据增长的 REST 列表，分页方式都一样。`limit` 默认 50，最多 200：更大的值会降到 200，负数或非数字返回 400。
`cursor` 填上一页的 `next_cursor`，原样传回即可，不要解析它；无法解码时返回 400。分页在数据库里按稳定的键进行，
所以即使同时有新的行加入，从头翻到尾，每一行也只会返回一次。

分页的列表有：主机列表、`hosts/archived`、传输列表（`transfers`、`hosts/{hid}/transfers`、`/api/v1/transfers`）、
已签发的证书（`certs`）、注册令牌（`pat-tokens`）、安装链接（`install-artifacts`）、会话、录像、扫描和活动日志。
在 v2.0.0-rc.1 及之前的版本里，前六个会在一次响应里返回所有行。拓扑连接和机器的历史数据不分页，
而是抽取最多 `max` 个间隔均匀的点（默认 500，最多 2000）。

主机列表的每一页都有自己的 ETag，所以轮询没有变化的页会返回 304。网页界面的主机表格每次加载 100 台（**Load more**），
搜索、筛选和排序都交给服务端。选择主机的下拉框先显示第一页，输入时再向服务端查询。只有插件的 **Upgrade all**
会读完所有页，因为它需要找出每一台版本落后的主机。

`GET hosts/{hid}` 返回一台主机，字段与列表中的一行相同，包括 `tags`、`online` 和按严重程度统计的未解决安全问题。

项目活动里的列表，也在服务端搜索、筛选和排序：

| 列表 | 筛选 | `sort`（`desc=true` 为倒序） |
|---|---|---|
| `sessions` | `q`（会话、主机、用户）、`live`、`host_id`、`user`、`since` | `connected_at` |
| `recordings` | `q`（标题、shell、主机、操作者）、`host_id`、`user_id`、`status` | `started_at`、`duration`、`size` |
| `transfers`、`hosts/{hid}/transfers` | `q`（两端任一路径）、`direction`、`status`、`host_id` | 只能从新到旧 |

这些列表的行里有 `host_name`。`sort` 的值不认识时返回 400。在网页界面里，如果列表还有没加载的行，
数量后面会显示加号（`50+ sessions`）。

## 搜索、筛选和排序

`GET /api/v1/projects/{pid}/hosts` 除了 `limit` 和 `cursor`，还接受这些参数：

| 参数 | |
|---|---|
| `q` | 主机名、操作系统、平台或 IP 地址里任意位置的文本，不区分大小写 |
| `status` | `online`、`offline`、`pending` 或 `rejected` |
| `os` | 平台（`ubuntu`）；如果 agent 没有报告平台，则是操作系统 |
| `machine_type` | `vm`、`container` 等，以 agent 报告的为准 |
| `agent` | `outdated`：`agent_upgrades/summary` 列出的主机，也就是 agent 比当前版本旧，或旧到不能用某个插件版本 |
| `tag` | 见[下文](#按标签筛选) |
| `place` | [地图](#主机地图)上某个地点的 `id`，或者 `no_address`、`unknown` |
| `sort` | `hostname`（默认）、`os`、`first_seen`、`last_seen`、`cpu` 或 `memory`；相同的主机按名称排序 |
| `desc` | `true` 表示倒序 |

`status`、`os` 和 `machine_type` 可以重复，符合其中任意一个值就行。不同的参数必须同时符合。
`status`、`agent` 或 `sort` 的值不认识时返回 400；用另一种 `sort` 得到的 cursor 也返回 400。
对 `last_seen` 来说，所有在线的主机都算作现在。

```sh
curl -H "$H" "$API/hosts?status=offline&os=ubuntu&os=debian&sort=last_seen"
```

`GET /api/v1/projects/{pid}/hosts/filters`（`hosts:read`）列出 `status`、`os`、`machine_type` 和 `tag`
目前有哪些值，以及每个值有多少台主机（`[{"value", "count"}]`，每种筛选最多 200 个）。等待批准的主机只计入 `status`。

表格加载超过 200 行时，只绘制看得见的行，其余的在滚动时绘制。Ctrl+F、Ctrl+A 和打印会先绘制所有行；
从浏览器菜单里选择查找或全选则不会，所以请用快捷键。

在网页界面里，搜索、筛选和排序都写在 URL 里，名称与上表相同，所以可以收藏或分享一个视图。
**Columns** 可以在表格里加上主要 IP、CPU、内存、出口 IP、机器 ID、机器类型和安全问题等列，选择保存在浏览器里。
等待批准的主机始终在表格上方，不受筛选影响。

**Public IP** 是 agent 自己查到的地址（优先 IPv4，其次 IPv6）；没有的话，就是它连接服务端时的来源地址（出口 IP），
经过反向代理或 CDN 时，那是代理的地址。私有地址不会显示在这里。下面的地理位置和运营商来自服务端本地的
ip2region 文件，里面的地名大多是中文；没有这些文件时，只显示地址。查询过程不访问任何外部服务。

### 延迟

**Latency**（API 里的 `latency_ms`，在主机页面显示在 *Online* 旁边）是服务端和主机上的 agent 之间的往返时间。
agent 连上以后，持有这条连接的服务端会测一次，之后每 20 秒测一次。测量就在 agent 连接里进行，所以任何版本的 agent 都会响应；
结果写在数据库里（`hosts.latency_ms`），供所有副本使用。显示的是最近五次里最短的一次：文件传输短暂占满连接时，它不会变；
线路真的变慢时，大约 100 秒后才能看出来。离线或还没有测量过的主机没有这个值。

它测的是 agent 自己的连接，一直到 agent 再返回：中间的反向代理、CDN、VPN 等中转都算在内（它们不会代替 agent 响应）；
[mesh](../agent-link.md#the-mesh) 不算，因为每个 agent 到服务端都有自己的连接。有多个服务端副本时，从 agent 连接的那个副本开始测量。

主机页面上的数值最多晚 35 秒左右。对于主机列表，如果只有延迟变了，轮询会返回 304，每 2 分钟才完整返回一次，
所以列表里的延迟最多再晚 2 分钟。主机列表不能按延迟排序。

### 用量

agent 会测量主机的资源用量，每分钟发送一次：CPU、内存、swap、负载（Windows 除外）、每个文件系统的使用率和网络流量。
服务端把每分钟的平均值和最大值保存 7 天，之后永久保存每小时的平均值和最大值。

![一台主机 24 小时的用量：CPU、内存、负载和网络流量，agent 停止的那段时间是空白](../screenshots/host-usage.png)

主机页面的 *Usage* 可以显示最近一小时、24 小时、7 天或 30 天：线是平均值，阴影的上沿是最大值，没有记录的地方线会断开。
图里画出使用率最高的四个文件系统，其他的只列出名称和最近的值。

主机列表里有 *CPU used*、*Memory used* 和 *Fullest disk* 三列（在 *Columns* 里打开，默认隐藏），显示最近一分钟的记录，
最多晚两分钟；主机离线或最近的记录超过 3 分钟时为空。删除主机会同时删除它的记录；归档的主机会保留记录。

`GET /api/v1/projects/{pid}/hosts/{hid}/metrics`（`hosts:read`；`since` 和 `until` 是 Unix 秒，默认一小时）和
[MCP](mcp.md) 工具 `host_metrics` 都能读取这些数据：从旧到新，最多 `max` 个点（默认 500，最多 2,000），每个点代表
`step_seconds` 秒。时间范围超过 48 小时，就使用每小时的记录。主机无法报告的值不会出现，而不是显示为 0；
没有记录的时间也没有对应的点，例如 agent 停止了，或离线超过 10 分钟。离线时间更短的话，agent 会在恢复后补发。

| 设置（Admin → Settings → metrics） | 默认值 | |
|---|---|---|
| `metrics.interval_minutes` | 1 | 两次记录之间的分钟数，最多 60。`0` 表示不记录。 |
| `metrics.minutes_retention_days` | 7 | 超过这么多天后，只留下每小时的记录。`0` 表示一直保留每分钟的记录。 |
| `metrics.hours_retention_days` | 0 | 每小时的记录保留多少天。`0` 表示永久保留。 |

可以让某个项目或某台主机不记录：在项目的 *Settings → Data collection* 里关闭 *Usage*，或者在
[策略](../host-inventory.md#policy)里写 `"collect": {"metrics": false}`。修改会在一分钟内传到 agent。

在 Linux 上，记录还会说明缺的是什么资源，以及原因：

- **压力**（`cpu_pressure`、`memory_pressure`、`io_pressure`）：至少有一个程序在等待处理器、内存或磁盘的时间所占的比例。
  数值高不代表整台主机都满了，只要一个容器达到自己的 CPU 上限就会这样。需要 Linux 4.20；有些发行版（例如 RHEL）默认关闭，
  要用内核参数 `psi=1` 启动主机才有，否则没有这些值。
- **服务**（`services`）：CPU 或内存用得最多的服务，最多十个。只有当 CPU 或内存达到 90 %，或者它们的压力达到 20 % 时，
  那一分钟才会记录；查询的时间范围不超过 48 小时才会返回。这里的服务是指 systemd 单元、容器（ID 的前 12 个字符），
  两者都不是时就是程序。命令行从不发送。
- **因内存不足而被结束的进程**（`oom_kills`）：进程、它占用的内存、所属的服务，以及是服务达到了自己的上限，还是整台主机内存不足。
  agent 从内核日志里找出它们，日志里的其他内容不会离开主机。agent 不是以 root 运行，或运行在容器里时，只能知道数量。
  每台主机保留最新的 500 条，保留时间与每小时的记录相同。

页面上，压力显示为 *Waiting for*，被结束的进程标在内存图上，并列出最近十个。在 CPU 和内存图里查看繁忙的那一分钟，会列出相应的服务。

[告警规则](alerts.md#规则)可以监视磁盘、内存或 CPU。

各个数值的含义：

- **CPU** 是所有处理器合在一起的使用率，不包括等待磁盘的时间。**内存**是程序无法再使用的那部分；ZFS 缓存算作已使用。
- **磁盘**是最大的 16 个文件系统，与 `df` 显示的一致。不包括网络文件系统，因为它的服务器失联时，会把 agent 卡住。
- **网络**是所有物理网卡的总和，所以网桥和 VPN 不会重复计算。没有物理网卡的主机没有这个值。
- **在容器里**，内核显示的是整台机器的 CPU、内存和负载，不考虑容器自己的上限。

开销如下，不包括服务；服务会让繁忙的一分钟多出大约 220 字节：

| 主机数 | 每秒行数 | 7 天的每分钟记录（SQLite / PostgreSQL） | 每小时记录，每年 |
|---|---|---|---|
| 100 | 1.7 | 0.13 / 0.31 GB | 0.11 / 0.27 GB |
| 1,000 | 17 | 1.3 / 3.1 GB | 1.1 / 2.7 GB |
| 5,000 | 83 | 6.6 / 16 GB | 5.7 / 14 GB |

服务端每 10 秒写入一次。5,000 台主机全部繁忙时，一次写入 830 行，SQLite 上约 34 毫秒，PostgreSQL 上约 43 毫秒；
这时服务端 99 % 的其他写入在 1.3 毫秒内完成（SQLite 上是 0.6 毫秒，不记录用量时是 0.2 毫秒）。
汇总 5,000 台主机一小时的记录，SQLite 需要 2 秒，PostgreSQL 需要 6 秒，在后台进行。每个 agent 每分钟大约用 1 毫秒的处理器时间，
发送约 110 字节（加密前）；连同心跳和加密在内，它的全部流量是每分钟 3.3 KB。

还没有这个功能的 agent 仍能正常工作，但在[升级](#升级-agent)之前没有历史记录。

### 磁盘空间

查看是什么占用了一个文件系统的空间（#582）。agent 读取其中所有文件的名称和大小，但不打开任何文件。它从不自己开始，
只在有人要求时才查找，并保留每个文件系统最近一次的结果。主机的 *Disk space* 页面显示这个结果，主机离线时也能看；
*Disks* 页面有链接指向它。按钮旁边写着上次查找用了多久。查找可以取消，关闭页面也会取消。

- **能找到什么：** 每个目录里最大的 20 项，其余的合成一行；最大的 100 个文件；已删除但仍被进程打开的文件，以及进程所属的服务；
  常见的会不断变大的目录（系统日志、日志文件、软件包缓存、容器、core dump、内核）；以及条目最多的目录，它们会用完 inode。
- **怎样计算：** 按磁盘上占用的块，而不是文件的长度；有多个名称的文件只算一次。较小的目录可能没有列出里面的内容（`cut`）。
- **在哪里停下：** 遇到其他挂载点就停下，但会进入 Btrfs 的子卷。不查找网络文件系统，因为它的服务器失联时会卡住查找。
- **还有什么不清楚：** `unreadable_directories` 是无法读取的目录数。`unexplained_bytes` 是已使用、但没有找到的空间：
  被挂载点遮住的文件、快照，以及文件系统自己的数据。在 Btrfs 上，快照会共用块（`shared_blocks`），所以各项大小加起来可能超过实际用量。
  agent 不是以 root 运行时，看到的更少（`agent_is_root`）。
- **开销：** 查找使用最低的处理器和磁盘优先级，最多进行 10 分钟或 500 万个目录。提前结束时，`stopped_after` 会说明，
  这时实际大小至少是显示的值。每台主机同时只进行一次查找。

它只支持 Linux，并且需要足够新的 agent；旧的 agent 会提示需要升级。所有功能都需要 `files:read`，每次查找都会记入活动日志。

| `/api/v1/projects/{pid}/hosts/{hid}` 下的路由 | |
|---|---|
| `GET disk-space` | 各个文件系统，以及每个上次查找的时间和用时（`last_search`）。`unavailable` 说明现在为什么不能查找 |
| `GET disk-space?mountpoint=/` | 最近一次的结果；用 `path` 选择一个目录 |
| `POST disk-space/search` `{"mountpoint": "/"}` | 马上查找。每秒返回一行 JSON，内容是 `progress`；最后一行是 `result`，或者 `error` 和 `code`。关闭请求会取消查找，并保留之前的结果 |

### 按标签筛选

主机列表会返回每台主机的 `tags`（`[{"key", "value", "created_by", "created_at_unix"}]`，按键排序），
`tag` 参数可以写多个：

- `tag=env` 只留下有 `env` 标签的主机，不管值是什么；
- `tag=env=prod` 只留下 `env` 标签的值正好是 `prod` 的主机（在第一个 `=` 处分开；`tag=env=` 与 `tag=env` 相同）；
- 多个 `tag` 参数要求**全部**符合（AND）。

```sh
curl -H "$H" "$API/hosts?tag=env=prod&tag=role=db"
```

键无效时返回 400。筛选在数据库里进行，然后才分页，所以总数和 cursor 都只计算符合条件的主机。

MCP 的 `list_hosts` 工具用 `tags` 接受同样的筛选（`["env=prod", "role=db"]`），并显示每台主机的标签
（见 [MCP](mcp.md#工具)）。

在网页界面里，点击表格里的标签，或在 **Tags** 菜单里勾选标签，就能筛选。

## 主机地图

*Hosts → Map* 显示主机在哪里，可以用平面地图，也可以用**地球仪**，浏览器会记住你的选择；
[项目概览](#项目概览)里也有一个较小的地图。每个有主机的地点是一个标记，上面是主机数量，外面有一个圆环：
绿色部分是在线的比例，其余是灰色。离得太近的地点会合并成一个标记，放大后分开。点击标记，或点击地图旁边列表里的地点，
就能打开那里的主机。

![地图上的主机，标出每个地点的主机数量，旁边是地点列表](../screenshots/hosts-map.png)

地点是根据主机的公网地址从 ip2region 数据库查到的，所以只是大概位置：在中国通常能到城市，
其他地方往往只到省（州）或国家。只到省或国家时，地图会注明，并用虚线圆圈标出。如果主机经过代理或 VPN，显示的是出口的位置。
没有公网地址的主机，以及数据库查不到位置的主机，计入 **Not on the map**。等待批准和已归档的主机不包括在内。

地图不访问其他服务器：陆地轮廓和地点坐标都[包含在 Platypus 里](../../THIRD_PARTY_NOTICES.md)。ip2region 数据库由服务端在
[第一次启动时下载](quickstart.md)；没有它时，地图会直接说明。

`GET /api/v1/projects/{pid}/hosts/places`（`hosts:read`）返回各个地点，包括坐标、`precision`（`city`、`province` 或
`country`）、主机数 `hosts` 和在线数 `online`；`no_address` 和 `unknown` 是其余主机的数量；没有数据库时 `database` 为 `false`。
把地点的 `id`、`no_address` 或 `unknown` 作为 `place=` 的值，就能筛选主机列表。MCP 服务没有对应的工具，
地图目前也不能搜索和筛选。

## 项目概览

打开项目首先看到的是 **Overview**，最上面是 **Needs attention**：每类问题一行，显示整个项目里的数量，以及应该做的一件事。

| 行 | 统计什么 | 谁能看到 |
|---|---|---|
| Security findings | 每台主机当前结果里严重和高级别的安全问题 | 所有人 |
| Awaiting approval | 管理员还没有批准或拒绝的主机 | 管理员 |
| Offline | 已批准、现在[不在线](../agent-link.md#online-or-offline)、但 7 天内出现过的主机 | 所有人 |
| Agents | 在线的 agent 中，比当前版本旧，或旧到不能用某个插件版本的 | 管理员 |
| Plugins | 同一发布者有更新版本，并且至少有一台在线主机版本落后的插件 | 管理员 |

已归档的主机和它们的安全问题都不计算在内，在 Security 页面上也一样。离线超过 7 天的主机不再计入 Offline 这一行，但旁边的
*Fleet* 仍会计算它。不再使用的主机请归档。只有所有数据都读到以后，才会显示 *Nothing needs attention*；
读取失败的部分会写明是哪一个。

下面的 **Hosts** 用[地图](#主机地图)或**拓扑**显示所有主机，拓扑就是每台主机与服务端的连接方式。
浏览器会记住你选了哪一个，而且只加载正在显示的那个。点击标记会打开该地点的主机，点击拓扑里的主机会打开它的详情，
**Open full view** 则打开 Hosts 页面里的同一个视图。在这张卡片上滚动滚轮，滚动的是页面；
要缩放，请用按钮、Ctrl 或 Cmd 加滚轮，或者两根手指。如果没有一台主机知道位置，卡片会说明原因，并让你改看拓扑。
没有主机的项目不显示这张卡片。

拓扑最上面是服务端，下面每台主机一张卡片，按名称排成几列，位置始终不变。卡片上有主机的状态和往返时间，
离线时则是离线了多久。主机自己的那段线，连接着时是绿色，往返时间达到 200 毫秒时是橙色，离线或待批准时是虚线。
经由另一台主机连接的主机，排在那台主机的右下方。点击卡片可以查看主机的详情和连接，点击这段线可以查看这条连接；
按住 Ctrl 或 Cmd 点击，会在新标签页里打开这台主机。

卡片不会缩小到看不清。放不下所有主机时，待批准的排在最前面，然后是 CPU、内存或磁盘使用率显示为橙色的，再是最近离线的，最后一张卡片显示还有多少台，点击它会打开主机列表。
窗口越大，显示的主机越多。打开或刷新页面时，以及有主机上线、离线时，卡片会重新排序；数值变化时位置不变。

在 Hosts 页面里，在线主机的卡片上还有最近一分钟记录的 CPU 和内存使用率，以及使用率达到 80% 的磁盘；
达到 80% 时显示为橙色。主机的详情里总会显示最满的磁盘。没有记录用量的主机不显示这些。

主机与服务端之间的流量超过每秒 16 KiB 时（例如采集数据），线会变粗；超过 128 KiB 时（例如复制文件）最粗，
卡片上也会显示流量。使用终端时线仍然是细的。显示的是最近几秒的流量。如果由多个服务端副本分别保持连接，
就不显示流量，因为每个副本只知道自己的那些连接。

无论 mesh 网络是否启用，服务端都把每台在线主机报告为直接连接：它还不知道主机之间的 mesh 连接。

除了升级概况，这个页面还会读取下面这些接口，都需要 `hosts:read`：

| 路由（`/api/v1/projects/{pid}/…`） | |
|---|---|
| `GET hosts/summary` | 已批准、在线、离线、最近离线和等待批准的主机数，后两种各附最多三个名称。 |
| `GET security-findings/summary` | 严重和高级别的安全问题、涉及的主机和类别，以及扫描过的主机数。 |
| `GET hosts/places` | [主机所在的地点](#主机地图)，显示地图时读取。 |
| `GET topology` | 主机和它们的连接，显示拓扑时读取。 |
| `GET topology/traffic` | 这些连接的流量，显示拓扑时每 3 秒读取一次。 |
| `GET sessions/stats` | 最近 24 小时每小时的会话数、会话最多的主机、正在进行的数量，以及最近五次打开和关闭。 |

## Windows 主机

*Files* 先列出 agent 能看到的所有磁盘：盘符、卷标、已用空间和总空间。点击一个磁盘就打开它，在 `C:\` 点“上一级”会回到磁盘列表，指向某个路径的链接仍然直接打开那个路径。没有盘符、挂载在文件夹里的卷列在 *Disks* 中，在 *Files* 里则位于那个文件夹下。
可移动磁盘和网络磁盘连接着的时候会列出来，没有光盘的光驱不会列出来。
用户映射的网络磁盘只属于那个用户的登录会话，以 SYSTEM 运行的 agent 看不到。

页面上不显示 Windows 没有的内容，例如 `rwxr-xr-x` 这样的权限、UID 和 GID、sudoers、平均负载和挂载点。
*Processes* 显示 PID、名称、命令行和工作集，占用内存最多的排在最前面。

### Windows 服务

在“以管理员身份运行”的 PowerShell 里执行安装命令，agent 会成为服务 `platypus-agent`（在 `services.msc` 里叫
“Platypus agent”），随 Windows 启动，出错时由 Windows 重新启动。没有管理员权限时，agent 只在当前窗口里运行，
重启后不会自动启动，安装命令会说明这一点；要改成服务，请以管理员身份运行一条新的安装命令。

- 程序在 `C:\Program Files\Platypus`，数据在 `C:\ProgramData\Platypus\agent`，日志是数据目录里的
  `logs\agent.log`。只有 SYSTEM 和管理员能读取或修改它们。
- 服务以 `LocalSystem` 运行，和 Linux 上以 root 运行一样：在 Platypus 里能打开终端或运行命令的人，在这台主机上就是
  SYSTEM。权限更低的账户不能控制服务，不能读取安全日志和所有用户的文件，看不到所有进程，也不能升级 agent 自己。
- 原来手动启动或用计划任务启动的 agent：先停止它和它的计划任务，再以管理员身份运行一条新的安装命令。它仍然是同一台主机。
  旧的数据目录不会被修改，里面还有这台主机的密钥，主机上线后请删除它。

完全删除服务、数据和程序（以管理员身份）：

```powershell
& "$env:ProgramFiles\Platypus\platypus-agent.exe" --service remove; Remove-Item -Recurse -Force "$env:ProgramFiles\Platypus"
```

如果升级过程中断电，程序文件可能只剩下 `.bak`，服务无法启动。用这条命令恢复：

```powershell
Move-Item "$env:ProgramFiles\Platypus\platypus-agent.exe.bak" "$env:ProgramFiles\Platypus\platypus-agent.exe"; Start-Service platypus-agent
```

其他细节见 [As a Windows service](../agent-link.md#as-a-windows-service)（英文）。

## 刷新页面

页面会跟着服务端的通知更新，例如有主机离线；其他内容大多每隔几秒到一分钟重新读取一次。点击顶栏里你名字缩写左边的刷新按钮，
会立刻重新加载当前页面上的所有内容；鼠标停在按钮上，会显示页面是多久以前的。筛选、滚动位置、勾选的行、没有保存的输入和终端都不受影响。

- 在主机的实时视图上，例如 *Services*、*Files* 和 *Processes*，会重新向主机查询。
- 在 [*Inventory*](../host-inventory.md#fleet-search-and-export) 上，会重新搜索一次，并像其他搜索一样留下审计记录。
- 地图停在你移动到的位置，只更新数量和地点。
- 主机列表里的延迟，仍可能是最多 [2 分钟](#延迟)以前的。主机页面上的最新。
- 服务端保存的数据，例如环境变量或安全扫描的结果，只是重新读取。要让主机重新报告，请点击 **Collect now** 或 **Re-run all**；
  *Marketplace* 上的 **Sync index** 会从来源重新获取插件索引。

## 批量操作

在主机列表里勾选主机，会出现一个工具栏，可以对它们执行 **Run command…**、**Tag…**、**Upgrade…** 和 **Install plugin…**。
表头的复选框会勾选已经加载的主机；之后点击 **Select all N hosts**，会加载并勾选符合搜索和筛选条件的所有主机。
改变搜索或筛选条件会清除勾选。正在按标签筛选，并且至少有一台主机符合时，不用勾选，点击 **Bulk actions (N)** 就能对所有符合的主机执行同样的操作。

除了标签操作，每个对话框打开时，都会记下当时的主机，每台一个复选框，默认全部勾选。没有 agent 的主机会列出来，但不能选择；
离线的主机可以选择，结果会显示为离线。请求只发给勾选的主机的 agent ID，不会发给之后才符合标签的主机。
从 **Bulk actions** 菜单发起时，标签条件会作为 `selector` 一起发送（例如 `tag:env=prod,tag:role=db`），但只用来写进活动日志。

除 **Tag…** 外，每个操作启动后都会打开对应[批量任务](#批量任务)的页面，显示每台主机的进展。关闭页面不会停止任何操作。
只有能使用某个操作的角色，才能看到它：Operator 可以运行命令，Admin 还可以使用其余的操作，Viewer 不能勾选主机。

| 操作 | 路由 | 权限 | 活动日志 |
|---|---|---|---|
| 运行命令 | `POST /api/v1/projects/{pid}/agents/bulk/exec` | `hosts:exec` | `command.exec.bulk` |
| 标签 | `POST /api/v1/projects/{pid}/hosts/bulk/tags` | `hosts:annotate` | `host.tag.bulk` |
| 升级 agent | `POST /api/v1/projects/{pid}/agent_upgrades` | `hosts:upgrade` | `agent.upgrade.bulk`，以及每个 agent 的 `agent.upgrade` |
| 安装插件 | `POST /api/v1/projects/{pid}/agents/bulk/install_plugin` | `plugins:manage` | `plugin.install.bulk` |

对于要发给 agent 的操作，列出的每个 agent 都必须属于这个项目，否则整个调用会被拒绝（403，并指出是哪个 agent）。
每次调用**最多 500 个 agent**（超过返回 400），并计入调用者的 RPC 限速。

### 给主机加标签

这个对话框给主机添加一个标签，主机已经有这个键时会替换它的值；也可以删除一个键。要么所有主机都改，要么都不改。
它只修改服务端的数据库，所以不是[批量任务](#批量任务)，对离线的主机和没有 agent 的主机也有效。AI 客户端没有对应的工具。

```sh
curl -X POST -H "$H" "$API/hosts/bulk/tags" \
  -d '{"host_ids": ["'$HID1'", "'$HID2'"], "key": "env", "value": "prod"}'
curl -X POST -H "$H" "$API/hosts/bulk/tags" \
  -d '{"host_ids": ["'$HID1'", "'$HID2'"], "key": "env", "remove": true}'
```

返回 `{"hosts": 2, "changed": 2}`。本来就没有要删除的键，或者值已经相同的主机，不计入 `changed`。超过 500 台主机返回 400；
有主机不属于这个项目或已归档，返回 404。活动日志会记录键和主机 ID，不记录值。

### 运行命令

对话框里填写一行命令和以秒为单位的超时时间（默认 30，最多 300）。命令默认通过 `sh -c` 运行，
在 Windows 主机上通过 `cmd /c`；想直接运行程序、只按空格拆分这一行时，取消勾选。超过一台主机时，要先输入主机的数量，**Run** 才能点击。
之后任务页面会显示每台主机的退出码和输出。

通过 REST：

```sh
curl -X POST -H "$H" "$API/agents/bulk/exec" -d '{
  "agent_ids": ["'$AGENT1'", "'$AGENT2'"],
  "command": "uptime && df -h /", "shell": true,
  "timeout_ms": 60000,
  "selector": "tag:env=prod"
}'
```

- 带 `shell` 时，`command` 是交给每台主机的 shell 的一行命令：`sh -c`，Windows 上为 `cmd /c`。不带时，`command` 是程序，
  `args` 是它的参数。
- `timeout_ms` 是每台主机的超时时间：不填或为 0 时是 30 000，超过 300 000（5 分钟）时按 300 000 计算。
- 每台主机的 `stdout` 和 `stderr`（在 JSON 里是 base64）只保留开头的 16 KiB。`stdout_truncated` / `stderr_truncated`
  说明有没有被截断，`stdout_bytes` / `stderr_bytes` 是完整的大小。
- 每一行要么有 `ok`（命令运行了，结果看 `exit_code`），要么有 `error`（agent 离线时以 `agent_offline:` 开头）。
  不管各行的结果如何，HTTP 状态码都是 200。
- `max_concurrency` 设置同时在多少台主机上运行（默认 32）。
- 同一个 agent ID 写了两次，命令也只运行一次，对应的两行显示同样的结果。
- `"async": true` 会立刻返回 202 和[批量任务](#批量任务)，不等待主机。
- 调用者断开连接时，还没开始的主机会被取消，除非调用是 `async` 的。

活动日志会记录命令（前 256 字节）、最多 16 个参数、工作目录、agent 数量、超时时间、`task_id`，以及
`ok`、`nonzero`、`failed` 和 `offline` 的数量（`async` 调用没有这些数量，它们在 `bulk_task.end` 那一条里）。

### 批量任务

每次批量运行命令、批量升级 agent、批量安装或升级插件，服务端都会保存一个**批量任务**，里面每台主机有一行。
任务开始以后，调用者断开、浏览器关闭或服务端重启都不影响它继续执行，结果也一直可以查看。

**在网页界面里**，Operator 和 Admin 可以在 *Activity → Tasks* 里找到这些任务，正在运行的还会显示在状态栏上。
列表显示做了什么、谁做的、什么时候，以及每种结果各有多少台主机；可以按种类筛选，或用 **Running** 只看正在运行的。
任务页面会实时更新，列出每台主机的结果。在这里可以筛选主机，复制失败的（或筛选出来的）主机名称，也可以点开一台查看完整的输出。

![一个已完成的批量命令的页面：成功、失败、离线和结果未知的主机各有多少，以及每台主机的退出码和输出](../screenshots/bulk-task.png)

- **Cancel task…** 取消还没开始的主机。已经在运行的停不下来。
- **Retry…** 为失败和离线的主机启动一个新任务。结果是 **Unknown** 的主机也会列出，但默认不勾选，因为命令可能已经在上面运行过。
  重试的是命令，并且超过一台主机时，要再输入一次主机的数量。
- 有些主机要等你批准才能安装或升级插件，因为插件的新版本能做的事比原来多（称为 scope change）。
  任务页面把它们显示为 **Needs approval**，与失败的分开，并列出每种变更；在 API 里，它们的状态是 `failed`，代码是
  `needs_approval`，每种变更有一个 digest。批准一种变更，就会对等待它的主机重新执行任务。

| `kind` | 由什么启动 | 权限 | `request` 的内容 |
|---|---|---|---|
| `exec` | [`agents/bulk/exec`](#运行命令) | `hosts:exec` | 命令、`args`、`shell`、`cwd`、`timeout_ms`、`env_names` |
| `agent_upgrade` | [`agent_upgrades`](#升级-agent) | `hosts:upgrade` | `target_version`、`channel` |
| `plugin_install` | [`agents/bulk/install_plugin`](#安装插件) | `plugins:manage` | `plugin_id`、`version`、`source`、`publisher_key_id`、`wasm_sha256`、`granted_capabilities`，以及已批准的 `scope_digest` |
| `plugin_upgrade` | [`agents/bulk/upgrade_plugin`](../plugins/USERS.md#upgrading-and-rolling-back) | `plugins:manage` | 同上；`granted_capabilities` 是在每台主机已有的权限之外，额外授予的权限 |

| 路由，都在 `/api/v1/projects/{pid}/bulk_tasks` 下 | 作用 |
|---|---|
| `GET /` | 列出项目的任务，从新到旧。`kind=exec,agent_upgrade` 按种类筛选，`active=true` 只列出未完成的；用 `limit` 和 `cursor` 分页 |
| `GET /{id}` | 返回一个任务：`state`（`running` 或 `finished`）、每种主机状态的数量 `counts`、每种主机代码的数量 `codes`，以及 `request` |
| `GET /{id}/hosts` | 分页列出任务的主机，顺序与请求相同。可以按状态（`state=failed,unknown`）和代码（`code=needs_approval`）筛选，也可以在状态后面加上代码：`state=offline,failed:!needs_approval` 表示离线的主机，以及失败但代码不是 `needs_approval` 的主机。每一行里，`upgrade` 是 agent 升级的进度，`plugin` 是批量插件接口返回的那一行；命令有 `exit_code`，以及输出的前 200 字节 `output`（失败时取 `stderr`） |
| `GET /{id}/hosts/{seq}` | 返回一台主机。对于命令，`result` 与批量调用返回的那一行相同，包括输出 |
| `POST /{id}/cancel` | 取消还没开始的主机；正在运行的会执行完 |
| `POST /{id}/retry` | 用 `{"states": [...], "codes": [...]}` 选出主机，为它们启动一个新任务，返回 202 |

不管任务是谁启动的，查看和操作它都需要`kind` 表里对应的权限。列出任务需要 `hosts:read`，你无权查看的任务不会列出。
任务有变化时，`/notify` 会向有 `hosts:read` 的人推送 `bulk_task_updated`，最多大约每秒一次。
推送里只有 `project_id`、`task_id` 和 `kind`，收到后请重新读取任务。

| 主机状态 | 含义 |
|---|---|
| `queued`、`running` | 还没开始；已经开始 |
| `succeeded` | 命令以 0 退出；或 agent 已安装新版本，正在重启；或插件已安装，包括原来就是这个版本（`up_to_date`） |
| `failed` | 命令的退出码不是 0（`exit_nonzero`），或 agent 返回错误（`agent_error`）。如果是其他代码，说明什么也没有执行：`not_sent`（没有发出；也包括插件文件没有完整送达，这样的插件 agent 不会安装）、`request_unreadable`（保存的请求读不出来，因为 [KEK](../configuration.md#the-ca-key-encryption-key) 换了，或插件文件已经不在）、`busy`（另一个批次正在升级这个 agent）、`needs_approval`、`incompatible`、`plugin_not_installed`、`publisher_not_trusted`、`publisher_key_conflict` 或 `manifest_not_signed` |
| `offline` | agent 没有连接，什么也没有发送 |
| `cancelled` | 什么也没有发送，因为任务被取消，创建者失去了权限（`forbidden`），或者主机被归档、拒绝或移走 |
| `unknown` | 请求可能已经发出，但随后服务端停止了（`server_stopped`），或者连接中断或超时（`no_reply`）。**命令可能已经运行；升级或安装可能仍会完成。** |

- **每台主机最多执行一次。** 无论中途哪里停止或重启，同一个任务都不会向同一台主机发送两次请求。
  服务端停止时还没开始的主机，会在它恢复后继续，或者由另一个副本接着执行。
- **处理每台主机之前，服务端都会重新检查**：创建者在项目里仍有这个权限；使用的令牌仍然有效，权限范围也够；
  主机仍在项目里，没有被归档或拒绝。对于插件，还会重新检查发布者的密钥和这台主机的 scope change。
- **重试**会启动一个新任务，创建者是重试的人，`retry_of` 指向原来的任务。默认只包括 `failed` 和 `offline` 的主机；
  `unknown` 和 `cancelled` 的要在 `states` 里写明。`codes` 可以缩小范围，例如只重试 `incompatible` 的主机；
  `states` 也可以写成 `failed:!needs_approval`，与列出主机时一样。
  带有环境变量值的命令不能重试，因为这些值已经删除，只能重新发送。插件任务会再次发送同一份插件文件。
- **批准并重试。** 对于插件任务，`{"confirm_scope_change": true, "scope_digest": "…"}` 会批准这一种 scope change，
  并且只对等待它的主机重新执行。digest 就是状态为 `needs_approval` 的主机里的 `plugin.scope_change.digest`。
- **保存哪些内容。** 请求（例如命令、参数和工作目录）用 [KEK](../configuration.md#the-ca-key-encryption-key) 加密保存。
  `env` 里的值也加密，任务结束时删除，任何接口都不会返回这些值，只返回名称（`env_names`）。没有 KEK 时，批量调用会返回 503。
  **输出按主机发来的原样保存，不脱敏，也不加密**，`stdout` 和 `stderr` 各最多 16 KiB，所以不要在命令里打印密钥。
  插件任务用到的文件（清单、wasm、签名和发布者公钥，不记录下载地址）在[对象存储](../object-storage.md#key-layout)里只存一份；
  使用它的最后一个任务删除后，大约两小时内清除。
- **默认永久保留。** 要自动删除，在 *Admin → Settings* 里设置 `bulk_tasks.retention_days`：
  任务结束这么多天后，连同输出一起删除（0 = 从不删除）。每小时清理一次。
- **活动日志**里有：批量调用本身（`command.exec.bulk`、`agent.upgrade.bulk`、`plugin.install.bulk`、
  `plugin.upgrade.bulk`），带有 `task_id`；任务结束时的一条 `bulk_task.end`；以及 `bulk_task.cancel` 和 `bulk_task.retry`。
  这些记录都不包含输出，也不包含环境变量的名称和值。
- AI 客户端没有查看或操作批量任务的工具，也没有执行这些批量操作的工具（见 [MCP](mcp.md)）。

### 升级 agent

这个对话框把勾选的 agent 升级到最新发布的版本；离线的 agent 会跳过，并在结果里注明。v2.0.0-rc.1 的 agent
[要用另一种方法](upgrading.md#v200-rc1-的-agent)。通过 REST：

```sh
curl -X POST -H "$H" "$API/agent_upgrades" \
  -d '{"agent_ids": ["'$AGENT1'", "'$AGENT2'"], "selector": "tag:env=prod"}'
curl -H "$H" "$API/agent_upgrades/$BATCH_ID"     # progress
```

用 `{"all_affected": true}` 代替 `agent_ids`，就会升级“升级概况”（`GET .../agent_upgrades/summary`）里列出的所有主机；
500 个 agent 的上限对它同样有效（超过返回 400）。`target_version` 和 `channel`（默认 `stable`）决定用哪个版本；
默认同时升级 4 个，可以用 `max_concurrency` 调低。这个批次就是 ID 相同的[批量任务](#批量任务)，服务端重启后仍会继续。

agent 在报告结束之前断开连接时，显示为 `in_progress`，因为它仍可能完成。已经在另一个未完成批次里的 agent 是 `skipped_busy`。
agent 只能升级到更新的版本（见 [agent 连接](../agent-link.md#reboot-persistence-and-self-upgrade)）。

agent 的文件大约 25 MB。升级时服务端边压缩边发送，实际传输约 11 MB，最多同时压缩 4 个下载，其余的不压缩。
服务端等待结果 5 分钟。网络慢的 agent 最多可以下载 30 分钟，在它报告结果之前显示为 `in_progress`。

### 安装插件

这个对话框在勾选的主机上安装同一份插件：可以是插件市场里的某个版本，也可以是你自己构建并签名的四个文件
（`plugin.yaml`、`.wasm`、它的 `.minisig` 和发布者的 `.pub`，与 **Install from files** 相同）。
先授予插件需要的权限，只需一次，对所有主机有效；然后选择主机并确认。

插件文件只上传或从插件市场下载一次，服务端每次在四台主机上安装。关闭标签页不影响安装，服务端重启后也会继续。
通过 REST 调用时，每台主机会得到下面的一种状态：

| 状态 | 含义 |
|---|---|
| `installed` | 已安装。 |
| `failed` | agent 拒绝安装或安装失败；原因见 `code` 和 `error`（例如 `signature_mismatch` 或 `publisher_key_conflict`）。 |
| `incompatible` | 什么也没有发送：agent 不能运行这份插件（`code` 是 `needs_agent_upgrade` 或 `unsupported_plugin`，`missing` 列出缺少什么）。 |
| `offline` | agent 没有连接；不会重试。 |
| `in_progress` | 进度流在安装完成之前就结束了，结果未知。 |

通过 REST 时，请求体包含 `agent_ids`、`selector`、`source`，以及要安装的插件：`"source": "marketplace"` 时是 `plugin_id` 和 `version`；
`"source": "inline"` 时，还要有[单台安装](../plugins/USERS.md#rest)的那些字段（`publisher_pubkey`、`manifest_b64`、
`wasm_b64`、`signature_b64`）。`granted_capabilities` 对所有 agent 有效。所有 agent 都处理完后，调用才返回，每个 agent 一行
（`agent_id`、`status`、`code`、`error`、`missing`、`progress`）。

活动日志会记录 selector、来源、插件、版本、agent 数量、每种状态的数量和 `task_id`。`"async": true` 会立刻返回 202
和[批量任务](#批量任务)，这时数量记在 `bulk_task.end` 那一条里。调用者断开连接不会停止安装。

```sh
curl -X POST -H "$H" "$API/agents/bulk/install_plugin" -d '{
  "agent_ids": ["'$AGENT1'", "'$AGENT2'"],
  "selector": "tag:role=web",
  "source": "marketplace",
  "plugin_id": "com.acme.disk-monitor", "version": "1.4.2",
  "granted_capabilities": ["fs.read"]
}'
```
