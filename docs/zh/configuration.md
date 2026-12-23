# 配置参考

<!-- 译自 docs/configuration.md，那个文件由 "go generate ./internal/utils/config" 生成。 -->

## 设置的优先级

platypus-server 的每个设置都可以写在三个地方。同一个设置出现在多处时，按下面的顺序，用最先找到的；
都没有时使用默认值：

1. 命令行参数（`--external-addr host:9443`）
2. 环境变量（`PLATYPUS_EXTERNAL_ADDR=host:9443`）
3. 用 `--config` / `PLATYPUS_CONFIG` 指定的 YAML 配置文件
4. 内置的默认值

### 配置文件

配置文件可以没有。键就是下表里的设置名，用短横线或下划线都行。遇到不认识的键，服务端会拒绝启动，
所以写错的名称不会被悄悄忽略。

```yaml
external-addr: platypus.example.com:9443
data-dir: /var/lib/platypus
ca-kek-file: /run/secrets/platypus_ca_kek
log-level: info
plugin-index: https://plugins.example.com/index.json
```

### 机密设置和 *_FILE 变量

标有**机密**的设置都有一个 `-file` / `_FILE` 版本，从文件读取值，用于 Docker secret 和 Kubernetes 的 Secret 卷。
文件末尾的换行（LF 或 CRLF）会去掉。文件为空会报错，同时设置值和文件也会报错。

### 检查配置

服务端先检查全部配置，再使用数据目录。它会一次列出所有问题，写明是哪个设置、怎样修改。

### 查看实际生效的配置

`platypus-server config print` 把命令行参数、环境变量、配置文件和默认值合并，用 YAML 打印最后生效的设置，
机密设置的值显示为 `<redacted>`。它接受的参数和服务端相同。如果配置有问题，它仍会打印，然后以非 0 的退出码退出。

### CA 的密钥加密密钥（KEK）

