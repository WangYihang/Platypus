# 可观测性：指标、健康检查、日志、链路追踪和性能剖析

`platypus-server` 提供 Kubernetes 风格的健康检查、Prometheus 指标和 Go 的 pprof 剖析数据，写 JSON 日志（自己的，以及 agent 转发来的），
还可以通过 OpenTelemetry 导出链路和日志，并把持续性能剖析的数据推送到 Pyroscope。agent 也可以做这些事，需要自己开启。
链路追踪、OTLP 日志导出和剖析数据的推送，在服务端和 agent 上默认都是关闭的。

* [监听的端口](#监听的端口)、[健康检查](#健康检查)、[服务端指标](#服务端指标)、[agent 指标](#agent-指标)
* [日志](#日志)（agent 日志转发、标签、Loki、Promtail、Alloy、Fluent Bit、Vector、OTLP）
* [链路追踪](#链路追踪)（OpenTelemetry：Tempo、Jaeger，或任何 OTLP 后端）
* [性能剖析](#性能剖析)（pprof、Pyroscope、Grafana Alloy）

如果想要一套现成的、已经与服务端接好的本地组件（Prometheus、带仪表盘的 Grafana、Loki、Tempo 和 Pyroscope），见
[Docker Compose](deploy-compose.md#可观测性-profile) 的 `observability` profile；在 Kubernetes 上，见 Helm chart 的
[可观测性组件](deploy-kubernetes.md#可观测性)。仪表盘在 `deploy/grafana/dashboards` 里。

## 监听的端口

| 端口 | 地址 | 提供的内容 |
|---|---|---|
| 主端口（对外） | `--listen` | `/livez`、`/healthz`、`/readyz`（以及 API 和网页界面） |
| 运维端口（内部） | `--metrics-listen` / `PLATYPUS_METRICS_LISTEN`，默认 `127.0.0.1:9464` | `/metrics`、`/debug/pprof/`、`/livez`、`/healthz`、`/readyz` |

从指标可以看出主机的整体情况：agent 数量、插件使用情况和错误率。剖析数据会暴露代码路径、各处代码分配的内存和符号名。
所以两者都**不会**在对外的端口上提供。运维端口使用明文 HTTP，没有任何认证：

* 直接运行单个程序时，默认只监听环回地址。请在同一台机器上抓取，或者通过隧道。
* 在 Kubernetes 里，设置 `PLATYPUS_METRICS_LISTEN=0.0.0.0:9464`，并且只通过集群内的 Service（或 PodMonitor）开放这个端口。
  不要让它经过对外的 Ingress。
* 留空表示关闭运维端口：`--metrics-listen=`、`PLATYPUS_METRICS_LISTEN=`，或配置文件里的 `metrics-listen: ""`。
  写 `off` 也表示关闭，在哪里都可以用。

如果运维端口无法监听（例如端口已被占用），服务端会在启动时退出。

运维端口有自己的 `http.ServeMux`；它提供哪些 pprof 路径，见[性能剖析](#性能剖析)。

## 健康检查

所有健康检查都是 `GET` 请求，不需要认证，返回 `Content-Type: application/json` 和 `Cache-Control: no-store`。

### `/livez`（别名 `/healthz`）

进程在运行，并且能响应 HTTP。它不检查别的内容，所以数据库变慢不会导致 pod 重启。

```
200 {"status":"ok"}
```

### `/readyz`

执行下面所有检查，每项最多 2 秒：

| 检查 | 通过的条件 |
|---|---|
| `database` | 能 ping 通数据库 |
| `migrations` | `schema_migrations` 里的版本不比这个程序需要的旧；如果更新，其中的 contract 迁移还必须允许这个程序运行 |
| `data_dir` | 能在 `--data-dir` 里创建、写入并删除一个临时文件。结果缓存 5 秒，所以检查得再频繁，磁盘也不会有压力 |
| `objects` | 只有使用 `--objects-backend s3` 时才有：对存储桶里一个键的 `HEAD` 请求得到响应（对象存在或不存在都行）。缓存 10 秒。见[对象存储](object-storage.md) |

全部通过时返回 `200`：

```
200 {"status":"ok","checks":{"data_dir":{"status":"ok"},"database":{"status":"ok"},"migrations":{"status":"ok"}}}
```

有任何一项失败时返回 `503`。每个失败的检查都有简短的原因。原因里不会有路径、地址或驱动的错误信息，这些写在服务端日志的
`readyz.check_failed` 里（状态变化时才记录一次，恢复通过时记录 `readyz.check_recovered`）：

```
503 {"status":"fail","checks":{"data_dir":{"status":"fail","error":"data dir not writable"},"database":{"status":"ok"},"migrations":{"status":"ok"}}}
```

在 Kubernetes 里建议这样设置：`livenessProbe` 用 `/livez`，`readinessProbe` 用 `/readyz`（间隔 10 秒，超时 3 秒或更长）。

## 服务端指标

所有指标都来自单独的 registry，不使用客户端库的全局 registry。标签的取值数量有限：

* HTTP 路由用 gin 的路由模板（`/api/v1/projects/:pid/hosts`），不用实际的路径。没有匹配到路由的请求标为 `unmatched`。
* GET/HEAD/POST/PUT/PATCH/DELETE/OPTIONS 以外的 HTTP 方法标为 `other`。
* 结果和原因只会是固定的几个值。这些值连同 `other` 都会预先创建，初始为 0。
* 只有系统插件和插件市场目录里的插件，才会用自己的 ID 作为标签。最多有 256 个插件、每个插件 32 个方法有自己的标签，其余都是 `other`。
* 没有任何指标以主机、agent ID 或请求路径作为标签。

| 指标 | 类型 | 标签 | 含义 |
|---|---|---|---|
| `platypus_build_info` | gauge | `version`、`go_version` | 始终为 1，用来提供构建信息。 |
| `platypus_http_requests_total` | counter | `route`、`method`、`code` | 主端口处理的请求。 |
| `platypus_http_request_duration_seconds` | histogram | `route`、`method` | 请求的延迟。不统计协议升级（WebSocket，状态码 101）。 |
| `platypus_http_requests_in_flight` | gauge | | 正在处理的请求，包括打开的 WebSocket（agent 连接、终端）。 |
| `platypus_agents_connected` | gauge | | 与这个服务端保持连接的 agent。 |
| `platypus_agents_enrolled` | gauge | `os`、`agent_version` | 没有归档的主机。值转成小写。每个标签最常见的 16 个值单独列出，其余都是 `other`；没有值时是 `unknown`。 |
| `platypus_agent_link_connects_total` | counter | `result` = `ok`、`pending`、`rejected`、`denied`、`error`、`handshake_failed` | agent 尝试连接的次数，按服务端的答复分类（或 Noise 握手失败）。 |
| `platypus_agent_link_disconnects_total` | counter | `reason` = `peer_closed`、`server_closed`、`error` | 建立以后又断开的连接。 |
| `platypus_agent_link_displaced_total` | counter | | 被同一个 agent 的新连接取代的连接。 |
| `platypus_agent_rpc_calls_total` | counter | `rpc_method`、`result` = `ok`、`app_error`、`transport_error`、`agent_offline` | 服务端对 agent 的 RPC。`rpc_method` 是 RPC 的名称（`exec`、`list_dir`、`sys_info` 等，或 `plugin_call`）。 |
| `platypus_agent_rpc_duration_seconds` | histogram | `rpc_method` | RPC 的延迟。不统计 agent 离线时的调用。 |
| `platypus_plugin_calls_total` | counter | `plugin`、`method`、`result`（同上） | 发给 agent 的插件调用。插件返回错误时算作 `app_error`。 |
| `platypus_plugin_call_duration_seconds` | histogram | `plugin`、`method` | 插件调用的延迟。不统计 agent 离线时的调用。 |
| `platypus_resumable_jobs` | gauge | `state` = `running`、`paused`、`done`、`failed`、`cancelled` | 各种状态的可续传的插件任务，抓取时从数据库读取。 |
| `platypus_resumable_segments_total` | counter | `outcome` = `ok`、`agent_offline`、`plugin_error`、`transient_error`、`refused` | 执行过的任务分段。`refused` 表示 agent 需要升级。 |
| `platypus_resumable_jobs_failed_total` | counter | | 变为 `failed` 的任务。 |
| `platypus_db_schema_version` | gauge | | 已经执行到的数据库迁移版本。 |
| `platypus_db_file_size_bytes` | gauge | `file` = `db`、`wal` | SQLite 文件在磁盘上的大小。 |
| `platypus_log_ingest_lines_total` | counter | `level` = `debug`、`info`、`warn`、`error`；`source` = `agent`、`plugin` | 从 agent 接收的转发日志行数（见[日志](#日志)）。 |
| `platypus_log_ingest_bytes_total` | counter | | 接收的转发日志在网络上的字节数。 |
| `platypus_log_ingest_dropped_total` | counter | `reason` = `rate_limited`、`below_level`、`batch_too_large` | 服务端丢弃的转发日志：超过单个 agent 的行数或字节数限制，低于项目的转发级别，或者所在的批次太大。 |
| `platypus_log_ingest_truncated_total` | counter | | 因为超过长度限制而被服务端截短的转发日志。 |
| `platypus_log_ingest_streams` | gauge | | 正在转发日志的 agent。 |
| `platypus_agent_logs_dropped_total` | counter | `reason` = `buffer_full`、`rate_limited` | agent 报告没能转发的日志行数，所有 agent 合计。 |
| `platypus_agent_logs_truncated_total` | counter | | agent 报告截短的日志行数，所有 agent 合计。 |
| `platypus_objects_operations_total` | counter | `backend` = `local`、`s3`；`op` = `put`、`get`、`stat`、`delete`、`list`；`result` = `ok`、`not_found`、`error` | [对象存储](object-storage.md)的操作次数。 |
| `platypus_objects_operation_duration_seconds` | histogram | `backend`、`op` | 对象存储的延迟。`get` 的耗时一直算到内容读完并关闭。 |
| `platypus_objects_bytes_total` | counter | `backend`、`op` = `put`、`get` | 写入对象存储和从中读取的字节数。 |
| `platypus_cluster_replica_info` | gauge | `replica` | 使用 `--cluster` 时始终为 1，用来提供副本 ID（见[多副本设计](../design/multi-replica.md#observability)）。 |
| `platypus_cluster_leader` | gauge | | 这个副本是主副本、负责执行只能有一份的后台任务时为 1。 |
| `platypus_cluster_leader_changes_total` | counter | | 这个副本成为主副本或不再是主副本的次数。 |
| `platypus_cluster_forwarded_streams_total` | counter | `direction` = `in`、`out`；`kind` = `agent_stream`、`http`；`result` = `ok`、`not_here`、`error` | 在副本之间转发的 agent 流和请求。 |
| `platypus_cluster_forward_open_seconds` | histogram | `kind` | 在 agent 所连接的副本上打开一个转发流所用的时间。 |
| `platypus_cluster_bus_events_total` | counter | `direction` = `in`、`out`；`result` = `ok`、`error`、`dropped` | 副本之间传递的总线事件。 |
| `platypus_cluster_replicas_live` | gauge | | 最近有心跳的副本。 |
| `platypus_inventory_stored_rows` | gauge | `kind` = `env_snapshot`、`command_history`、`ssh_audit`、`ssh_key`、`auth_event`、`autostart_entry`、`container`、`container_image`、`credential_files`、`network_security`、`package_audit`、`hardware`、`developer_tools`、`git_repositories`、`file_version`、`file_content`、`neighbours`、`services`、`backups` | 保存的[主机资产](host-inventory.md#存储和清理)行数，数字来自最近一次清理（只有主副本有）。 |
| `platypus_inventory_stored_bytes` | gauge | `kind` = `env_snapshot`、`env_snapshot_raw`、`command_history`、`ssh_audit`、`ssh_key`、`auth_event`、`autostart_entry`、`container`、`container_image`、`credential_files`、`network_security`、`package_audit`、`hardware`、`developer_tools`、`git_repositories`、`file_version`、`file_content`、`neighbours`、`services`、`backups` | 保存的主机资产内容的字节数；`env_snapshot_raw` 是这些环境快照压缩前的大小。 |
| `platypus_inventory_gc_duration_seconds` | histogram | | 清理一次主机资产所用的时间。 |
| `platypus_inventory_gc_deleted_total` | counter | `reason` = `retention`、`per_host_cap`、`unused` | 清理时删除的主机资产行数；`unused` 是受监控的文件里已经没有任何版本使用的内容。 |
| `platypus_db_query_duration_seconds` | histogram | `query` = `ping`、`schema_version`、`agents_enrolled`、`resumable_jobs` | 服务端为健康检查和指标执行的查询的延迟，可以大致看出数据库的延迟。 |
| `go_sql_*{db_name="platypus"}` | 多种 | `db_name` | `database/sql` 连接池的统计（`collectors.NewDBStatsCollector`）：打开、使用中和空闲的连接，等待的次数和时间，以及关闭连接的计数。 |
| `go_*` | 多种 | | Go 运行时（goroutine、GC、内存）。 |
| `process_*` | 多种 | | 进程的 CPU、内存、文件描述符和启动时间。 |
| `promhttp_metric_handler_errors_total` | counter | `cause` | 提供 `/metrics` 时发生的错误。 |

`platypus_agents_enrolled`、`platypus_resumable_jobs` 和 `platypus_db_schema_version` 在抓取时查询数据库，最多等 2 秒。
如果查询失败，这次抓取里就没有对应的指标，其余的不受影响。一台主机都没有注册时，也没有 `platypus_agents_enrolled`。

## agent 指标

`platypus-agent` 只有在你开启后才提供指标：

| 参数 | 环境变量 | 含义 |
|---|---|---|
| `--metrics-listen HOST:PORT` | `PLATYPUS_AGENT_METRICS_LISTEN` | 提供 `/metrics`、`/livez` 和 `/debug/pprof/`（明文 HTTP）。默认关闭。 |
| `--metrics-allow-remote` | `PLATYPUS_AGENT_METRICS_ALLOW_REMOTE` | 允许使用非环回地址。没有它时，如果地址不是 `127.0.0.1`、`[::1]` 或 `localhost`，agent 会拒绝启动。 |

| 指标 | 类型 | 标签 | 含义 |
|---|---|---|---|
| `platypus_agent_build_info` | gauge | `version`、`go_version` | 始终为 1。 |
| `platypus_agent_link_state` | gauge | `state` = `disconnected`、`connecting`、`connected` | 当前的连接状态为 1，其他为 0。 |
| `platypus_agent_link_attempts_total` | counter | `result` = `ok`、`pending`、`rejected`、`denied`、`error` | 尝试连接服务端的次数。 |
| `platypus_agent_plugin_calls_total` | counter | `plugin`、`method`、`result` = `ok`、`error` | 这个 agent 处理的插件调用。还没有交给插件就被拒绝的调用（插件没有安装或已停用，或者没有声明这个方法）标为 `other`/`other`。 |
| `platypus_agent_plugin_call_duration_seconds` | histogram | `plugin`、`method` | agent 上插件调用的延迟。 |
| `platypus_agent_plugin_pool_max_instances` | gauge | `plugin` | 插件的 wasm 实例池最多有多少个实例：4，或清单里的 `resources.max_instances`；如果实例数 × `max_memory_mb` 超过 512 MiB，会相应调低。 |
| `platypus_agent_plugin_pool_instances` | gauge | `plugin` | 现有的实例，不管空闲还是使用中。需要时才创建；插件 5 分钟没有人使用时为 0。 |
| `platypus_agent_plugin_pool_in_use` | gauge | `plugin` | 正在处理调用或流的实例。 |
| `platypus_agent_plugin_pool_wait_seconds` | histogram | `plugin` | 调用和流等待空闲实例的时间。如果一直需要等待，说明实例不够用（例如被长时间的流占用）。 |
| `platypus_agent_log_forward_sent_total` | counter | | 已经写入转发流的日志行数。 |
| `platypus_agent_log_forward_dropped_total` | counter | `reason` = `buffer_full`、`rate_limited` | 这个 agent 没能转发的日志行数。 |
| `platypus_agent_log_forward_truncated_total` | counter | | 转发之前因为超过长度限制而截短的日志行数。 |
| `platypus_agent_log_forward_buffered_lines`、`platypus_agent_log_forward_buffered_bytes` | gauge | | 转发缓冲区里等待发送的内容（例如连接断开期间）。 |
| `go_*`、`process_*` | 多种 | | Go 运行时和进程的指标。 |

## 日志

### 服务端的日志输出

`platypus-server` 把日志写到**标准输出**，每行一个 JSON 对象，由容器运行时或服务管理器收集。每行都有 `time`、`level`、`msg`、
`service`（`platypus-server`）、`version` 和 `hostname`；在 span 里时还有 `trace_id`/`span_id`（见[日志与链路关联](#日志与链路关联)）。
有些库使用 Go 默认的 `log` 或 `log/slog` 写日志（例如 mesh 发现），格式也一样。标准错误里没有任何内容。

| 参数 | 环境变量 | 默认值 | 含义 |
|---|---|---|---|
| `--log-level` | `PLATYPUS_LOG_LEVEL` | `info` | 服务端自己的日志的最低级别。agent 转发来的日志不受它影响，由每个项目的转发级别决定。 |
| `--log-file` | `PLATYPUS_LOG_FILE` | 空 | 把同样的 JSON 也写到这个文件（权限 0600）。留空表示只写标准输出。Docker 镜像和 Compose 文件都把它设为空。 |
| `--log-file-max-size` | `PLATYPUS_LOG_FILE_MAX_SIZE` | `100` | 文件将要超过这个大小时轮转，单位是 MiB。 |
| `--log-file-max-backups` | `PLATYPUS_LOG_FILE_MAX_BACKUPS` | `5` | 保留多少个旧文件：`<file>.1` 是最新的，`<file>.5` 是最旧的。`0` 表示不保留。 |

轮转只看文件大小，由服务端自己完成（把文件改名为 `.1`，旧文件的编号依次加一，再重新打开），所以不需要用 `logrotate` 加
`copytruncate`。它不压缩，也不按时间删除旧文件；需要这些功能时，请使用日志采集工具。

agent 把自己的日志写到**标准错误**，默认是 JSON。用 `--log-format text`（`PLATYPUS_AGENT_LOG_FORMAT=text`）可以换成
`key=value` 形式的文本，方便直接阅读。agent 的 `--log-level` 和格式只影响标准错误；转发哪些日志由服务端设置。

### agent 日志转发

每个 agent 都会把自己和插件的日志发给它连接的服务端，用的就是已有的加密连接（Noise 会话里的一个
`STREAM_TYPE_LOG_FORWARD` 流，不会另外打开连接）。服务端会：

* 把每一行写进自己的日志输出（标准输出；设置了日志文件时也写进文件；开启了[日志导出](#通过-otlp-导出日志)时也通过 OTLP 发送），
  并加上下面的标签。所以只要采集服务端的日志，就有了服务端和所有 agent 的日志；
* 在内存里为每台主机保留最近的日志，在网页界面里可以看到（主机页面的**日志和插件 → 日志**，以及插件的**日志**侧栏），
  接口是 `GET /api/v1/projects/:pid/hosts/:hid/logs`。这部分日志不会存盘，服务端重启后就没有了；长期保存要靠日志采集工具。

agent 会声明自己有 `log_forward` 能力。没有它的 agent（在有这个功能之前安装的）仍能正常工作，主机页面会提示它不支持日志转发。

**级别。** 每个项目有一个转发级别，默认是 `warn`：这个级别和更严重的日志会转发。项目管理员在项目的**设置 → 数据采集**里修改
（或者用 `PATCH /api/v1/projects/:pid` 发送 `{"log_forward_level": "info"}`）。服务端会立刻通知所有已连接的 agent，不用重装或重启。

| 级别 | 转发的内容 |
|---|---|
| `off` | 什么也不转发 |
| `error` | 错误 |
| `warn`（默认） | 警告和错误：连接失败、插件崩溃、被拒绝的调用 |
| `info` | 还有日常事件：连接成功、插件已加载、处理了 RPC |
| `debug` | 全部；日志很多，用来排查单个项目的问题 |

**标签。** 转发来的日志有自己的 `time`（服务端写下它的时间）、`level` 和 `msg`，并加上：

| 键 | 值 |
|---|---|
| `service` | `platypus-agent`（服务端自己的日志是 `platypus-server`） |
| `source` | `agent` 或 `plugin` |
| `project` | 项目 ID |
| `host_id` | 主机 ID（只要主机记录还是同一条，重装后也不变） |
| `hostname` | 主机名，转成小写 |
| `agent_id` | agent 的 ID |
| `agent_version` | agent 的构建版本 |
| `plugin` | 插件 ID（只有 `source` 是 `plugin` 时才有） |
| `agent_time` | agent 写下这行日志的时间 |
| `attrs` | 这行日志自己的键值字段，是一个对象 |

标签的值会经过处理，可以直接用作 Loki 或 Prometheus 的标签：最多 64 字节，`A-Z a-z 0-9 . _ + -` 以外的字符换成 `_`，
空值变成 `unknown`，插件 ID 和主机名转成小写。请只把取值有限的字段作为索引（也就是 Loki 的流标签）：`service`、`source`、`level`、
`project`，主机不多时还可以加上 `hostname`。`host_id`、`agent_id`、`plugin` 和 `attrs` 请放在结构化元数据或日志内容里。

示例（服务端标准输出里的一行，这里为了阅读而折行）：

```json
{"time":"2026-12-16T10:00:01.52Z","level":"WARN","msg":"plugin call failed",
 "service":"platypus-agent","source":"plugin","project":"5b1d...","host_id":"9f0e...",
 "hostname":"web-01","agent_id":"a1b2...","agent_version":"v2.4.0","plugin":"com.example.scan",
 "agent_time":"2026-12-16T10:00:01.31Z","attrs":{"error":"permission denied"}}
```

**限制。** 转发日志不会让 agent 停下来等待，也不会使连接断开；超出限制的日志会丢弃，并计入指标。

| 位置 | 限制的对象 | 默认值 |
|---|---|---|
| 单行 | 消息 | 4 KiB（不会从 UTF-8 字符中间截断） |
| 单行 | 字段 | 16 个，键 64 字节，值 512 字节 |
| agent | 缓冲区 | 2000 行或 1 MiB；先丢弃最旧的（`buffer_full`） |
| agent | 速率 | 每秒 50 行，瞬时最多 500 行（`rate_limited`） |
| agent | 批次 | 200 行或 128 KiB，至少每秒发送一次 |
| 服务端 | 单个 agent | 每秒 100 行（瞬时最多 1000 行）和每秒 256 KiB（瞬时最多 1 MiB）（`rate_limited`） |
| 服务端 | 批次 | 1000 行（`batch_too_large`） |
| 服务端 | 最近的日志 | 每台主机 1000 行或 512 KiB |

连接断开期间，agent 在上述限制内继续缓存日志，重新连接后发送还在缓冲区里的内容。一个批次写出去以后才会从缓冲区删除，
所以如果写到一半时连接断开，同一行可能到达两次。agent 会把丢弃的行数报告给服务端，服务端把所有 agent 的数字加在一起，
作为 `platypus_agent_logs_dropped_total{reason}` 提供；单个 agent 的数字在它自己的 `/metrics` 里（`platypus_agent_log_forward_*`）。
服务端接收日志的计数见[服务端指标](#服务端指标)。

### 日志采集工具

任何能读取容器日志或 journald 的采集工具都可以用。请把每行按 JSON 解析，并保留为结构化数据。

Promtail（用 Docker 服务发现，写入 Loki）：

```yaml
scrape_configs:
  - job_name: platypus
    docker_sd_configs: [{ host: unix:///var/run/docker.sock }]
    relabel_configs:
      - source_labels: [__meta_docker_container_name]
        regex: /.*platypus-server.*
        action: keep
    pipeline_stages:
      - json:
          expressions: { level: level, service: service, source: source, project: project, hostname: hostname }
      - labels: { level: "", service: "", source: "", project: "" }
      - structured_metadata: { hostname: "" }
```

Grafana Alloy：

```alloy
discovery.docker "platypus" { host = "unix:///var/run/docker.sock" }
loki.source.docker "platypus" {
  host       = "unix:///var/run/docker.sock"
  targets    = discovery.docker.platypus.targets
  forward_to = [loki.process.platypus.receiver]
}
loki.process "platypus" {
  stage.json   { expressions = { level = "", service = "", source = "", project = "" } }
  stage.labels { values = { level = "", service = "", source = "", project = "" } }
  forward_to = [loki.write.default.receiver]
}
loki.write "default" { endpoint { url = "http://loki:3100/loki/api/v1/push" } }
```

Fluent Bit（systemd 服务，写入 Loki）：

```ini
[INPUT]
    Name            systemd
    Systemd_Filter  _SYSTEMD_UNIT=platypus-server.service
[FILTER]
    Name      parser
    Match     *
    Key_Name  MESSAGE
    Parser    json
[OUTPUT]
    Name        loki
    Match       *
    Host        loki
    labels      job=platypus
    label_keys  $service,$source,$level,$project
```

Vector：

```toml
[sources.platypus]
type = "docker_logs"
include_containers = ["platypus-server"]

[transforms.parse]
type = "remap"
inputs = ["platypus"]
source = ". = merge(., object!(parse_json!(.message)))"

[sinks.loki]
type = "loki"
inputs = ["parse"]
endpoint = "http://loki:3100"
encoding.codec = "json"
labels.service = "{{ service }}"
labels.source = "{{ source }}"
labels.level = "{{ level }}"
labels.project = "{{ project }}"
```

### 通过 OTLP 导出日志

服务端还可以把日志，包括 agent 转发来的，发给 OTLP 接收端（OpenTelemetry Collector、Grafana Alloy，或 Loki 3 自带的 OTLP 接口）。
**默认关闭**，开启的规则和[链路追踪](#开启)一样，只是用日志的变量：

* `OTEL_LOGS_EXPORTER=otlp`；或者
* 设置了 `OTEL_EXPORTER_OTLP_ENDPOINT` 或 `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`，并且没有设置 `OTEL_LOGS_EXPORTER`。

`OTEL_LOGS_EXPORTER=none` 或 `OTEL_SDK_DISABLED=true` 会让它保持关闭；`OTEL_LOGS_EXPORTER` 是其他值时，服务端拒绝启动。
协议由 `OTEL_EXPORTER_OTLP_LOGS_PROTOCOL` 决定，没有设置时看 `OTEL_EXPORTER_OTLP_PROTOCOL`：
`http/protobuf`（默认，在基础地址后面加上 `/v1/logs`）或 `grpc`。请求头、超时、压缩和 TLS 使用标准的
`OTEL_EXPORTER_OTLP_LOGS_*` / `OTEL_EXPORTER_OTLP_*` 变量，`OTEL_BLRP_*` 调整批量处理。
开启后，服务端的日志里有 `log_export_started`。

每条记录的日志属性，和 JSON 日志里的键相同（`attrs` 是一个 map）；另外还有严重级别、当前的 trace ID 和 span ID，
以及服务端的 resource（`service.name=platypus-server`，除非用 `OTEL_SERVICE_NAME` 改掉）。导出的内容包括服务端接受的每一行转发日志，
以及服务端自己的、达到 `--log-level` 的日志。agent 自己不会通过 OTLP 导出日志，它们的日志由服务端送到后端。

直接发给 Loki（3.0 或更新版本）：

```sh
export OTEL_LOGS_EXPORTER=otlp
export OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://loki:3100/otlp/v1/logs
```

如果链路已经发给作为中转的 Alloy 或 Collector，只要再设置 `OTEL_LOGS_EXPORTER=otlp`，日志就会发到同一个
`OTEL_EXPORTER_OTLP_ENDPOINT`。在 Alloy 里，给接收端的 `output` 加上
`logs = [otelcol.exporter.otlphttp.loki.input]`，并添加一个指向 `http://loki:3100/otlp` 的
`otelcol.exporter.otlphttp "loki"`。如果要把 `source`、`project` 等属性变成 Loki 的流标签，请把它们列在 Loki 的
`limits_config.otlp_config.log_attributes` 里，并设置 `action: index_label`。

## 链路追踪

服务端和 agent 都可以通过 OTLP 把 OpenTelemetry 链路导出到 Grafana Tempo、Jaeger、OpenTelemetry Collector、Grafana Alloy
或任何其他 OTLP 后端。链路追踪只用标准的 `OTEL_*` 环境变量配置，Platypus 没有自己的参数。

### 开启

链路追踪**默认关闭**。关闭时，全局的 tracer provider 就是 OpenTelemetry 的空实现：不会创建导出器，不会启动 goroutine 或连接，
一个 span 只花几纳秒，agent 连接上也不会多出任何内容。满足下面任意一条就会开启：

* 设置了 `OTEL_EXPORTER_OTLP_ENDPOINT` 或 `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`（并且没有设置 `OTEL_TRACES_EXPORTER`）；
* `OTEL_TRACES_EXPORTER=otlp`（这时导出器使用默认地址：HTTP 是 `localhost:4318`，gRPC 是 `localhost:4317`）。

不管设置了什么，`OTEL_TRACES_EXPORTER=none` 或 `OTEL_SDK_DISABLED=true` 都会让它保持关闭。开启后，服务端的日志里有
`tracing_started`。

### 设置

| 变量 | 默认值 | 含义 |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | OTLP 接收端的基础 URL，例如 `http://tempo:4318`（HTTP）或 `http://tempo:4317`（gRPC）。使用 HTTP 时会在后面加上 `/v1/traces`。`http://` 开头的 URL 不使用 TLS。 |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | | 同上，但只用于链路。使用 HTTP 时要填完整的 URL（不会再加路径）。 |
| `OTEL_TRACES_EXPORTER` | 设置了地址时是 `otlp` | `otlp` 或 `none`。其他值（`zipkin`、`console` 等）会导致启动失败并报错。 |
| `OTEL_SDK_DISABLED` | `false` | `true` 表示关闭链路追踪。 |
| `OTEL_EXPORTER_OTLP_PROTOCOL`、`OTEL_EXPORTER_OTLP_TRACES_PROTOCOL` | `http/protobuf` | `http/protobuf` 或 `grpc`。不支持 `http/json`，设置它会导致启动失败。两个都设置时，以链路专用的为准。 |
| `OTEL_EXPORTER_OTLP_HEADERS`、`OTEL_EXPORTER_OTLP_TRACES_HEADERS` | | 额外的请求头，`key1=value1,key2=value2`（值要做 URL 编码），例如 `Authorization=Basic%20...` 或 `X-Scope-OrgID=tenant`。 |
| `OTEL_EXPORTER_OTLP_TIMEOUT`、`OTEL_EXPORTER_OTLP_TRACES_TIMEOUT` | `10000` | 导出的超时时间，单位是毫秒。 |
| `OTEL_EXPORTER_OTLP_COMPRESSION`、`OTEL_EXPORTER_OTLP_TRACES_COMPRESSION` | 不压缩 | `gzip` 表示压缩导出的数据。 |
| `OTEL_EXPORTER_OTLP_INSECURE`、`OTEL_EXPORTER_OTLP_TRACES_INSECURE` | `false` | 地址里没有协议时，`true` 表示使用明文 gRPC。 |
| `OTEL_EXPORTER_OTLP_CERTIFICATE`、`OTEL_EXPORTER_OTLP_CLIENT_CERTIFICATE`、`OTEL_EXPORTER_OTLP_CLIENT_KEY`（以及带 `_TRACES_` 的变量） | | PEM 文件：要信任的 CA，以及 mTLS 使用的客户端证书和私钥。 |
| `OTEL_SERVICE_NAME` | `platypus-server` / `platypus-agent` | 所有 span 的 `service.name`。 |
| `OTEL_RESOURCE_ATTRIBUTES` | | 额外的 resource 属性，例如 `deployment.environment.name=prod,service.namespace=platypus`。`service.version` 是构建版本；`host.name` 和 SDK 的属性会自动加上。 |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | `always_on`、`always_off`、`traceidratio`、`parentbased_always_on`、`parentbased_always_off` 或 `parentbased_traceidratio`。其他值会导致启动失败。 |
| `OTEL_TRACES_SAMPLER_ARG` | `1.0` | `traceidratio` 类采样器的比例，例如 `0.1`。 |
| `OTEL_BSP_SCHEDULE_DELAY`、`OTEL_BSP_EXPORT_TIMEOUT`、`OTEL_BSP_MAX_QUEUE_SIZE`、`OTEL_BSP_MAX_EXPORT_BATCH_SIZE` | `5000`、`30000`、`2048`、`512` | 调整 span 的批量处理。 |
| `OTEL_SPAN_ATTRIBUTE_COUNT_LIMIT`、`OTEL_SPAN_EVENT_COUNT_LIMIT`、`OTEL_SPAN_LINK_COUNT_LIMIT`、`OTEL_ATTRIBUTE_VALUE_LENGTH_LIMIT` | SDK 的默认值 | span 的各种上限。 |

导出失败时，日志里会有 `otel_error` 警告，不影响任何请求。进程正常停止时，会先发送缓冲区里的 span（最多 5 秒）。

### Span

| Span | 类型 | 在哪里产生 | 属性 |
|---|---|---|---|
| `GET /api/v1/projects/:pid/hosts`（方法加上 gin 的路由模板） | server | 服务端，主端口上的每个 HTTP 请求，WebSocket 升级（agent 连接、终端、事件流）和 `/livez`、`/healthz`、`/readyz` 除外 | `http.request.method`、`http.route`、`http.response.status_code`；5xx 时状态为错误 |
| `agent.rpc <method>`、`agent.rpc plugin_call <plugin>/<method>` | client | 服务端，对 agent 的每个 RPC（`core.CallAgentRPC`） | `rpc.system=platypus`、`rpc.method`、`platypus.agent_id`、`platypus.plugin_id`、`platypus.plugin_method`、`platypus.rpc.result`（`ok`、`app_error`、`transport_error`、`agent_offline`）；不是 `ok` 时状态为错误 |
| `resumable.segment` | internal | 服务端，可续传的插件任务的每个分段一个（每个分段都是新的链路） | `platypus.job_id`、`platypus.agent_id`、`platypus.plugin_id`、`platypus.plugin_method`、`platypus.job_segment`、`platypus.segment_outcome`、`platypus.job_state` |
| `sql.conn.query`、`sql.conn.exec`、`sql.conn.begin_tx`、`sql.tx.commit` 等 | client | 服务端，在上面这些 span **里面**执行的每条数据库语句（不在链路里的语句没有 span，例如后台清理和抓取指标时的查询） | `db.system.name=sqlite`（使用 PostgreSQL 时是 `postgresql`）、`db.query.text`（保留 `?` 占位符，从不记录参数的值） |
| `objects.put`、`objects.get`、`objects.stat`、`objects.delete`、`objects.list` | internal | 服务端，链路里的每次[对象存储](object-storage.md)操作 | `objects.backend`、`objects.key`、`objects.bytes`（传输的字节数）、`objects.size`、`objects.range_offset`、`objects.range_length`；失败时状态为错误（键不存在不算） |
| `rpc.serve <method>` | server | agent，它处理的每个 RPC；是服务端 `agent.rpc` span 的子 span | `rpc.system`、`rpc.method`、`platypus.correlation_id`；RPC 本身出错时状态为错误 |
| `agent.stream <STREAM_TYPE>` | server | agent，不是 RPC、并且头部带有链路上下文的流（例如 `STREAM_TYPE_FILE_SCAN`）；没有带的流不产生 span | `platypus.correlation_id` |
| `plugin.call <plugin>/<method>` | internal | agent，每次插件调用（`list_dir` 等 RPC 也是插件调用） | `platypus.plugin_id`、`platypus.plugin_method`、`platypus.plugin_request_bytes`；调用失败时状态为错误 |

请求和响应的内容、命令行、文件内容和 SQL 参数从不记录。

### 从服务端传到 agent

服务端在 agent 连接上打开流时，会把当前 span 的 W3C 链路上下文（`traceparent`、`tracestate`、`baggage`）放进流头部的
`trace_context`（`proto/v2/common.proto` 里的 `StreamHeader.trace_context`）。RPC 和文件扫描的流都带有它。
agent 会接着这条链路继续。所以，虽然两个进程各自导出到自己的地址，一个 API 请求在同一条链路里就能看到服务端的 HTTP span、
它的 `agent.rpc` span，以及 agent 的 `rpc.serve` 和 `plugin.call` span。

* 服务端开启、agent 关闭：agent 忽略这个头部，链路里只有服务端的部分。
* 服务端关闭、agent 开启：头部是空的，agent 处理的每个 RPC 都会开始一条新的链路。
* 头部里只有用于传递链路的内容；服务端关闭链路追踪时，什么也不发送。

如果 HTTP 客户端发来 `traceparent`（例如由反向代理或负载均衡器开始链路），对外的 API 也会接着那条链路。

### 日志与链路关联

在 span 里写的日志带有 `trace_id` 和 `span_id`（分别是 32 个和 16 个十六进制字符），所以在 Grafana 等工具里可以从一行日志跳到它的链路。
只有使用请求上下文写的日志才有，包括服务端的 `rpc.call.*` 和 agent 的 `rpc.serve.*`。关闭链路追踪时没有这两个字段。

### 示例

Grafana Tempo（4318 端口是 OTLP/HTTP，4317 端口是 gRPC）：

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://tempo:4318
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment.name=prod
platypus-server ...
```

Grafana Cloud Traces（OTLP 网关，basic auth 使用 stack 的 instance id 和一个 access policy 令牌）：

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp-gateway-prod-eu-west-2.grafana.net/otlp
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Basic%20$(printf '%s:%s' "$INSTANCE_ID" "$TOKEN" | base64 -w0)"
```

Jaeger（all-in-one 可以直接接收 OTLP）：

```sh
docker run -d --name jaeger -p 16686:16686 -p 4317:4317 -p 4318:4318 jaegertracing/all-in-one
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317 OTEL_EXPORTER_OTLP_PROTOCOL=grpc
```

用 Grafana Alloy 在本机中转（服务端或 agent 发给 `localhost:4318` 上的 Alloy，Alloy 分批后转发给 Tempo）：

```alloy
otelcol.receiver.otlp "default" {
  http { endpoint = "127.0.0.1:4318" }
  output { traces = [otelcol.processor.batch.default.input] }
}
otelcol.processor.batch "default" {
  output { traces = [otelcol.exporter.otlp.tempo.input] }
}
otelcol.exporter.otlp "tempo" {
  client { endpoint = "tempo:4317" }
}
```

Kubernetes（服务端的 pod）：

```yaml
env:
  - name: OTEL_EXPORTER_OTLP_ENDPOINT
    value: http://alloy.monitoring.svc:4318
  - name: OTEL_TRACES_SAMPLER
    value: parentbased_traceidratio
  - name: OTEL_TRACES_SAMPLER_ARG
    value: "0.2"
```

agent 运行在客户的机器上，只有它自己的环境里设置了这些变量（例如 systemd 服务里的 `Environment=`），它才会产生链路。

## 性能剖析

### 运维端口上的 pprof

服务端只要开着运维端口，就在 `/debug/pprof/` 下提供 Go 的 `net/http/pprof`；agent 只有设置了 `--metrics-listen` 才提供。
对外的端口上从不提供。

| 路径 | 剖析的内容 |
|---|---|
| `/debug/pprof/` | 目录 |
| `/debug/pprof/profile?seconds=N` | CPU（默认 30 秒） |
| `/debug/pprof/heap`、`/debug/pprof/allocs` | 使用中的内存和累计分配的内存 |
| `/debug/pprof/goroutine` | goroutine 的调用栈（`?debug=2` 输出完整内容） |
| `/debug/pprof/mutex`、`/debug/pprof/block` | 锁竞争和阻塞（见下文） |
| `/debug/pprof/threadcreate` | 线程的创建 |
| `/debug/pprof/trace?seconds=N` | 执行跟踪 |
| `/debug/pprof/symbol` | 供 `go tool pprof` 查询符号 |

`/debug/pprof/cmdline` 有意不提供（返回 404），因为 agent 启动时，安装令牌可能就写在命令行里。

mutex 和 block 的数据要开启采样才有，否则是空的。向 Pyroscope 推送期间会开启采样（mutex fraction 为 5，block rate 为 10 µs），
其他时候关闭，这样默认没有任何额外开销。

```sh
go tool pprof http://127.0.0.1:9464/debug/pprof/profile?seconds=30
go tool pprof -http=:8080 http://127.0.0.1:9464/debug/pprof/heap
curl -s 'http://127.0.0.1:9464/debug/pprof/goroutine?debug=2' > goroutines.txt
```

Grafana Alloy 可以抓取这些路径，写入 Pyroscope（拉取方式，Platypus 这边不用设置）：

```alloy
pyroscope.scrape "platypus" {
  targets = [
    {"__address__" = "platypus-server-ops.platypus.svc:9464", "service_name" = "platypus-server"},
  ]
  forward_to = [pyroscope.write.default.receiver]
}
pyroscope.write "default" {
  endpoint { url = "http://pyroscope:4040" }
}
```

### 推送到 Pyroscope

设置 `--pyroscope-url` 后，进程每 15 秒推送一次剖析数据：CPU、堆（`alloc_objects`、`alloc_space`、`inuse_objects`、`inuse_space`）、
goroutine、互斥锁（`mutex_count`、`mutex_duration`）和阻塞（`block_count`、`block_duration`）。使用的是官方客户端
[grafana/pyroscope-go](https://github.com/grafana/pyroscope-go)（Apache-2.0）。应用名称就是服务名（`platypus-server` 或
`platypus-agent`），所有数据都带有 `service` 和 `version` 标签。默认关闭；关闭时不会运行剖析用的 goroutine，
运行时的 mutex/block 采样也保持关闭。

服务端的设置（命令行参数、环境变量，或配置文件里的键）：

| 参数 | 环境变量 | 含义 |
|---|---|---|
| `--pyroscope-url URL` | `PLATYPUS_PYROSCOPE_URL` | Pyroscope 的地址，例如 `http://pyroscope:4040`、Grafana Cloud Profiles（`https://profiles-prod-001.grafana.net`），或 Alloy 的 `pyroscope.receive_http`。留空表示关闭。必须是 `http`/`https`，URL 里不能带凭据。 |
| `--pyroscope-user USER` | `PLATYPUS_PYROSCOPE_USER` | basic auth 的用户名（Grafana Cloud：stack 的 Profiles user id）。 |
| `--pyroscope-password PASSWORD` | `PLATYPUS_PYROSCOPE_PASSWORD` | basic auth 的密码或令牌。属于机密信息，`config print` 不会显示它的值。必须和用户名一起设置。 |
| `--pyroscope-password-file PATH` | `PLATYPUS_PYROSCOPE_PASSWORD_FILE` | 从文件读取密码（Docker / Kubernetes 的 secret）。不能和上一项同时设置。 |
| `--pyroscope-tenant ID` | `PLATYPUS_PYROSCOPE_TENANT` | 多租户 Pyroscope 使用的 `X-Scope-OrgID`。 |

agent 的参数相同，环境变量的前缀是 `PLATYPUS_AGENT_`（`PLATYPUS_AGENT_PYROSCOPE_URL`、`PLATYPUS_AGENT_PYROSCOPE_USER`、
`PLATYPUS_AGENT_PYROSCOPE_PASSWORD`、`PLATYPUS_AGENT_PYROSCOPE_PASSWORD_FILE`、`PLATYPUS_AGENT_PYROSCOPE_TENANT`）。
agent 运行在客户的机器上，所以只有明确设置了才会推送。

设置有错误时（URL 不对、有用户名没有密码、有凭据没有 URL），启动会失败，错误里会写明是哪个设置。运行中连不上 Pyroscope 时，
日志里会有 `pyroscope_error`，除此以外不影响进程。

示例，自己搭建的 Pyroscope：

```sh
docker run -d --name pyroscope -p 4040:4040 grafana/pyroscope
PLATYPUS_PYROSCOPE_URL=http://localhost:4040 platypus-server ...
```

示例，由 Grafana Alloy 接收推送再转发（适合在 NAT 后面、又不应该保存云端凭据的 agent）：

```alloy
pyroscope.receive_http "default" {
  http { listen_address = "0.0.0.0"  listen_port = 4040 }
  forward_to = [pyroscope.write.cloud.receiver]
}
pyroscope.write "cloud" {
  endpoint {
    url = "https://profiles-prod-001.grafana.net"
    basic_auth { username = "123456"  password = sys.env("GRAFANA_CLOUD_TOKEN") }
  }
}
```

链路（Tempo）和剖析数据（Pyroscope）互不相干：Tempo 只保存链路；持续性能剖析的数据总是送到 Pyroscope，
可以像上面那样推送，也可以由 Alloy 从 `/debug/pprof/` 抓取。
