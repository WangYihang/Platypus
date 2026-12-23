# 可续传的插件任务

有些插件的工作不能在一次调用里完成。一次调用受清单里 `max_invocation_ms` 和 `max_memory_mb` 的限制，
而审计、搜索或导出要花多少时间，取决于主机。这样的插件可以把工作拆成几**段**，由**服务端**推动任务：
调用一段，稍等片刻，再调用下一段，直到插件表示已经完成。每一段都是由服务端发起的普通调用，所以能看到、能取消，也有日志。
agent 从不自己安排工作。

实现：`internal/resumable`（执行器和协议的辅助函数）、`internal/storage/resumable_jobs.go`（保存）、
`internal/api/handler_resumable_jobs_v1.go`（REST）。协议消息是 `proto/v2/plugin.proto` 里的 `PluginContinuation` / `PluginProgress`。

## 协议

插件在返回正常内容的同时，再返回一个继续标记，就表示使用这种方式。

### 通用的插件调用（`RpcRequest.plugin_call`）

请求的内容是一个 JSON 对象。响应里的标记是顶层的 `continuation` 键。

```text
segment 1 request   {"root": "/srv", "continuation": {"token": ""}}
segment 1 response  {"hits": [...], "continuation": {"token": "q-1",
                     "progress": {"done": 120, "total": 900, "note": "/srv/app"}}}
segment 2 request   {"root": "/srv", "continuation": {"token": "q-1"}}
segment 2 response  {"hits": [...]}          <- no marker: the job is done
```

服务端在**每一段**都发送 `continuation` 对象，第一段的 token 为空。有这个对象，就表示“调用者会继续调用，你可以提前停下”。
没有它的请求来自只调用一次的调用者（普通的插件调用接口或配置审计接口），不会有下一段。这时插件必须在这一次调用里完成工作，
或者在自己的结果里说明没有做完。

| 字段 | 类型 | 含义 |
|---|---|---|
| `continuation.token` | string | 继续时使用的 token，内容由插件决定。为空或没有，表示已完成。 |
| `continuation.progress.done` | uint64 | 到目前为止完成的工作量（整个任务）。 |
| `continuation.progress.total` | uint64 | 总工作量，还不知道时为 `0`。 |
| `continuation.progress.note` | string | 显示给管理员的任意文本。 |

计数可以是 JSON 数字，也可以是十进制字符串（protojson 把 64 位整数写成字符串）。

### Typed RPC

typed RPC 用可选的 proto 字段带上同样的标记，所以经过 agent 的 bridge 做 protojson 转换后，它仍然保留：

- `ConfigAuditRequest.continuation`（字段 6）：任务的每一段都会设置（第一段的 token 为空），只运行一次的审计不设置。
- `ConfigAuditResponse.continuation`（字段 8）：还有工作没做完时，由插件设置。

标记里的每个 JSON 键都是一个小写单词，所以 snake_case 和 lowerCamelCase 的写法相同。

### 插件作者要遵守的规则

1. **把继续所需的数据存在 `host_kv` 里**，用 token 作为键。token 本身应该很小。
2. **返回累计的结果。** 每一段都返回整个任务到目前为止的结果。服务端只保留最新的一份，从不合并。
3. **token 为空表示新的一轮。** 从头开始，不要接着使用以前留下的数据。
4. **没有 continuation 对象，表示只调用一次。** 不要提前停下，因为没有人会调用下一段。
5. **不使用这种方式的插件**从不返回标记，所以它们的任务在一段之后就完成。
6. 标记的格式不对（例如 token 不是字符串），任务会失败。

## 任务的状态

| 状态 | 含义 |
|---|---|
| `running` | 正在逐段执行。下一段的时间是 `next_run_at_ms`。 |
| `paused` | agent 离线，或发生了临时错误。之后从 token 处继续。 |
| `done` | 最后一段没有返回 continuation。 |
| `failed` | 插件出错，连续的临时错误太多，或段数太多。 |
| `cancelled` | 有人取消了任务。正在执行的那一段会中止。 |

- 每组（agent、插件、方法）**只能有一个未结束的任务**（`running` 或 `paused`）。再次启动会返回 `409`，带有 `active_job_id`。
- **两段之间的间隔：** 默认 5 秒。可以用 `--resumable-pause` / `PLATYPUS_RESUMABLE_PAUSE` 为整个服务端设置，
  也可以用 `pause_ms` 为单个任务或计划设置（最多 1 小时）。