服务端用一个 32 字节的密钥（KEK）加密每个项目的 CA 私钥，以及[批量任务](hosts.md#批量任务)里保存的命令。
提供 KEK 有三种方式：

- `PLATYPUS_CA_KEK`：64 个十六进制字符（`openssl rand -hex 32`）。
- `PLATYPUS_CA_KEK_FILE`：内容是这个值的文件（Docker 或 Kubernetes 的 secret）。
- `PLATYPUS_CA_KEK_FILE` 加上 `PLATYPUS_CA_KEK_GENERATE=1`：服务端第一次启动时创建这个文件。
  用容器时很方便；在生产环境里，请把它和数据目录放在不同的卷上。

三种都没有设置时，服务端在第一次启动时创建 `<data-dir>/ca.kek`，并在日志里给出警告，因为这时密钥和数据放在一起。

`--dev` 只是为了方便本地开发：允许跨域的 WebSocket 连接（用于 Vite 开发服务器），自动创建
`<data-dir>/ca.kek`，自动查找插件市场的索引。在容器里运行不需要它。

## platypus-server 的设置

| 命令行参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--config` | `PLATYPUS_CONFIG` |  | 可选的 YAML 配置文件。键就是设置名（例如 external-addr 或 external_addr）。优先级：命令行参数 &gt; 环境变量 &gt; 配置文件 &gt; 默认值。 |
| `--external-addr` | `PLATYPUS_EXTERNAL_ADDR` |  | agent 用来连接服务端的地址，也会写进 TLS 证书的 SAN。如果服务端在 NAT 后面，或者通过域名访问，它和 --listen 不同。留空：用这台机器的主 IP（没有路由时用 localhost）和端口 9443；设置了 --listen 时，用它的主机和端口。启动日志会写明用了哪个地址。除了第一次试用，请明确设置。 |
| `--data-dir` | `PLATYPUS_DATA_DIR` | `./data` | 保存数据的根目录：SQLite 数据库、录像、发布文件，以及可选的 TLS 证书。 |
| `--database-url` | `PLATYPUS_DATABASE_URL` |  | **机密** 服务端的数据库。留空（默认）时使用单个文件的 SQLite 数据库 &lt;data-dir&gt;/platypus.db，适合直接运行单个程序和小规模部署。填 postgres://user:pass@host:5432/dbname[?sslmode=require] 形式的 URL 则使用 PostgreSQL，用于高可用的多副本部署，见 docs/database.md。填 sqlite:/path 或 file: 形式的 URL 表示明确使用 SQLite。 |
| `--database-url-file` | `PLATYPUS_DATABASE_URL_FILE` |  | 从这个文件读取 --database-url（去掉末尾的换行），用于 Docker 或 Kubernetes 的 secret，因为 URL 里有 Postgres 的密码。不能和 --database-url 同时设置。 |
| `--database-max-connections` | `PLATYPUS_DATABASE_MAX_CONNECTIONS` | `30` | 这个服务端最多打开多少个数据库连接；超出的查询会等待空闲的连接。使用 PostgreSQL 时，所有副本的连接加起来必须小于它的 max_connections（默认 100），滚动更新期间会多运行一个副本，那时也不能超过。 |
| `--listen` | `PLATYPUS_LISTEN` |  | 监听地址。默认是 0.0.0.0:&lt;external-addr 的端口&gt;。 |
| `--listen-plain` | `PLATYPUS_LISTEN_PLAIN` |  | 在 --listen 上提供明文 HTTP（没有 TLS），用于前面有可信的反向代理、Ingress 或 CDN 终止 TLS 的情况。agent 连接和注册仍然是端到端加密的（Noise，固定的服务端密钥）；网页界面和 API 的 TLS 由代理负责。agent 与服务端之间的 mesh 连接需要服务端自己的 TLS，在这种方式下不能用。只有代理能连到这个地址时，才可以这样设置。 |
| `--shutdown-grace` | `PLATYPUS_SHUTDOWN_GRACE` | `20s` | 收到 SIGTERM 后，服务端开始收尾：/readyz 立刻返回 503，不再接受新的 agent 连接，并交出已有的 agent 连接（使用 --cluster 时交给其他副本）；正在处理的请求、终端和文件传输最多还有这么长时间，到时间会以 "connection moved" 为原因关闭。它要比编排工具强制结束进程的时限（Kubernetes 的 terminationGracePeriodSeconds、Docker 的停止超时）至少短 15 秒左右。见 docs/upgrading.md。 |
| `--trusted-proxy` | `PLATYPUS_TRUSTED_PROXIES` |  | 信任哪些反向代理（IP 或 CIDR，例如 10.0.0.0/8）用 X-Forwarded-For / X-Real-IP 请求头给出的客户端地址。登录限速、活动日志和注册记录都使用客户端地址。留空（默认）表示不信任任何代理：TCP 连接的对端地址就是客户端，忽略这些请求头。请填 Ingress 控制器或负载均衡器的地址范围，绝不要填 0.0.0.0/0。可以重复使用；在环境变量里用逗号分隔。 |
| `--allow-internal-address` | `PLATYPUS_ALLOW_INTERNAL_ADDRESS` |  | 允许服务端连接的内网地址（IP 或 CIDR，例如 10.0.5.20 或 10.0.5.0/24），用于项目的告警渠道（对这些地址也可以用明文的 http://），以及下载插件索引里列出的构建文件。渠道的 URL 由项目管理员填写，请求却从服务端所在的网络发出，所以默认拒绝环回、私有、链路本地和其他非公网地址。请只允许接收方的地址，不要允许整个网络。设置了 --alert-channel-proxy 时，也可以填完整的主机名，例如 chat.example.com，表示可以通过代理访问它；没有代理时，主机名不起作用。可以重复使用；在环境变量里用逗号分隔。见 docs/alerts.md。 |
| `--max-request-size` | `PLATYPUS_MAX_REQUEST_SIZE` | `1` | API 请求体的最大值，单位是 MiB，从 1 到 1024。更大的请求不会读取，直接返回 413。服务端处理请求体时，会把它放在内存里。写入主机的文件没有大小限制，因为它们是边接收边转发的；登录（16 KiB）、注册 agent 和安装插件（96 MiB）有各自的限制。 |
| `--agent-hostname` | `PLATYPUS_AGENT_HOSTNAMES` |  | 除了 --external-addr 里的主机和环回名称，agent 还可以用哪些主机名连接这个服务端。agent 会把它连接的主机名写进握手，不在允许范围内的主机名会被服务端拒绝。可以重复使用；在环境变量里用逗号分隔。 |
| `--feishu-webhook` | `PLATYPUS_FEISHU_WEBHOOK` |  | **机密** 飞书 / Lark 自定义机器人的 webhook URL。设置后，已批准的主机上线或离线时会向群里发消息。留空则不发外部通知。 |
| `--feishu-webhook-file` | `PLATYPUS_FEISHU_WEBHOOK_FILE` |  | 从这个文件读取 --feishu-webhook（去掉末尾的换行），例如 Docker 或 Kubernetes 的 secret。不能和 --feishu-webhook 同时设置。 |
| `--feishu-webhook-secret` | `PLATYPUS_FEISHU_WEBHOOK_SECRET` |  | **机密** 可选，飞书自定义机器人的签名密钥（“签名校验”下面显示的密钥）。机器人开启了签名校验时必须填写。 |
| `--feishu-webhook-secret-file` | `PLATYPUS_FEISHU_WEBHOOK_SECRET_FILE` |  | 从这个文件读取 --feishu-webhook-secret（去掉末尾的换行）。不能和 --feishu-webhook-secret 同时设置。 |
| `--web-url` | `PLATYPUS_WEB_URL` |  | 网页界面对外的地址，用来生成外部通知里的主机链接，例如 https://platypus.example.com。留空：https://&lt;external-addr&gt;。如果前面有终止 TLS 的代理，或者浏览器访问的地址和 --external-addr 不同，请明确设置。 |
| `--alert-channel-proxy` | `PLATYPUS_ALERT_CHANNEL_PROXY` |  | **机密** 项目的告警渠道通过哪个代理发送：http://、https:// 或 socks5://[user:password@]host:port 用于所有渠道，写成 kind=URL 则只用于一种渠道。多个之间用逗号分隔。只有已知服务的主机名和 --allow-internal-address 里的主机名会通过代理访问；允许的内网地址直接连接；代理出故障时，不会改成直接发送。留空则直接连接，不使用 HTTPS_PROXY。见 docs/alerts.md。 |
| `--alert-channel-proxy-file` | `PLATYPUS_ALERT_CHANNEL_PROXY_FILE` |  | 从这个文件读取 --alert-channel-proxy（去掉末尾的换行），例如 Docker 或 Kubernetes 的 secret。不能和 --alert-channel-proxy 同时设置。 |
| `--telegram-api-url` | `PLATYPUS_TELEGRAM_API_URL` |  | Telegram 告警渠道使用的、自己搭建的 Telegram Bot API 服务器，例如 http://telegram-bot-api:8081。服务端总是直接连接它，它在内网或者设置了 --alert-channel-proxy 时也一样。它会收到所有项目的机器人令牌。留空则使用 https://api.telegram.org。 |
| `--smtp-address` | `PLATYPUS_SMTP_ADDRESS` |  | 项目的邮件渠道使用的邮件服务器，例如 mail.example.com:587。项目管理员只能填写收件人。服务端总是直接连接它，它在内网时也一样。留空：不能发邮件。见 docs/alerts.md。 |
| `--smtp-tls` | `PLATYPUS_SMTP_TLS` | `starttls` | 怎样加密到 --smtp-address 的连接：starttls（通常是 587 端口）或 implicit（465 端口），两者都会检查证书；none 表示不加密，用于同一网络里不需要账号的中继服务器。 |
| `--smtp-username` | `PLATYPUS_SMTP_USERNAME` |  | 邮件服务器的账号。留空则不登录，直接发送。 |
| `--smtp-password` | `PLATYPUS_SMTP_PASSWORD` |  | **机密** --smtp-username 的密码。 |
| `--smtp-password-file` | `PLATYPUS_SMTP_PASSWORD_FILE` |  | 从这个文件读取 --smtp-password（去掉末尾的换行），例如 Docker 或 Kubernetes 的 secret。不能和 --smtp-password 同时设置。 |
| `--smtp-from` | `PLATYPUS_SMTP_FROM` |  | 邮件的发件人，例如 Platypus &lt;alerts@example.com&gt;。设置了 --smtp-address 时必须填写。 |
| `--smtp-hourly-limit` | `PLATYPUS_SMTP_HOURLY_LIMIT` | `200` | 每个项目一小时最多发多少封邮件，防止有人用服务端发垃圾邮件。发给 5 个收件人的一封邮件算 5 封。达到限额后，告警会等待，稍后再发。 |
| `--notify-title-template` | `PLATYPUS_NOTIFY_TITLE_TEMPLATE` |  | 主机上线和离线的外部通知使用的标题模板，格式是 Go text/template。留空则使用内置的中文标题。可用的字段和示例：docs/notifications.md。 |
| `--notify-body-template` | `PLATYPUS_NOTIFY_BODY_TEMPLATE` |  | 主机上线和离线的外部通知使用的正文模板，格式是 Go text/template。留空则使用内置的中文正文，包括主机、项目、系统、用户、IP 和时间。可用的字段和示例：docs/notifications.md。 |
| `--metrics-listen` | `PLATYPUS_METRICS_LISTEN` | `127.0.0.1:9464` | 内部的运维端口（明文 HTTP），提供 Prometheus 的 /metrics、/debug/pprof/ 下的 net/http/pprof，以及 /livez 和 /readyz 健康检查。不要让公网能访问它：默认只监听环回地址；在 Kubernetes 里监听 0.0.0.0:9464，并且只在集群内开放这个端口。留空或 off 表示关闭。--listen 上也有这两个健康检查。见 docs/observability.md。 |
| `--pyroscope-url` | `PLATYPUS_PYROSCOPE_URL` |  | 把持续性能剖析的数据（CPU、堆、goroutine、互斥锁、阻塞）推送到这个 Pyroscope 地址，例如 http://pyroscope:4040（也可以是 Grafana Cloud Profiles 或 Alloy 的 pyroscope.receive_http）。留空则不推送；--metrics-listen 上的 pprof 不受影响。链路追踪用标准的 OTEL_* 变量配置，不在这里设置。见 docs/observability.md。 |
| `--pyroscope-user` | `PLATYPUS_PYROSCOPE_USER` |  | --pyroscope-url 的 HTTP basic auth 用户名（例如 Grafana Cloud 的 stack user id）。 |
| `--pyroscope-password` | `PLATYPUS_PYROSCOPE_PASSWORD` |  | **机密** --pyroscope-url 的 HTTP basic auth 密码或 API 令牌。要和 --pyroscope-user 一起设置。 |
| `--pyroscope-password-file` | `PLATYPUS_PYROSCOPE_PASSWORD_FILE` |  | 从这个文件读取 --pyroscope-password（去掉末尾的换行）。不能和 --pyroscope-password 同时设置。 |
| `--pyroscope-tenant` | `PLATYPUS_PYROSCOPE_TENANT` |  | 多租户 Pyroscope 的租户 ID（X-Scope-OrgID）。 |
| `--mesh-project` | `PLATYPUS_MESH_PROJECT` | `default` | 服务端给自己签发的证书，由哪个项目的 CA 签名，这里填项目 ID。这些证书用于服务端自己的 TLS 端口和它的 mesh 节点。只有在“管理”→“设置”→“mesh 网络”里开启，mesh 网络才会运行。多数部署保持 default 就行。 |
| `--mcp-enabled` | `PLATYPUS_MCP_ENABLED` | `true` | 提供 Model Context Protocol 接口 /api/v1/mcp。AI 客户端（Claude Code、Cursor 或任何 MCP 客户端）用个人访问令牌连接它，按令牌所有者的角色列出项目和主机、列出进程、读取文件。--mcp-enabled=false（或 --no-mcp-enabled）表示关闭。见 docs/mcp.md。 |
| `--mcp-allow-exec` | `PLATYPUS_MCP_ALLOW_EXEC` |  | 在 /api/v1/mcp 上也提供 exec 工具：AI 客户端可以在令牌所有者有 hosts:exec 的主机上运行命令。默认关闭。见 docs/mcp.md。 |
| `--mcp-allow-actions` | `PLATYPUS_MCP_ALLOW_ACTIONS` |  | 在 /api/v1/mcp 上也提供 refresh_host_environment、refresh_command_history、refresh_host_ssh_audit、refresh_auth_events、refresh_host_autostart、refresh_host_containers、refresh_host_credential_files、refresh_host_network_security、refresh_host_package_audit、refresh_host_hardware、refresh_host_services、refresh_host_backups、refresh_host_developer_tools、refresh_host_git_repositories、refresh_host_file_integrity、refresh_host_neighbours、list_host_listeners 和 read_host_lists 工具。令牌所有者有 inventory:refresh 时，AI 客户端可以马上采集主机的环境、命令历史、SSH 审计、登录记录、自启动项、容器、凭据文件、网络安全、更新或硬件；所有者有 rpc:invoke 时，可以读取监听的端口、服务和软件包。默认关闭。见 docs/mcp.md。 |
| `--mcp-allow-secret-values` | `PLATYPUS_MCP_ALLOW_SECRET_VALUES` |  | 令牌所有者有 inventory:secrets 时，让他们的令牌通过 MCP 的主机资产工具看到环境变量的值、sshd 设置和 SSH 密钥选项里的命令，以及登录失败时输入的、可能是密码的用户名。默认关闭：通过 MCP 时所有值都会脱敏，所以不会发给 AI 模型的提供商。见 docs/mcp.md。 |
| `--resumable-pause` | `PLATYPUS_RESUMABLE_PAUSE` | `5s` | 可续传的插件任务在两段之间默认暂停多久（任务和定时任务可以在各自的请求里另外设置）。 |
| `--log-level` | `PLATYPUS_LOG_LEVEL` | `info` | 最低的日志级别：debug、info、warn 或 error（不区分大小写）。agent 转发来的日志不受它影响，由每个项目的转发级别决定。 |
| `--log-file` | `PLATYPUS_LOG_FILE` |  | 把 JSON 日志也写到这个文件（权限 0600），按大小轮转。留空（默认）时只把 JSON 日志写到标准输出，日志采集工具（Promtail、Alloy、Fluent Bit、Vector）读的就是它。见 docs/observability.md。 |
| `--log-file-max-size` | `PLATYPUS_LOG_FILE_MAX_SIZE` | `100` | --log-file 将要超过这个大小时轮转，单位是 MiB。 |
| `--log-file-max-backups` | `PLATYPUS_LOG_FILE_MAX_BACKUPS` | `5` | 保留多少个轮转出来的 --log-file 旧文件（&lt;file&gt;.1 是最新的）。0 表示不保留。 |
| `--plugin-index` | `PLATYPUS_PLUGIN_INDEX` |  | 插件市场索引的 URL（https://、http:// 或 file://）。留空表示没有插件市场，“插件市场”页面会说明这一点。索引可以在内网主机上；它列出的文件必须在同一台主机上、在公网地址上，或者在 --allow-internal-address 里的地址上；如果索引是 file://，文件必须在它所在的目录里。 |
| `--plugin-index-refresh-interval` | `PLATYPUS_PLUGIN_INDEX_REFRESH_INTERVAL` | `15m` | 多久重新获取一次插件市场的索引。0 表示不定期获取，仍然可以手动刷新。 |
| `--release-url` | `PLATYPUS_RELEASE_URL` | `https://github.com` | 从哪里下载与这个服务端版本相同的正式发布文件（&lt;url&gt;/&lt;repo&gt;/releases/download/&lt;version&gt;/）：安装链接和 agent 自己升级时用的 agent 程序，以及 ip2region 地理位置数据库。使用之前，每个文件都会与发布的校验和比对，并验证校验和的 Ed25519 签名；下载的文件缓存在 &lt;data-dir&gt; 下。目录结构相同的镜像站也可以用。&lt;data-dir&gt;/releases 下的 agent 程序，或者完整构建里内置的，优先于下载的。off 表示不下载。 |
| `--llm-base-url` | `PLATYPUS_LLM_BASE_URL` | `https://api.openai.com/v1` | 用来生成终端录像摘要的 API 地址，要与 OpenAI 的 API 兼容。 |
| `--llm-api-key` | `PLATYPUS_LLM_API_KEY` |  | **机密** --llm-base-url 的 API key。留空则不生成录像摘要。 |
| `--llm-api-key-file` | `PLATYPUS_LLM_API_KEY_FILE` |  | 从这个文件读取 --llm-api-key（去掉末尾的换行）。不能和 --llm-api-key 同时设置。 |
| `--llm-model` | `PLATYPUS_LLM_MODEL` | `gpt-4o-mini` | 发给 --llm-base-url 的模型名称。 |
| `--objects-backend` | `PLATYPUS_OBJECTS_BACKEND` | `local` | 大文件放在哪里，包括终端录像、缓存的 agent 程序和发布清单、运维人员自己发布的 agent 版本，以及插件市场的插件文件：local 放在 --data-dir 下；s3 放在兼容 S3 的存储桶里（AWS S3、MinIO、Cloudflare R2 等），多个服务端副本可以共用。切换之前，先用 'platypus-server objects migrate --to s3' 复制已有的文件。见 docs/object-storage.md。 |
| `--objects-s3-endpoint` | `PLATYPUS_OBJECTS_S3_ENDPOINT` |  | S3 服务的 URL，例如 https://s3.eu-west-1.amazonaws.com、http://minio:9000 或 https://&lt;account&gt;.r2.cloudflarestorage.com。只写 host[:port] 时使用 https。留空表示 AWS S3。 |
| `--objects-s3-region` | `PLATYPUS_OBJECTS_S3_REGION` |  | 存储桶所在的区域（例如 eu-west-1；R2 填 auto）。留空则由客户端自己查找。 |
| `--objects-s3-bucket` | `PLATYPUS_OBJECTS_S3_BUCKET` |  | --objects-backend s3 使用的存储桶。它必须已经存在：服务端会在启动时检查，但不会创建它。 |
| `--objects-s3-prefix` | `PLATYPUS_OBJECTS_S3_PREFIX` |  | 存储桶内的键前缀，这样一个存储桶可以给多个部署使用（例如 platypus/prod）。 |
| `--objects-s3-path-style` | `PLATYPUS_OBJECTS_S3_PATH_STYLE` |  | 使用路径形式的请求（http://host/bucket/key）。MinIO 和大多数自己搭建的服务需要它，AWS S3 和 R2 不需要。 |
| `--objects-s3-access-key-id` | `PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID` |  | 固定的 access key id。它和 --objects-s3-secret-access-key 都没有设置时，按 AWS 的标准顺序查找凭据：AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY、共享凭据文件，然后是实例或 pod 的身份（EC2、ECS、EKS IRSA）。 |
| `--objects-s3-access-key-id-file` | `PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID_FILE` |  | 从这个文件读取 --objects-s3-access-key-id（去掉末尾的换行）。不能和 --objects-s3-access-key-id 同时设置。 |
| `--objects-s3-secret-access-key` | `PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY` |  | **机密** 固定的 secret access key，要和 --objects-s3-access-key-id 一起设置。 |
| `--objects-s3-secret-access-key-file` | `PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY_FILE` |  | 从这个文件读取 --objects-s3-secret-access-key（去掉末尾的换行）。不能和 --objects-s3-secret-access-key 同时设置。 |
| `--objects-presign-ttl` | `PLATYPUS_OBJECTS_PRESIGN_TTL` | `0s` | 使用 --objects-backend s3 时，录像的“下载”按钮通过存储桶的预签名 URL 下载，URL 的有效期就是这个值（GET /api/v1/projects/:pid/recordings/:id/download_url），所以数据不经过服务端。浏览器必须能访问存储桶的地址。0（默认）表示所有下载都经过服务端。最长 168h。 |
| `--cluster` | `PLATYPUS_CLUSTER` |  | 作为多副本部署中的一个副本运行：agent 可以连接任何一个副本，发给某个 agent 的请求会转发到它所连接的副本，吊销和实时事件会传到所有副本，后台任务由选举出来的一个副本执行。需要 --database-url postgres://... 和 --objects-backend s3（否则服务端拒绝启动），以及 --replica-secret。见 docs/design/multi-replica.md。 |
| `--replica-id` | `PLATYPUS_REPLICA_ID` |  | 这个副本的 ID，在整个部署里不能重复，重启后也不能变（例如 StatefulSet 的 pod 名称）。留空：主机名。 |
| `--replica-listen` | `PLATYPUS_REPLICA_LISTEN` | `0.0.0.0:9444` | 使用 --cluster 时，副本之间的通道监听的地址。其他副本通过它访问连接在这个副本上的 agent。默认监听所有网卡：请让它监听只有其他副本能访问的内网地址（例如 10.0.3.7:9444），绝不要在公网上监听（这个通道的认证和加密只靠 --replica-secret）。 |
| `--replica-advertise` | `PLATYPUS_REPLICA_ADVERTISE` |  | 使用 --cluster 时，其他副本用来连接这个副本的地址（例如 pod IP 或它在 headless Service 里的名称，加上 --replica-listen 的端口）。留空：&lt;hostname&gt;:&lt;--replica-listen 的端口&gt;。 |
| `--replica-secret` | `PLATYPUS_REPLICA_SECRET` |  | **机密** 使用 --cluster 时，所有副本共用的密钥（至少 32 字节，太短时服务端拒绝启动；生成方法：openssl rand -hex 32）。它用来认证和加密副本之间的通道，也用来给文件预览的 URL 签名，这样任何一个副本都能接受。 |
| `--replica-secret-file` | `PLATYPUS_REPLICA_SECRET_FILE` |  | 从这个文件读取 --replica-secret（去掉末尾的换行）。不能和 --replica-secret 同时设置。 |
| `--agent-cert-ttl` | `PLATYPUS_AGENT_CERT_TTL` | `2160h` | agent 在注册和续期时得到的证书的有效期（2160h = 90 天；至少 1h）。有效期过了三分之二以后，在线的 agent 会通过已有的连接续期，密钥不变。离线时间超过有效期的 agent 不能续期，必须用新的安装命令重新注册。修改后只影响之后签发的证书。 |
| `--ca-kek` | `PLATYPUS_CA_KEK` |  | **机密** 加密 CA 私钥的 32 字节密钥，写成十六进制（64 个字符；生成方法：openssl rand -hex 32）。--ca-kek、--ca-kek-file 和 --dev 都没有设置时，服务端第一次启动时会创建 &lt;data-dir&gt;/ca.kek 并给出警告；在生产环境里，请不要把密钥放在数据卷上。 |
| `--ca-kek-file` | `PLATYPUS_CA_KEK_FILE` |  | 从这个文件读取 --ca-kek（去掉末尾的换行）。不能和 --ca-kek 同时设置。 |
| `--ca-kek-generate` | `PLATYPUS_CA_KEK_GENERATE` |  | --ca-kek-file 指定的文件还不存在时，在第一次启动时创建它（权限 0600），内容是新的随机密钥。在生产环境里，不要把这个文件放在数据卷上：两者都能读到的人，可以解开所有 CA 私钥。 |
| `--dev` | `PLATYPUS_DEV` |  | 开发模式：接受跨域的 WebSocket 连接（Vite 开发服务器），CA 的密钥使用 &lt;data-dir&gt;/ca.kek，并自动查找 &lt;data-dir&gt;/plugin-marketplace/index.json。绝不要在生产环境里开启。 |
| `--system-plugins-custom-key` | `PLATYPUS_SYSTEM_PLUGINS_CUSTOM_KEY` |  | &lt;data-dir&gt;/system-plugins/ 里可以放替换用的系统插件。如果其中的 publisher.pub 和服务端、agent 内置的系统发布者密钥不同，设置这一项才会接受。没有设置时，服务端遇到这样的替换会拒绝启动，这样，别人放到数据卷上的密钥就不会悄悄变成所有 agent 安装系统插件时信任的密钥。用这份源码构建的 agent 固定了内置密钥的 ID，所以自定义的密钥要有自己的 key id。用内置密钥签名的替换不需要设置这一项。 |
| `--bootstrap-admin-username` | `PLATYPUS_BOOTSTRAP_ADMIN_USERNAME` |  | 还没有任何真人用户时，在启动时创建的第一个管理员的用户名。要和 --bootstrap-admin-password（或 -file）一起设置。这样就不用在网页界面里创建第一个管理员；已有的管理员不会被修改。 |
| `--bootstrap-admin-password` | `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD` |  | **机密** 启动时创建的第一个管理员的密码。只有用户表里还没有真人账号时才会用到；之后重启不会重置已有用户的密码。 |
| `--bootstrap-admin-password-file` | `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD_FILE` |  | 从这个文件读取 --bootstrap-admin-password（去掉末尾的换行），例如 Docker 或 Kubernetes 的 secret。不能和 --bootstrap-admin-password 同时设置。 |
| `--bootstrap-project` | `PLATYPUS_BOOTSTRAP_PROJECT` |  | 启动时创建的项目的 slug，不存在时才创建；已有相同 slug 的项目时，直接使用它。留空时，启动时注册的注册令牌使用内置的默认项目（id 是 "default"）。 |
| `--bootstrap-project-name` | `PLATYPUS_BOOTSTRAP_PROJECT_NAME` |  | --bootstrap-project 创建的项目的显示名称。默认与 slug 相同。项目已经存在时忽略。 |
| `--bootstrap-enrollment-token` | `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN` |  | **机密** 启动时注册的、可以重复使用的注册令牌，格式是 plt_&lt;id&gt;.&lt;secret&gt;。填的就是令牌本身，它不会写进日志；同一个令牌已经有记录时，继续使用那条记录。 |
| `--bootstrap-enrollment-token-file` | `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_FILE` |  | 从这个文件读取 --bootstrap-enrollment-token（去掉末尾的换行），例如 Docker 或 Kubernetes 的 secret。不能和 --bootstrap-enrollment-token 同时设置。 |
| `--bootstrap-enrollment-token-ttl` | `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL` | `0s` | 启动时注册的注册令牌的有效期。0 表示永不过期。--bootstrap-enrollment-token 为空时忽略。 |
| `--bootstrap-enrollment-token-max-uses` | `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_MAX_USES` | `0` | 启动时注册的注册令牌最多可以使用多少次。0 表示不限次数。--bootstrap-enrollment-token 为空时忽略。 |
| `--bootstrap-enrollment-token-auto-approve` | `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE` |  | 用这个启动时注册的注册令牌注册的主机，自动获得批准，不需要管理员手动批准。--bootstrap-enrollment-token 为空时忽略。 |

## platypus-agent 的设置

agent 只读取命令行参数和环境变量，没有配置文件。注册以后，它使用数据目录里保存的身份，
所以只有第一次运行时才需要安装令牌。

Go 自己的 GOGC 变量对 agent 也有效。没有设置时，agent 用的是 50，而不是 Go 默认的 100：内存用得少一些，CPU 用得稍多一些。

| 命令行参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--install-token` | `PLATYPUS_INSTALL_TOKEN` |  | **机密** 第一次运行时使用的安装令牌（PAT）；注册以后忽略。可以在前面带上服务端地址，写成 'host:port@&lt;token&gt;'，也可以是以 'pinst_' 开头的一整段安装信息。同时写了位置参数时，以它为准。 |
| `<token>`（位置参数） |  |  | **机密** --install-token 的旧写法，已弃用；请用 --install-token 或 PLATYPUS_INSTALL_TOKEN。 |
| `--install-token-file` | `PLATYPUS_INSTALL_TOKEN_FILE` |  | 从这个文件读取安装令牌（去掉末尾的换行），例如 Docker 或 Kubernetes 的 secret。不能和位置参数或 PLATYPUS_INSTALL_TOKEN 同时使用。 |
| `--server` | `PLATYPUS_SERVER` |  | 服务端的地址。没有设置时，使用 --install-token 里带的地址（如果有），或者以前保存的地址。 |
| `--server-key` | `PLATYPUS_SERVER_KEY` |  | 服务端的连接公钥（base64url），安装命令里会给出。第一次注册时固定下来：不管中间有什么 TLS 代理，agent 只向持有这个密钥的服务端注册，也只和它连接。注册以后不再需要。 |
| `--tls-ca` | `PLATYPUS_TLS_CA` |  | 到服务端的 HTTPS 连接额外信任的 CA 证书，可以有多个，格式是 base64 编码的 PEM；系统自带的根证书仍然信任。只有服务端（或它前面的代理）使用私有 CA 时才需要。注册时会保存下来。 |
| `--tls-ca-file` | `PLATYPUS_TLS_CA_FILE` |  | 与 --tls-ca 相同，但从这个文件读取 PEM。 |
| `--data-dir` | `PLATYPUS_DATA_DIR` |  | 保存数据的根目录。默认是 ~/.platypus/agent（以 root 运行时是 /var/lib/platypus）。 |
| `--detach` |  |  | 启动后转到后台运行（setsid，父进程变为 init）。安装脚本会自动加上它；默认在前台运行。 |
| `--self-delete` |  |  | 转到后台后，删除安装时使用的临时程序文件。只对名为 platypus-agent-* 的临时文件有效。 |
| `--no-forwarding` | `PLATYPUS_AGENT_NO_FORWARDING` |  | 不管服务端怎样设置，都不通过这台主机转发端口。 |
| `--service` |  |  | 只用于 Windows，需要管理员身份。install：像第一次运行那样注册，然后作为服务 platypus-agent 运行，随 Windows 启动；如果以前手动启动过 agent，会沿用它的身份（见 --data-dir）。remove：删除这个服务和它的数据。 |
| `--metrics-listen` | `PLATYPUS_AGENT_METRICS_LISTEN` |  | 在这个地址上提供 Prometheus 的 /metrics、/livez 和 net/http/pprof（/debug/pprof/），使用明文 HTTP。默认关闭。没有设置 --metrics-allow-remote 时，只接受环回地址（127.0.0.1、[::1]、localhost）。 |
| `--metrics-allow-remote` | `PLATYPUS_AGENT_METRICS_ALLOW_REMOTE` |  | 允许 --metrics-listen 监听非环回地址。这个端口没有任何认证，只能在可信的网络里使用。 |
| `--log-format` | `PLATYPUS_AGENT_LOG_FORMAT` | `json` | agent 自己写到标准错误的日志的格式：json（每行一个 JSON 对象）或 text。转发给服务端的日志不受影响，转发级别由服务端按项目设置。 |
| `--pyroscope-url` | `PLATYPUS_AGENT_PYROSCOPE_URL` |  | 把持续性能剖析的数据（CPU、堆、goroutine、互斥锁、阻塞）推送到这个 Pyroscope 地址，例如 http://pyroscope:4040。默认关闭。链路追踪要用标准的 OTEL_* 变量另外开启。 |
| `--pyroscope-user` | `PLATYPUS_AGENT_PYROSCOPE_USER` |  | --pyroscope-url 的 HTTP basic auth 用户名。 |
| `--pyroscope-password` | `PLATYPUS_AGENT_PYROSCOPE_PASSWORD` |  | **机密** --pyroscope-url 的 HTTP basic auth 密码或 API 令牌。 |
| `--pyroscope-password-file` | `PLATYPUS_AGENT_PYROSCOPE_PASSWORD_FILE` |  | 从这个文件读取 --pyroscope-password（去掉末尾的换行）。不能和 --pyroscope-password 同时设置。 |
| `--pyroscope-tenant` | `PLATYPUS_AGENT_PYROSCOPE_TENANT` |  | 多租户 Pyroscope 的租户 ID（X-Scope-OrgID）。 |
| `--mesh-listen` |  |  | 接受其他 agent 的 mesh 连接的地址。留空则不接受。它和其他 mesh 参数目前都不起作用：agent 还不会加入 mesh 网络，而是直接连接服务端。 |
| `--mesh-discovery` |  | `true` | 开启局域网内的 mDNS 发现。 |
| `--mesh-discovery-interval` |  | `30` | mDNS 扫描的间隔（秒）。 |
| `--mesh-advertise` |  |  | 用这些地址代替自动得到的 mesh 监听地址，告诉其他节点。可以重复使用。 |
| `--peers` |  |  | 明确指定的 mesh 引导节点。可以重复使用。 |
