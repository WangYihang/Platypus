# 用 Docker Compose 部署

`deploy/compose/docker-compose.yml` 用发布的镜像运行 `platypus-server`。数据放在命名卷里，CA 的密钥加密密钥
（KEK）作为 Compose secret 传入。另外有两个可选的 profile：一个在本机运行可观测性组件，
一个在前面加上自动申请 HTTPS 证书的反向代理。

| 服务 | Profile | 对外端口 | 用途 |
|---|---|---|---|
| `platypus-server` | 始终运行 | `${PLATYPUS_BIND:-0.0.0.0}:${PLATYPUS_PORT:-9443}` | 网页界面、API、agent 连接、安装脚本（TLS） |
| `prometheus`、`loki`、`tempo`、`pyroscope` | `observability` | 无 | 指标、日志、链路追踪、性能剖析 |
| `grafana` | `observability` | `127.0.0.1:${GRAFANA_PORT:-3000}` | 仪表盘 |
| `caddy` | `proxy` | `80`、`443` | 用公开受信任的证书提供 TLS |

服务端的运维端口 9464（`/metrics`、`/debug/pprof/` 和健康检查）只能从 Compose 网络内访问，供 Prometheus 使用，
不会对外发布。如果要在源码目录里开发，请改用仓库根目录的 `docker-compose.dev.yml`：
它会构建镜像，并运行开发用的 agent 发布程序。