- **agent 离线：** 任务暂停并保留 token。agent 重新连接后，下一段从这个 token 处继续。
- **错误：** 插件返回错误时，任务立刻失败，保留最后一次正常的结果。传输错误在 30 秒后重试，连续 5 次后任务失败。
  执行了 10,000 段以后仍要求继续的任务会失败，所以插件的 bug 不会让它无限循环。
- **服务端重启：** 任务保存在数据库里。重启后，执行器从最后的 token 重新执行被中断的那一段。

## 对 agent 的要求

可续传的任务需要 agent 报告功能标志 `plugin_continuation`。更旧的 agent 会拒绝 typed 请求里的 `continuation` 字段，
任务会在中途失败。所以：

- 在这样的 agent 上启动任务，会返回 `409`、`"code": "needs_agent_upgrade"` 和错误
  `needs agent upgrade: missing feature plugin_continuation`。
- 计划轮到这样的 agent 时，会记录一个 `failed` 的任务，原因相同；agent 升级后，计划就会正常执行。
- 任务进行中，如果它的 agent 不再报告这个标志，会在下一段之前失败，原因相同。

agent 在注册时和每次重新连接时报告自己的功能，见 `internal/plugincompat`。

## 定时计划

计划到时间就启动一个新任务（新的一轮，没有 token）。周期可以是 `once`、`hourly`、`daily` 或 `weekly`。
计划可以针对一个 agent；`agent_id` 为空时，针对项目里所有已批准并且有 agent 的主机。如果某个 agent 上一次的任务还没结束，
这一次就跳过它。如果服务端停止期间错过了几次，恢复后只执行一次。

## REST API

读取需要 `hosts:read`。取消任务和删除计划需要 `rpc:invoke`。启动任务和创建计划也需要它；如果是系统插件的方法，
还需要对应操作的权限（见[权限和角色](../permissions.md#按-id-和方法调用插件)）：`config_audit` 需要 `hosts:scan`。
如果计划的创建者已经没有这些权限，计划在执行时会被停用。

| 方法 | 路径 | 用途 |
|---|---|---|
| `POST` | `/api/v1/projects/{pid}/resumable-jobs` | 启动：`{agent_id, plugin_id, method, request?, pause_ms?}` |
| `GET` | `/api/v1/projects/{pid}/resumable-jobs` | 列出，从新到旧。筛选条件：`agent_id`、`host_id`、`plugin_id`、`method`、`state`、`limit` |
| `GET` | `/api/v1/projects/{pid}/resumable-jobs/{jid}` | 一个任务，包括最新的 `result` |
| `POST` | `/api/v1/projects/{pid}/resumable-jobs/{jid}/cancel` | 取消（已经结束时返回 `409`） |
| `POST` | `/api/v1/projects/{pid}/resumable-job-schedules` | 创建：`{agent_id?, plugin_id, method, request?, pause_ms?, every, first_run_at_ms?}` |
| `GET` | `/api/v1/projects/{pid}/resumable-job-schedules` | 列出（用 `agent_id` 筛选时，也会返回针对整个项目的计划） |
| `DELETE` | `/api/v1/projects/{pid}/resumable-job-schedules/{sid}` | 删除。它已经启动的任务会继续运行。 |

## 配置审计

`com.platypus.sys-config-audit` 的 `config_audit` 通过 typed 的 `ConfigAudit` RPC 执行。保存的请求是 `ConfigAuditRequest` 的
protojson 形式，例如 `{"auditor_ids": ["webapp.config"]}`。任务完成后，服务端把最终结果保存在 `host_config_audits` 里，
与只运行一次的审计完全一样，所以“配置审计”视图会显示它。审计的开始时间和用时按整个任务计算。

从 sys-config-audit 3.1.0 起，插件把大的审计分成几段。每一段在 30 秒或 50,000 个目录条目后停下，先到哪个算哪个
（插件配置里的 `segment.max_ms` / `segment.max_entries`），把队列保存在 host_kv 的 `cfgaudit.*` 键里，
并返回累计的结果和继续用的 token。两段之间的间隔由服务端决定。只运行一次的审计（请求里没有 `continuation`）仍然在一次调用里完成，
上限相同。

每个 `AuditorResult` 都有一个 `coverage` 部分（起始目录，根据线索找到的应用目录，已排除、未扫描完和无法读取的目录，进程，
段数，备注）。没有扫描完全部范围的审计项，状态是 `truncated`，网页界面显示为“不完整”，绝不会显示为没有问题。
插件需要 `kv` 权限才能续传；没有它时，分段的审计在第一段之后就结束，状态为 `truncated`。
