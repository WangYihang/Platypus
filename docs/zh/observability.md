# 可观测性：指标、健康检查、日志、链路追踪和性能剖析

服务端提供健康检查和 Prometheus 指标，并以 JSON 格式输出自身和 agent 的日志。链路追踪、通过 OTLP 导出日志和发送到 Pyroscope 的性能剖析，
需设置后才会开启。agent 也支持这些功能。

如需开箱即用的组件（Prometheus、Grafana 及其仪表盘、Loki、Tempo、Pyroscope），见
[Docker Compose](deploy-compose.md#可观测性-profile) 或 [Kubernetes](deploy-kubernetes.md#可观测性)。

## 监听的端口

| 端口 | 地址 | 提供的内容 |
|---|---|---|
| 对外 | `--listen` | `/livez`、`/healthz`、`/readyz`、API 和网页界面 |
| 内部 | `--metrics-listen` / `PLATYPUS_METRICS_LISTEN`，默认 `127.0.0.1:9464` | `/metrics`、`/debug/pprof/` 和健康检查 |

**内部端口没有密码，也没有 TLS**，并会暴露大量关于主机和服务端内存的信息。默认只有本机可以访问。在 Kubernetes 中请设置
`0.0.0.0:9464`，并且只在集群内开放该端口，不要通过对外的 Ingress 开放。

设为 `off` 或留空表示关闭它。如果它的端口已被占用，服务端不会启动。

<a id="probe-contract"></a>

## 健康检查

健康检查不需要登录。

### `/livez`（别名 `/healthz`）

只要服务端在运行，就返回 `200`。在 Kubernetes 中用作 `livenessProbe`。

### `/readyz`

返回 `200`；下面有检查失败时返回 `503`。用作 `readinessProbe`，间隔 10 秒，超时 3 秒或更长。

| 检查 | 失败条件 |
|---|---|
| `database` | 数据库在 2 秒内没有响应。 |
| `migrations` | 数据库结构的版本对该服务端来说过低或过高，见[升级服务端](upgrading.md#分两个版本修改数据库结构)。 |
| `data_dir` | 服务端不能写入 `--data-dir`。如果只是磁盘已满，状态是 `degraded`，见下文。 |
| `database_writes` | 服务端启动时不能保存数据。启动之后再出现这种情况，状态是 `degraded`，见下文；恢复写入约 20 秒后结束。 |
| `objects` | 存储桶没有响应；只有使用 `--objects-backend s3` 时才检查。 |

服务端正常运行后无法再保存数据时，例如[磁盘已满](database.md#服务端磁盘已满时)，仍视为就绪：返回 `200`，该项检查和整体的状态是 `degraded`。此时页面、终端和命令仍可使用，而重启会丢失在内存中等待写入的活动日志。因此监控时应检查状态，不能只检查返回码。

返回的内容中有失败的检查和简短的原因。完整的错误在日志的 `readyz.check_failed` 中：

```
503 {"status":"fail","checks":{"data_dir":{"status":"fail","error":"data dir not writable"},"database":{"status":"ok"},"migrations":{"status":"ok"}}}
```

## 网页界面中的服务端状态

*管理 → 服务端状态*用一句话说明服务端是否正常，并逐行列出每一项检查。管理员在每个页面的状态栏中都能看到有几个问题。

| 检查 | 警告 | 异常 | 未知 |
|---|---|---|---|
| 数据库、文件存储 | | 上面 `/readyz` 的检查失败。 | |
| 磁盘，每个一行 | 剩余空间不足十分之一（最少按 1 GB、最多按 10 GB 计算）。 | 剩余空间低于 200 MB。 | 无法读取剩余空间。 |
| 备份 | 超过设置 `backup.warn_days` 的天数，或者还没有备份。 | | 数据库是 [PostgreSQL](backup.md#postgresql-和-s3)，服务端不负责备份它。 |
| 告警渠道 | | 最近一条消息没有送达。 | 还没有通过它发送过消息。 |
| 副本（使用 `--cluster` 时） | 有副本没有正常停止就失去了响应，显示 1 小时。 | 没有副本在运行后台任务。 | 有副本在线，但没有报告自己的检查结果。 |
| TLS 证书 | 14 天内到期；服务端自己生成的证书是 5 天内。 | 已经到期。 | |
| 安全更新 | 新版本修复了已知的安全问题。 | | GitHub 已有 3 天没有响应。 |

- **未知的状态不会显示为正常。**这一行会说明如何确认。
- 警告和异常都算作问题，但同一个原因只计一次：如果磁盘已满，数据库因此无法写入，只算一个问题。
- 渠道显示“正常”表示最近一条消息已送达，旁边是送达的时间。
- `backup.warn_days` 设为 0 时不显示备份这一行，关闭 `updates.notice` 时不显示安全更新这一行。
- 服务端启动时就已存在的问题，如果无法得知从何时开始，就不显示开始时间。
- 有多个副本时，每个副本每分钟检查一次自己的磁盘、数据目录和证书，页面显示所有副本的结果。
- 如果没有某个项目的 `alerts:manage` 权限，只能看到它有渠道出现问题，看不到是哪个渠道和原因。

如果数据库完全没有响应，则无法登录和打开该页面，因此还应从外部监控 `/readyz`。程序可以使用 `GET /api/v1/admin/checks`，需要 `admin:settings` 权限。

## 服务端指标

没有任何指标以主机、agent 或路径作为标签。少见或未知的值算作 `other`。如果数据库没有响应，来自数据库的指标就不会出现。

| 指标 | 标签 | 含义 |
|---|---|---|
| `platypus_build_info` | `version`、`go_version` | 始终为 1。 |
| `platypus_http_requests_total` | `route`、`method`、`code` | 对外端口上的请求。 |
| `platypus_http_request_duration_seconds` | `route`、`method` | 这些请求的耗时。 |
| `platypus_http_requests_in_flight` | | 当前处理中的请求，包括 agent 和终端的连接。 |
| `platypus_agents_connected` | | 连接到这个服务端的 agent。 |
| `platypus_agents_enrolled` | `os`、`agent_version` | 没有归档的主机。一台主机都没有时，没有这个指标。 |
| `platypus_agent_link_connects_total` | `result` = `ok`、`pending`、`rejected`、`denied`、`error`、`handshake_failed` | agent 尝试连接的次数。 |
| `platypus_agent_link_disconnects_total` | `reason` = `peer_closed`、`server_closed`、`error` | 断开的连接。 |
| `platypus_agent_link_displaced_total` | | 被同一个 agent 的新连接取代的连接。 |
| `platypus_agent_rpc_calls_total` | `rpc_method`、`result` = `ok`、`app_error`、`transport_error`、`agent_offline` | 发给 agent 的请求。 |
| `platypus_agent_rpc_duration_seconds` | `rpc_method` | 这些请求的耗时。 |
| `platypus_plugin_calls_total` | `plugin`、`method`、`result`（同上） | 对 agent 上的插件的调用。 |
| `platypus_plugin_call_duration_seconds` | `plugin`、`method` | 这些调用的耗时。 |
| `platypus_resumable_jobs` | `state` = `running`、`paused`、`done`、`failed`、`cancelled` | 耗时长的插件任务。 |
| `platypus_resumable_segments_total` | `outcome` = `ok`、`agent_offline`、`plugin_error`、`transient_error`、`refused` | 这些任务的各个分段。`refused` 表示请升级 agent。 |
| `platypus_resumable_jobs_failed_total` | | 失败的任务。 |
| `platypus_db_schema_version` | | 数据库结构的版本。 |
| `platypus_last_backup_timestamp_seconds` | | 上次[备份](backup.md)服务端的时间。第一次备份之前没有这个指标。 |
| `platypus_db_file_size_bytes` | `file` = `db`、`wal` | SQLite 文件的大小。 |
| `platypus_db_query_duration_seconds` | `query` | 服务端自身小查询的耗时，可大致反映数据库的速度。 |
| `platypus_activity_lost_total` | `reason` = `queue_full`、`refused`、`server_ended` | 未能写入活动日志的记录数。每一条都在服务端日志中注明：`activity.lost`。 |
| `platypus_log_ingest_lines_total` | `level`、`source` = `agent`、`plugin` | 从 agent 收到的[日志行数](#agent-日志转发)。 |
| `platypus_log_ingest_bytes_total` | | 它们的大小。 |
| `platypus_log_ingest_dropped_total` | `reason` = `rate_limited`、`below_level`、`batch_too_large` | 服务端丢弃的行数。 |
| `platypus_log_ingest_truncated_total` | | 服务端截短的行数。 |
| `platypus_log_ingest_streams` | | 正在发送日志的 agent。 |
| `platypus_agent_logs_dropped_total` | `reason` = `buffer_full`、`rate_limited` | agent 丢弃的行数。 |
| `platypus_agent_logs_truncated_total` | | agent 截短的行数。 |
| `platypus_objects_operations_total` | `backend`、`op`、`result` = `ok`、`not_found`、`error` | [对象存储](object-storage.md)的使用次数。 |
| `platypus_objects_operation_duration_seconds` | `backend`、`op` | 这些操作的耗时。 |
| `platypus_objects_bytes_total` | `backend`、`op` = `put`、`get` | 写入和读取的字节数。 |
| `platypus_inventory_stored_rows`、`platypus_inventory_stored_bytes` | `kind` | [主机资产](host-inventory.md)占用的空间，每小时统计一次。使用 PostgreSQL 时，命令历史和登录事件超过 10 万行后为估计值。`env_snapshot_raw` 是压缩前的大小。 |
| `platypus_inventory_gc_deleted_total` | `reason` = `retention`、`per_host_cap`、`unused` | 清理时删除的旧资产行数。 |
| `platypus_inventory_gc_duration_seconds` | | 清理的耗时。 |
| `platypus_db_writers_waiting` | | 正在等待写入的事务数：等待这个服务端的其他写入，或等待另一个服务端。短暂升高属于正常；持续较高说明数据库较慢，或另一个服务端占用着写锁。 |
| `go_sql_*` | `db_name` = `platypus`、`platypus_writer`、`platypus_host_writers` | 数据库连接。使用 PostgreSQL 时，`platypus_writer` 是专用于写入事务的那个连接，`platypus_host_writers` 用于写入登录事件和命令历史，`platypus` 是其余的连接。 |
| `go_*`、`process_*`、`promhttp_*` | | 程序本身：内存、CPU、打开的文件。 |

有多个副本（`--cluster`）时还有：

| 指标 | 标签 | 含义 |
|---|---|---|
| `platypus_cluster_replica_info` | `replica` | 始终为 1。 |
| `platypus_cluster_replicas_live` | | 正在运行的副本。 |
| `platypus_cluster_leader` | | 负责后台任务的副本上为 1。 |
| `platypus_cluster_leader_changes_total` | | 这个副本成为主副本或不再是主副本的次数。 |
| `platypus_cluster_forwarded_streams_total` | `direction`、`kind` = `agent_stream`、`http`；`result` = `ok`、`not_here`、`error` | 在副本之间转发的请求。 |
| `platypus_cluster_forward_open_seconds` | `kind` | 转发一个请求的耗时。 |
| `platypus_cluster_bus_events_total` | `direction`、`result` = `ok`、`error`、`dropped` | 副本之间的事件。 |

## agent 指标

默认关闭。设置 `--metrics-listen HOST:PORT`（`PLATYPUS_AGENT_METRICS_LISTEN`）后，agent 提供 `/metrics`、`/livez` 和
`/debug/pprof/`，没有密码，也没有 TLS。如果其他机器能访问这个地址，还要加上
`--metrics-allow-remote`（`PLATYPUS_AGENT_METRICS_ALLOW_REMOTE`），否则 agent 不会启动。

| 指标 | 标签 | 含义 |
|---|---|---|
| `platypus_agent_build_info` | `version`、`go_version` | 始终为 1。 |
| `platypus_agent_link_state` | `state` = `disconnected`、`connecting`、`connected` | 当前的状态为 1。 |
| `platypus_agent_link_attempts_total` | `result` | 尝试连接的次数。 |
| `platypus_agent_plugin_calls_total` | `plugin`、`method`、`result` = `ok`、`error` | 插件的调用次数。 |
| `platypus_agent_plugin_call_duration_seconds` | `plugin`、`method` | 这些调用的耗时。 |
| `platypus_agent_plugin_pool_max_instances`、`platypus_agent_plugin_pool_instances`、`platypus_agent_plugin_pool_in_use` | `plugin` | 一个插件最多可同时运行的实例数（4 个；使用流的插件为 16 个，例如终端）、已加载的实例数、正在工作的实例数。 |
| `platypus_agent_plugin_pool_wait_seconds` | `plugin` | 调用等待空闲实例的时间。 |
| `platypus_agent_log_forward_sent_total`、`platypus_agent_log_forward_dropped_total`、`platypus_agent_log_forward_truncated_total` | 丢弃的行带有 `reason` | 发送、丢弃和截短的日志行数。 |
| `platypus_agent_log_forward_buffered_lines`、`platypus_agent_log_forward_buffered_bytes` | | 等待发送的日志。 |
| `go_*`、`process_*` | | 程序本身。 |

## 日志

### 服务端的日志输出

服务端把日志写到**标准输出**，每行一个 JSON 对象。

| 参数 | 环境变量 | 默认值 | 含义 |
|---|---|---|---|
| `--log-level` | `PLATYPUS_LOG_LEVEL` | `info` | 服务端自己的日志的最低级别。 |
| `--log-file` | `PLATYPUS_LOG_FILE` | 空 | 同时写到这个文件（权限 0600）。 |
| `--log-file-max-size` | `PLATYPUS_LOG_FILE_MAX_SIZE` | `100` | 达到这个大小时换新文件，单位是 MiB。 |
| `--log-file-max-backups` | `PLATYPUS_LOG_FILE_MAX_BACKUPS` | `5` | 保留多少个旧文件：`<file>.1` 是最新的。 |

不需要使用 `logrotate`。旧文件不压缩，也不会按时间删除。

agent 把日志写到**标准错误**。用 `--log-format text`（`PLATYPUS_AGENT_LOG_FORMAT=text`）可以让它更容易阅读。
agent 的 `--log-level` 不影响它发给服务端的内容。

### agent 日志转发

agent 通过与服务端的连接发送自身和插件的日志，服务端再将其写入自己的日志。因此，只需采集服务端的日志即可获得全部日志。

主机页面底部面板的**日志**中能看到这台主机最近的日志。在右侧选择 agent 或某个插件，有日志的插件会显示行数。
这些日志只保存在内存中，服务端重启后即丢失。查看它们需要 `hosts:logs` 权限。
列表中的第一项**准备主机**记录[插件的安装过程](hosts.md#新主机)。

每个项目在**设置 → 数据采集**中决定发送哪些日志：

| 级别 | 发送的内容 |
|---|---|
| `off` | 什么也不发送 |
| `error` | 错误 |
| `warn`（默认） | 还有警告：连接失败、插件崩溃、被拒绝的调用 |
| `info` | 还有正常的事件：已连接、插件已加载、处理了请求 |
| `debug` | 全部。日志量很大，用于排查单个项目的问题 |

修改后立刻生效。如果主机页面提示 agent 不支持日志转发，请重新安装 agent。

超出限制的日志会丢弃，并计入指标：

| | 限制 |
|---|---|
| 一行 | 4 KiB，以及 16 个字段，每个最多 512 字节。超出的部分会截掉 |
| 一个 agent | 每秒 50 行，瞬时最多 500 行 |
| agent 离线期间 | 保留最新的 2000 行或 1 MiB，以后再发送。同一行可能出现两次 |
| 主机页面 | 最近的 1000 行或 512 KiB |

### 标签

| 键 | 值 |
|---|---|
| `time`、`level`、`msg` | 服务端写下这行的时间、级别、内容 |
| `service` | `platypus-server`；来自 agent 的日志是 `platypus-agent` |
| `source` | `agent` 或 `plugin` |
| `project`、`host_id`、`agent_id` | 它们的 ID |
| `hostname`、`agent_version` | |
| `plugin` | 插件 ID，只有插件的日志才有 |
| `agent_time` | agent 写下这行的时间 |
| `attrs` | 这行日志的其他字段 |
| `trace_id`、`span_id` | 只有开启[链路追踪](#链路追踪)时才有 |

在 Loki 中，请只把 `service`、`source`、`level` 和 `project` 用作流标签，主机不多时可以加上 `hostname`。其他键的取值太多。

### 日志采集工具

任何能读取容器输出或 journald 的采集工具都可以用。请让它把每行按 JSON 解析。

Grafana Alloy，用于 Docker：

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

Fluent Bit，用于 systemd 单元：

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

### 通过 OTLP 导出日志

服务端还可以把日志（包括 agent 的）发给 OTLP 接收端。发给 Loki 3.0 或更新版本：

```sh
export OTEL_LOGS_EXPORTER=otlp
export OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://loki:3100/otlp/v1/logs
```

如果[链路追踪](#链路追踪)已经发给 Alloy 或 Collector，只要设置 `OTEL_LOGS_EXPORTER=otlp` 就够了。其他变量和链路追踪的相同，
只是把 `TRACES` 换成 `LOGS`。开启后，服务端的日志中有 `log_export_started`。

## 链路追踪

服务端和 agent 可以把链路发给 Grafana Tempo、Jaeger、OpenTelemetry Collector、Grafana Alloy，或其他任何接收 OTLP 的程序。
一条链路显示一个请求在服务端、数据库和 agent 上的处理过程。链路不包含请求的内容、命令、文件内容或 SQL 的值。

### 开启

给服务端设置 OpenTelemetry 的标准变量：

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://tempo:4318
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment.name=prod
platypus-server ...
```

之后服务端的日志中会有 `tracing_started`。如果链路发送失败，日志中会有 `otel_error`，服务端照常工作。

agent 只有在自己的环境中也有这些变量时才会发送链路，例如写在它的 systemd 单元的 `Environment=` 中。

### 设置

| 变量 | 默认值 | 含义 |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | 发送的目标地址：`http://tempo:4318`（HTTP）或 `http://tempo:4317`（gRPC）。`http://` 表示不使用 TLS。 |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | | 同上，只用于链路。使用 HTTP 时要写完整的地址，包括路径。 |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` | 或 `grpc`。 |
| `OTEL_EXPORTER_OTLP_HEADERS` | | 例如 `Authorization=Basic%20...` 或 `X-Scope-OrgID=tenant`。 |
| `OTEL_EXPORTER_OTLP_CERTIFICATE` | | 要信任的 CA 的 PEM 文件。 |
| `OTEL_TRACES_EXPORTER` | 设置了地址时是 `otlp` | `none` 表示不发送链路。 |
| `OTEL_SDK_DISABLED` | `false` | `true` 表示关闭链路追踪和日志导出。 |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | 只保留一部分时，设为 `parentbased_traceidratio`。 |
| `OTEL_TRACES_SAMPLER_ARG` | `1.0` | 保留的比例，例如 `0.1`。 |
| `OTEL_SERVICE_NAME` | `platypus-server` / `platypus-agent` | |

[OpenTelemetry 的其他变量](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/)也可以使用。
不支持 `http/json`、`otlp` 以外的导出器和未知的采样器：服务端会说明原因，并且不启动。

发给 Grafana Cloud：

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp-gateway-prod-eu-west-2.grafana.net/otlp
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Basic%20$(printf '%s:%s' "$INSTANCE_ID" "$TOKEN" | base64 -w0)"
```

## 性能剖析

剖析数据显示程序中使用 CPU 和内存的位置。仅在程序变慢，或处理问题报告需要这些数据时使用。

### 运维端口上的 pprof

`/debug/pprof/` 在服务端的[内部端口](#监听的端口)上；agent 开启这个端口后也有：

```sh
go tool pprof http://127.0.0.1:9464/debug/pprof/profile?seconds=30
go tool pprof -http=:8080 http://127.0.0.1:9464/debug/pprof/heap
curl -s 'http://127.0.0.1:9464/debug/pprof/goroutine?debug=2' > goroutines.txt
```

`mutex` 和 `block` 是空的，除非程序也在向 Pyroscope 发送数据。Alloy 可以用 `pyroscope.scrape` 读取这些数据。

### 推送到 Pyroscope

设置 `--pyroscope-url` 后，服务端每 15 秒发送一次剖析数据：

| 参数 | 环境变量 | 含义 |
|---|---|---|
| `--pyroscope-url URL` | `PLATYPUS_PYROSCOPE_URL` | 例如 `http://pyroscope:4040`、Grafana Cloud 或 Alloy。里面不能有用户名和密码。 |
| `--pyroscope-user USER` | `PLATYPUS_PYROSCOPE_USER` | 要和密码一起设置。 |
| `--pyroscope-password PASSWORD` | `PLATYPUS_PYROSCOPE_PASSWORD` | 密码或令牌。 |
| `--pyroscope-password-file PATH` | `PLATYPUS_PYROSCOPE_PASSWORD_FILE` | 改为从文件读取密码。 |
| `--pyroscope-tenant ID` | `PLATYPUS_PYROSCOPE_TENANT` | `X-Scope-OrgID`，用于多租户的 Pyroscope。 |

agent 有相同的参数，它的环境变量以 `PLATYPUS_AGENT_PYROSCOPE_` 开头。如果 Pyroscope 没有响应，程序会在日志中写入
`pyroscope_error`，并照常工作。