* [快速开始](#快速开始)
* [沿用简易 Compose 文件的数据](#沿用简易-compose-文件的数据)
* [配置](#配置)
* [升级](#升级)
* [备份和恢复](#备份和恢复)
* [可观测性 profile](#可观测性-profile)
* [反向代理 profile](#反向代理-profile)

如果服务端要接入你不信任的网络，请先看[安全加固](hardening.md)。

## 快速开始

需要 Docker 和 Compose 插件（用 `docker compose version` 检查），以及 `openssl`。先取得与你要运行的版本对应的
`deploy/` 目录，里面有 Compose 文件、相关配置和 Grafana 仪表盘：

```bash
git clone --depth 1 --branch v2.0.0-rc.1 https://github.com/WangYihang/Platypus
cd Platypus/deploy/compose
```

1. 写配置。复制示例文件，至少设置 `PLATYPUS_EXTERNAL_ADDR`，也就是 agent 连接的 `host:port`。
   它会写进服务端的 TLS 证书和每一个安装链接。

   ```bash
   cp .env.example .env
   echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 >> .env
   ```

2. 生成 KEK。所有项目 CA 的私钥都用它加密。服务端以 uid 65532 运行，这个用户必须能读到该文件：

   ```bash
   (umask 077 && mkdir -p secrets && openssl rand -hex 32 > secrets/ca.kek)
   sudo chown 65532:65532 secrets/ca.kek
   ```

   现在就备份这个文件，不要和数据卷的备份放在一起（见[下文](#备份和恢复)）。没有它，CA 私钥就没了，
   所有已注册的 agent 也跟着失效。

3. 启动，并等到状态变为健康：

   ```bash
   docker compose up -d --wait
   ```

4. 创建第一个管理员。打开 `https://<PLATYPUS_EXTERNAL_ADDR>/`，粘贴一次性密钥：

   ```bash
   docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
   ```

   镜像里没有 shell，所以 `docker compose exec ... cat` 用不了，要用 `docker compose cp`。
   有了管理员以后，这个文件会被删除。

   **无人值守的首次启动。** 如果想完全跳过网页上的初始化，在第一次运行 `docker compose up -d` 之前，
   在 `.env` 里设置 `PLATYPUS_BOOTSTRAP_*` 变量：

   ```dotenv
   PLATYPUS_BOOTSTRAP_ADMIN_USERNAME=admin
   PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD=change-me
   PLATYPUS_BOOTSTRAP_PROJECT=default
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN=plt_<id>.<secret>
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL=0s      # 0 = no expiry
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_MAX_USES=0  # 0 = unlimited
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE=true
   ```

   用下面的命令生成格式正确的令牌：

   ```bash
   python3 -c 'import base64, secrets; f=lambda: base64.b32encode(secrets.token_bytes(13)).decode().rstrip("=").lower()[:20]; print(f"plt_{f()}.{f()}")'
   ```

   服务端启动时会做三件事：创建第一个管理员（仅当还没有任何真人用户时）；如果 `PLATYPUS_BOOTSTRAP_PROJECT`
   指定的项目不存在，就创建它（`default` 是内置的）；把 `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN`
   的值原样登记为该项目的注册令牌。令牌的值不会写进日志。

   重启不会重复创建：已有的管理员不会被修改，已有的项目直接使用，ID、密钥和项目都相同的令牌也直接使用。
   如果令牌 ID 相同而其他内容对不上，服务端会启动失败。要更换令牌，改成新的值，并吊销旧令牌。

   管理员密码和令牌也可以来自 Compose secret，用 `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD_FILE` 和
   `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_FILE` 指定。`--bootstrap-*` 参数和其余的对应关系见
   [配置参考](../configuration.md)。

5. 添加主机。点击 **Enroll agent**，会得到一行要在主机上运行的命令。执行后，主机会在 *Hosts* 里等你点击
   **Approve** 批准；如果你事先允许它跳过批准，就不用等。主机会在一分钟内上线。

`docker compose ps` 显示健康状态。健康检查运行的是 `platypus-server healthcheck`，它会访问运维端口上的
`/readyz`，检查数据库、迁移和数据目录（见[可观测性](../observability.md#probe-contract)）。
日志以 JSON 格式写到标准输出，用 `docker compose logs -f platypus-server` 查看。每个容器的日志由 json-file
日志驱动保留 5 个文件，每个 50 MB。

## 沿用简易 Compose 文件的数据

[安装](install.md#docker-compose)里有一种更简单的方式：只用一个简易的 Compose 文件
`deploy/compose/quick/compose.yaml`，不需要下载源码。那种方式由服务端自己生成 KEK，放在 `platypus_platypus_key` 卷里，和数据在同一台机器上。
本文的配置使用相同的项目名和数据卷，所以会接着用那里的数据。这时不要执行第 2 步生成新的 KEK，
而是把原来的带过来（`<folder>` 是 `compose.yaml` 所在的目录）：

```bash
(umask 077 && mkdir -p secrets && docker compose -f <folder>/compose.yaml cp platypus-server:/home/nonroot/ca.kek - | tar -xO > secrets/ca.kek)
sudo chown 65532:65532 secrets/ca.kek
docker compose up -d --wait
```

新容器会替换旧容器。旧卷里的那份 KEK 会一直保留，直到你删除它：`docker volume rm platypus_platypus_key`。

## 配置

配置来自 `.env`（参考 `.env.example`）。[配置参考](../configuration.md)里的所有服务端设置，
也都可以写在覆盖文件的 `environment:` 下面。有几项由容器的目录和端口决定，已经在 Compose 文件里写死：
`PLATYPUS_LISTEN=0.0.0.0:9443`、`PLATYPUS_METRICS_LISTEN=0.0.0.0:9464`、`PLATYPUS_DATA_DIR=/app/data` 和
`PLATYPUS_CA_KEK_FILE=/run/secrets/platypus_ca_kek`。

| `.env` 变量 | 默认值 | 含义 |
|---|---|---|
| `PLATYPUS_VERSION` | `v2.0.0-rc.1` | 镜像标签。请固定为某个版本；`latest` 只跟随正式版（见[发布流程](../releasing.md)）。 |
| `PLATYPUS_IMAGE` | `ghcr.io/wangyihang/platypus-server` | 镜像地址，使用镜像站时修改。 |
| `PLATYPUS_EXTERNAL_ADDR` | `localhost:9443` | agent 连接的 `host:port`。 |
| `PLATYPUS_AGENT_HOSTNAMES` | | agent 还可以用哪些名称连接，用逗号分隔。 |
| `PLATYPUS_BIND`、`PLATYPUS_PORT` | `0.0.0.0`、`9443` | 服务端端口在宿主机上的监听地址和端口。 |
| `PLATYPUS_TRUSTED_PROXIES` | | 信任哪些代理用 `X-Forwarded-For` 给出的客户端地址，用逗号分隔（见[反向代理 profile](#反向代理-profile)）。 |
| `PLATYPUS_CA_KEK_SECRET` | `./secrets/ca.kek` | 宿主机上存放 KEK 的文件。 |
| `PLATYPUS_LOG_LEVEL` | `info` | |
| `PLATYPUS_PLUGIN_INDEX` | | 插件市场索引的 URL。 |
| `PLATYPUS_RELEASE_URL` | `https://github.com` | 从哪里下载 agent 和地理位置数据；`off` 表示不下载。 |
| `PLATYPUS_OBJECTS_*` | `local` | 把录像、agent 程序和插件文件存到兼容 S3 的存储桶，见[对象存储](../object-storage.md)。 |
| `PLATYPUS_CPUS`、`PLATYPUS_MEMORY` | `2`、`2g` | 资源上限。 |
| `COMPOSE_PROFILES` | | `observability`、`proxy`，或两个都写，用逗号分隔。 |

服务端容器以 uid 65532 运行，根文件系统只读，只有 `/app/data` 和一个很小的 `/tmp` 可写；没有任何 capability，
并启用 `no-new-privileges`。容器退出后会自动重启，除非是你停止的。执行 `docker compose stop` 时，
它有 40 秒时间处理完现有连接。

其他密钥的用法和 KEK 一样：添加一个 Compose secret，再让对应设置的 `_FILE` 变量指向它。例如，在 Compose
文件旁边新建 `docker-compose.override.yml`（Compose 会自动读取）：

```yaml
services:
  platypus-server:
    secrets: [llm_api_key]
    environment:
      PLATYPUS_LLM_API_KEY_FILE: /run/secrets/llm_api_key
secrets:
  llm_api_key:
    file: ./secrets/llm_api_key   # chown 65532 like ca.kek
```

这套 Compose 配置只运行一个服务端。多副本（见[多副本设计](../design/multi-replica.md)，`--cluster`）还会在
`--replica-listen` 上打开副本之间的通道，默认监听所有网卡的 9444 端口。如果你在多台主机上用 Compose
运行多个副本，请注意：

- 让它监听其他副本能访问到的内网地址（`PLATYPUS_REPLICA_LISTEN: 10.0.3.7:9444`）；
- 不要在公网网卡上发布这个端口（`ports:`）；
- 所有副本使用同一个密钥，至少 32 字节（`openssl rand -hex 32`）。密钥太短，服务端会拒绝启动。

## 升级

1. 阅读[更新日志](../../CHANGELOG.md)中从当前版本到新版本的内容，并[备份](#备份和恢复)数据卷。
2. 换成新版本的 `deploy/` 目录，因为配置和仪表盘可能有变化。`.env`、`secrets/` 和你自己的
   `docker-compose.override.yml` 不在 Git 里，会原样保留：

   ```bash
   git fetch --depth 1 origin tag <new version>
   git checkout <new version>
   ```

3. 把 `.env` 里的 `PLATYPUS_VERSION` 改成新的标签，然后运行：

   ```bash
   docker compose pull
   docker compose up -d --wait
   ```

4. [升级 agent](upgrading.md#升级-agent)。v2.0.0-rc.1 的 agent 必须在注册后 30 天内升级。

升级就是一次重启。Compose 只运行一个服务端，没有别的可以接替，所以新容器启动期间会中断几秒。
执行 `docker compose up` 时，旧容器收到 SIGTERM，最多用 `PLATYPUS_SHUTDOWN_GRACE`（20 秒）收尾：
处理完正在进行的请求，通知 agent 重新连接。到时间还开着的终端会关闭，并显示 “connection moved” 消息，重新打开即可。

数据库迁移在启动时执行，完成之前 `/readyz` 和健康检查都不会通过。agent 会自己重新连接。
迁移不能撤销，要退回旧版本，只能恢复升级前的备份。更多内容见[升级服务端](upgrading.md)。

## 备份和恢复

完整的备份有两部分，必须放在**不同**的地方：数据卷（数据库、录像、TLS 密钥、agent 连接用的密钥）和 KEK。
同时拿到两者的人，能解开所有 CA 私钥；丢了 KEK，CA 私钥也就没了。

数据卷叫 `platypus_platypus_data`（Compose 项目名是 `platypus`）。要得到一致的 SQLite 数据库副本，
请先停止服务端：

```bash
docker compose stop platypus-server
docker run --rm -v platypus_platypus_data:/data:ro -v "$PWD":/backup alpine:3.22 \
  tar czf /backup/platypus-data-$(date +%F).tar.gz -C /data .
docker compose start platypus-server
chmod 600 platypus-data-*.tar.gz
```

备份文件写在当前目录，里面有密码哈希和密钥，请随后把它移到你存放备份的地方。

恢复时使用全新的数据卷，并把做这份备份时使用的 KEK 放在 `secrets/ca.kek`：

```bash
docker compose down
docker volume rm platypus_platypus_data
docker compose up --no-start
docker run --rm -v platypus_platypus_data:/data -v "$PWD":/backup:ro alpine:3.22 \
  tar xzpf /backup/platypus-data-<date>.tar.gz -C /data
docker compose up -d --wait
```

## 可观测性 profile

`observability` 这个 profile 会加上 Prometheus、Loki、Tempo、Pyroscope 和 Grafana，并且已经为这个服务端配置好。
在 `.env` 里打开：

```bash
COMPOSE_PROFILES=observability
PLATYPUS_OBSERVABILITY=1
```

然后运行 `docker compose up -d --wait`。如果只想临时用一次，运行
`PLATYPUS_OBSERVABILITY=1 docker compose --profile observability up -d`。

| 数据 | 传输方式 | 服务端设置 |
|---|---|---|
| 指标 | Prometheus 每 15 秒抓取一次 `platypus-server:9464/metrics` | 始终开启 |
| 链路追踪 | 通过 OTLP/HTTP 发给 Tempo | `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://tempo:4318/v1/traces` |
| 日志 | 通过 OTLP/HTTP 发给 Loki 自带的 OTLP 接口，包括服务端自己的日志和 agent 转发来的日志 | `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://loki:3100/otlp/v1/logs` |
| 性能剖析 | 每 15 秒推送给 Pyroscope | `PLATYPUS_PYROSCOPE_URL=http://pyroscope:4040` |

`PLATYPUS_OBSERVABILITY=1` 会填好右列的三个服务端设置；留空的设置不会启用。如果你在 `.env` 里自己设置了其中某一个，
就以你的为准。所以不管用不用这个 profile，服务端都可以把某类数据发到别的后端，例如 Grafana Cloud 或
OpenTelemetry Collector。`OTEL_RESOURCE_ATTRIBUTES`（默认 `deployment.environment.name=production`）会直接传给服务端；
采样等其他 `OTEL_*` 设置，请写在覆盖文件里。所有变量见[可观测性](../observability.md)。

Grafana 监听 `127.0.0.1:3000`（端口由 `GRAFANA_PORT` 设置），用 `ssh -L 3000:127.0.0.1:3000 <host>` 访问。
第一次登录用 `admin`/`admin`（或 `GRAFANA_ADMIN_USER` / `GRAFANA_ADMIN_PASSWORD`），登录后会要求设置新密码。
**Platypus** 文件夹里有两个仪表盘：

- **Platypus / Server**：HTTP 流量、延迟和错误，agent 连接，服务端到 agent 的 RPC 速率、错误和延迟，插件调用，
  可续传的任务，日志的接收和丢弃，数据库，Go 运行时，以及服务端的日志。
- **Platypus / Fleet**：按操作系统和版本统计的已注册和已连接的 agent，连接断开和重连的频率，插件和 RPC 的使用情况，
  agent 日志的转发和丢弃，agent 转发来的日志，以及警告和错误最多的主机。

在 Grafana 里，可以从日志跳到对应的链路（`trace_id`），也可以从链路跳回日志。在 Loki 里，流标签有
`service_name`、`service`（`platypus-server` 或 `platypus-agent`）和 `source`（`agent` 或 `plugin`）；
`project`、`hostname`、`host_id`、`agent_id` 和 `plugin` 是结构化元数据。例如：

```logql
{service_name="platypus-server", service="platypus-agent"} | hostname="web-01"
```

Prometheus 的数据保留 15 天（`PROMETHEUS_RETENTION`），Loki 和 Tempo 保留 14 天，各自使用单独的命名卷。
Prometheus 只抓取服务端自己的指标。agent 只有设置了 `--metrics-listen` 才会在自己的主机上提供指标。

Grafana 的预置配置（`deploy/grafana/provisioning`）和仪表盘（`deploy/grafana/dashboards`）与
[Helm chart](deploy-kubernetes.md#可观测性) 共用，chart 里放的是副本（用 `scripts/task gen -- helm` 生成；
两边不一致时 `task lint` 会失败）。数据源文件从 Grafana 的环境变量 `PLATYPUS_PROMETHEUS_URL`、
`PLATYPUS_LOKI_URL`、`PLATYPUS_TEMPO_URL` 和 `PLATYPUS_PYROSCOPE_URL` 读取地址。仪表盘通过变量选择数据源，
默认是预置的 UID（`prometheus`、`loki`），所以也能用在你已有的 Grafana 里：导入 JSON，
再在每个仪表盘顶部选择数据源。

## 反向代理 profile

`proxy` 这个 profile 会在服务端前面加上 [Caddy](https://caddyserver.com)。Caddy 从 Let's Encrypt 为
`PLATYPUS_DOMAIN` 申请公开受信任的证书，所以该域名必须解析到这台机器，并且外部能访问它的 80 和 443 端口。
Caddy 把所有请求转发给服务端，包括 agent 的 WebSocket。不管代理能看到什么，agent 连接始终在 Noise
会话里端到端加密（见 [agent 连接](../agent-link.md#running-behind-a-tls-terminating-proxy)）。

```bash
COMPOSE_PROFILES=proxy
PLATYPUS_DOMAIN=platypus.example.com
PLATYPUS_EXTERNAL_ADDR=platypus.example.com:443
PLATYPUS_BIND=127.0.0.1        # the server's own port stays private
```

修改以后生成的安装命令会使用新地址。用旧地址注册的 agent 需要重新安装。

服务端默认不信任任何代理的 `X-Forwarded-For` 请求头。所以有 Caddy 时，所有请求看起来都来自 Caddy 的地址，
登录限速和审计日志无法区分不同的客户端。要记录客户端的真实地址，在覆盖文件里给 Caddy 指定一个 Compose
网络内的固定地址，再把它写进 `PLATYPUS_TRUSTED_PROXIES`：

```yaml
# docker-compose.override.yml
networks:
  default:
    ipam:
      config: [{subnet: 172.30.0.0/24}]
services:
  caddy:
    networks:
      default: {ipv4_address: 172.30.0.10}
```

```bash
PLATYPUS_TRUSTED_PROXIES=172.30.0.10
PLATYPUS_BIND=127.0.0.1
```

只写 Caddy 的地址，不要写整个子网：连到已发布端口的请求，来源可能是这个网络的网关地址；
而受信任的地址可以随意声称客户端是谁。

Caddy 在 Compose 网络内用 TLS 连接服务端，证书是服务端自己签的，Caddy 不验证它
（`deploy/compose/config/Caddyfile`）。如果这一段不想用 TLS，在覆盖文件里给服务端设置
`PLATYPUS_LISTEN_PLAIN: "1"`，并把 `reverse_proxy` 的目标改成 `http://platypus-server:9443`。
这样做以后，[mesh](../agent-link.md#the-mesh)（默认关闭）就不能用了。
