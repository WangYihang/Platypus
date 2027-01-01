# 用 Docker Compose 部署

`deploy/compose/docker-compose.yml` 用发布的镜像运行 `platypus-server`。数据放在命名卷中，CA 的密钥加密密钥
（KEK）作为 Compose secret 传入。另外有两个可选的 profile：一个在本机运行可观测性组件，
一个在前面加上自动申请 HTTPS 证书的反向代理。

| 服务 | Profile | 对外端口 | 用途 |
|---|---|---|---|
| `platypus-server` | 始终运行 | `${PLATYPUS_BIND:-0.0.0.0}:${PLATYPUS_PORT:-9443}`，TCP 和 UDP | 网页界面、API、agent 连接、安装脚本（TLS）；UDP 只用来告诉 agent [主机的公网地址](hosts.md#公网地址) |
| `prometheus`、`loki`、`tempo`、`pyroscope` | `observability` | 无 | 指标、日志、链路追踪、性能剖析 |
| `grafana` | `observability` | `127.0.0.1:${GRAFANA_PORT:-3000}` | 仪表盘 |
| `caddy` | `proxy` | `80`、`443` | 用公开受信任的证书提供 TLS |
| `postgres` | [`postgres.yml`](#postgresql) | 无 | 代替 SQLite 的数据库 |

服务端的运维端口 9464（`/metrics`、`/debug/pprof/` 和健康检查）只能从 Compose 网络内访问，供 Prometheus 使用，
不会对外发布。如需在源码目录中开发，请改用仓库根目录的 `docker-compose.dev.yml`：
它会构建镜像，并运行开发用的 agent 发布程序。

* [快速开始](#快速开始)
* [沿用简易 Compose 文件的数据](#沿用简易-compose-文件的数据)
* [配置](#配置)
* [PostgreSQL](#postgresql)
* [升级](#升级)
* [备份和恢复](#备份和恢复)
* [可观测性 profile](#可观测性-profile)
* [反向代理 profile](#反向代理-profile)

将服务端接入不受信任的网络之前，请先阅读[安全加固](hardening.md)。

## 快速开始

需要 Docker 和 Compose 插件（用 `docker compose version` 检查），以及 `openssl`。先下载最新版本的压缩包，
里面有写明版本号的 Compose 文件、相关配置和 Grafana 仪表盘：

```bash
curl -fsSL https://github.com/WangYihang/Platypus/releases/latest/download/platypus-compose.tar.gz | tar -xz
cd platypus/compose
```

要安装指定的版本（v2.1.0 或更新），请将地址中的 `latest/download` 替换为 `download/<version>`。

1. 设置配置项。复制示例文件，至少设置 `PLATYPUS_EXTERNAL_ADDR`，即 agent 连接的 `host:port`。
   该地址会写入服务端的 TLS 证书和所有安装链接。

   ```bash
   cp .env.example .env
   echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 >> .env
   ```

2. 生成 KEK。所有项目 CA 的私钥都用它加密。服务端以 uid 65532 运行，这个用户必须能读到该文件：

   ```bash
   (umask 077 && mkdir -p secrets && openssl rand -hex 32 > secrets/ca.kek)
   sudo chown 65532:65532 secrets/ca.kek
   ```

   丢失该文件后，CA 私钥将无法解密，所有已注册的 agent 随之失效。[备份](backup.md)中包含该文件；
   首次备份之前，请在其他位置保存一份副本。

3. 启动，并等到状态变为健康：

   ```bash
   docker compose up -d --wait
   ```

4. 创建第一个管理员。打开 `https://<PLATYPUS_EXTERNAL_ADDR>/`，粘贴一次性密钥：

   ```bash
   docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
   ```

   镜像中没有 shell，因此无法使用 `docker compose exec ... cat`，请使用 `docker compose cp`。
   创建管理员后，该文件会被删除。

   **无人值守的首次启动。** 如果想完全跳过网页上的初始化，在第一次运行 `docker compose up -d` 之前，
   在 `.env` 中设置 `PLATYPUS_BOOTSTRAP_*` 变量：

   ```dotenv
   PLATYPUS_BOOTSTRAP_ADMIN_USERNAME=admin
   PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD=change-me-to-a-long-one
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

   服务端启动时会执行三项操作：创建第一个管理员（仅当尚无任何用户账号时）；如果 `PLATYPUS_BOOTSTRAP_PROJECT`
   指定的项目不存在，则创建该项目（`default` 是内置的）；把 `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN`
   的值原样登记为该项目的注册令牌。令牌的值不会写进日志。

   重启不会重复创建：已有的管理员不会被修改，已有的项目直接使用，ID、密钥和项目都相同的令牌也直接使用。
   如果令牌 ID 相同而其他内容不一致，服务端会启动失败。如需更换令牌，请改为新的值，并吊销旧令牌。

   管理员密码和令牌也可以来自 Compose secret，用 `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD_FILE` 和
   `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_FILE` 指定。`--bootstrap-*` 参数和其余的对应关系见
   [配置参考](configuration.md)。

5. 添加主机。点击**添加主机**，获取一条需在主机上运行的命令。运行后，主机在*主机*页面等待**批准**；
   如果已事先允许跳过批准，则无需等待。主机会在一分钟内上线。

`docker compose ps` 显示健康状态。健康检查运行的是 `platypus-server healthcheck`，该命令会访问运维端口上的
`/readyz`，检查数据库、迁移和数据目录（见[可观测性](observability.md#健康检查)）。
日志以 JSON 格式写到标准输出，用 `docker compose logs -f platypus-server` 查看。每个容器的日志由 json-file
日志驱动保留 5 个文件，每个 50 MB。

## 沿用简易 Compose 文件的数据

[安装](install.md#docker-compose)中有一种更简单的方式：只用一个简易的 Compose 文件
`compose.yaml`。采用该方式时，KEK 由服务端生成，保存在 `platypus_platypus_key` 卷中，与数据位于同一台机器上。
本文的配置使用相同的项目名和数据卷，因此会沿用原有数据。此时不要执行第 2 步生成新的 KEK，
而应复制原有的 KEK（`<folder>` 是 `compose.yaml` 所在的目录）：

```bash
(umask 077 && mkdir -p secrets && docker compose -f <folder>/compose.yaml cp platypus-server:/home/nonroot/ca.kek - | tar -xO > secrets/ca.kek)
sudo chown 65532:65532 secrets/ca.kek
docker compose up -d --wait
```

新容器会替换旧容器。旧卷中的那份 KEK 会一直保留，直到你删除它：`docker volume rm platypus_platypus_key`。

## 配置

配置来自 `.env`（参考 `.env.example`）。[配置参考](configuration.md)中的所有服务端设置，
也都可以写在覆盖文件的 `environment:` 下面。有几项由容器的目录和端口决定，已在 Compose 文件中固定：
`PLATYPUS_LISTEN=0.0.0.0:9443`、`PLATYPUS_METRICS_LISTEN=0.0.0.0:9464`、`PLATYPUS_DATA_DIR=/app/data` 和
`PLATYPUS_CA_KEK_FILE=/run/secrets/platypus_ca_kek`。

| `.env` 变量 | 默认值 | 含义 |
|---|---|---|
| `PLATYPUS_VERSION` | `v2.13.0` | 镜像标签。请固定为某个版本；`latest` 只跟随正式版（见[发布流程](../releasing.md)）。 |
| `PLATYPUS_IMAGE` | `ghcr.io/wangyihang/platypus-server` | 镜像地址，使用镜像站时修改。 |
| `PLATYPUS_EXTERNAL_ADDR` | `localhost:9443` | agent 连接的 `host:port`。 |
| `PLATYPUS_AGENT_HOSTNAMES` | | agent 还可以用哪些名称连接，用逗号分隔。 |
| `PLATYPUS_BIND`、`PLATYPUS_PORT` | `0.0.0.0`、`9443` | 服务端端口在宿主机上的监听地址和端口。 |
| `PLATYPUS_TRUSTED_PROXIES` | | 受信任的代理，服务端采用其 `X-Forwarded-For` 中的客户端地址，用逗号分隔（见[反向代理 profile](#反向代理-profile)）。 |
| `PLATYPUS_CA_KEK_SECRET` | `./secrets/ca.kek` | 宿主机上存放 KEK 的文件。 |
| `PLATYPUS_LOG_LEVEL` | `info` | |
| `PLATYPUS_PLUGIN_INDEX` | | 插件市场索引的 URL。 |
| `PLATYPUS_RELEASE_URL` | `https://github.com` | agent 和地理位置数据的下载地址；`off` 表示不下载。 |
| `PLATYPUS_OBJECTS_*` | `local` | 把录像、agent 程序和插件文件存到兼容 S3 的存储桶，见[对象存储](object-storage.md)。 |
| `PLATYPUS_CPUS`、`PLATYPUS_MEMORY` | `2`、`2g` | 资源上限。 |
| `COMPOSE_FILE` | `docker-compose.yml` | 设为 `docker-compose.yml:postgres.yml` 时使用 [PostgreSQL](#postgresql)。 |
| `PLATYPUS_POSTGRES_MEMORY` | `2g` | PostgreSQL 的内存。 |
| `COMPOSE_PROFILES` | | `observability`、`proxy`，或两个都写，用逗号分隔。 |

服务端容器以 uid 65532 运行，根文件系统只读，只有 `/app/data` 和一个很小的 `/tmp` 可写；没有任何 capability，
并启用 `no-new-privileges`。容器退出后会自动重启，手动停止的除外。执行 `docker compose stop` 时，
容器有 40 秒时间处理完现有连接。

其他机密信息的用法和 KEK 一样：添加一个 Compose secret，再让对应设置的 `_FILE` 变量指向它。例如，在 Compose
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

## PostgreSQL

[500 台主机以内](performance.md#sqlite-还是-postgresql)，SQLite 就够用。主机更多时，可以在服务端旁边运行 PostgreSQL：

1. 生成 secret 文件，内容是一个 URL，其中的密码只在这里使用。服务端以 uid 65532 运行，必须能读取这个文件：

   ```bash
   (umask 077 && echo "postgres://platypus:$(openssl rand -hex 32)@postgres:5432/platypus?sslmode=disable" > secrets/database-url)
   sudo chown 65532:65532 secrets/database-url
   ```

2. 在 `.env` 中加上这一行：

   ```bash
   COMPOSE_FILE=docker-compose.yml:postgres.yml
   ```

   加上这一行后，Compose 不再自动读取 `docker-compose.override.yml`。如果你有这个文件，请在末尾加上
   `:docker-compose.override.yml`。

3. 如果是新的服务端，运行 `docker compose up -d --wait`。如果 SQLite 中已有数据，请在服务端停止时把数据迁移过来：

   ```bash
   docker compose stop platypus-server
   docker compose up -d --wait postgres
   docker compose run --rm platypus-server db migrate-to-postgres \
     --from /app/data/platypus.db --to "$(sudo cat secrets/database-url)"
   docker compose up -d --wait
   ```

   在一次测试中，1,000 台主机的 11 GB 数据用了 6 分钟。SQLite 文件仍保留在数据卷中。要换回 SQLite，从 `.env` 中删除这一行即可，
   但迁移之后产生的数据会丢失。

PostgreSQL 默认使用 2 GB 内存，[它的设置](database.md#postgresql-的设置)根据内存自动算出。机器内存充足时，可以在 `.env` 中调大，例如
`PLATYPUS_POSTGRES_MEMORY=8g`。密码只在创建数据库时生效：之后只修改文件中的密码，服务端会无法连接数据库。

**备份**：`platypus-server backup` 不包含这个数据库，需要另外导出：

```bash
docker compose exec -T postgres pg_dump -U platypus -Fc platypus > platypus.dump
```

导出的文件没有加密。其余内容见 [PostgreSQL 和 S3](backup.md#postgresql-和-s3)。

**PostgreSQL 的新主版本**不能读取旧版本的数据文件，需要先导出，再导入：

```bash
docker compose stop platypus-server
docker compose exec -T postgres pg_dump -U platypus -Fc platypus > platypus.dump
docker compose exec -T postgres pg_restore --list < platypus.dump > /dev/null && echo readable
docker compose down
docker volume rm platypus_postgres_data        # the old database: only once the dump is safe
# set PLATYPUS_POSTGRES_IMAGE in .env to the new version
docker compose up -d --wait postgres
docker compose exec -T postgres pg_restore -U platypus -d platypus --exit-on-error < platypus.dump
docker compose up -d --wait
```

恢复备份时也使用最后三条命令。小版本升级（例如从 17.12 到 17.13）不需要导出。

## 升级

最简单的是在这个目录中运行[一条命令](upgrading.md#用一条命令升级)：该命令会备份并升级，新版本无法启动时自动退回。
该命令只修改 `.env` 中的 `PLATYPUS_VERSION`，因此如果更新日志说明 Compose 文件有变化，还需执行第 2 步。手动升级的步骤：

1. 阅读[更新日志](../../CHANGELOG.md)中从当前版本到新版本的内容，并[备份](backup.md)服务端。
2. 在这个目录中，把新版本的压缩包解压到旧文件上。Compose 文件、`config/` 和仪表盘会被替换，
   你在其中做的修改也会丢失；`.env`、`secrets/ca.kek` 和你自己的 `docker-compose.override.yml` 会原样保留：

   ```bash
   curl -fsSL https://github.com/WangYihang/Platypus/releases/latest/download/platypus-compose.tar.gz | tar -xz -C ../..
   ```

   如果你按 v2.0.0 的说明使用 Git 仓库，请改为运行 `git fetch --depth 1 origin tag <new version>` 和
   `git checkout <new version>`。

3. 把 `.env` 中的 `PLATYPUS_VERSION` 改成新的标签，然后运行：

   ```bash
   docker compose pull
   docker compose up -d --wait
   ```

4. [升级 agent](upgrading.md#升级-agent)。

升级时服务端会重新启动。Compose 只运行一个服务端，没有其他副本可以接管，因此新容器启动期间服务会中断几秒。
执行 `docker compose up` 时，旧容器收到 SIGTERM，最多用 `PLATYPUS_SHUTDOWN_GRACE`（20 秒）排空：
处理完正在进行的请求，通知 agent 重新连接。已打开的终端会立即结束，重启后可在原标签页中打开新的终端。

数据库迁移在启动时执行，完成之前 `/readyz` 和健康检查都不会通过。agent 会自动重新连接。
退回旧版本的方法和其他内容见[升级服务端](upgrading.md)。

## 备份和恢复

`platypus-server backup` 在服务端运行时，将数据和 KEK 写入一个加密文件，`restore` 用于恢复。
Compose 中的用法和每晚自动备份的脚本见[备份和恢复服务端](backup.md)。

## 可观测性 profile

`observability` 这个 profile 会加上 Prometheus、Loki、Tempo、Pyroscope 和 Grafana，并且已经为这个服务端配置好。
在 `.env` 中打开：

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

`PLATYPUS_OBSERVABILITY=1` 会填好右列的三个服务端设置；留空的设置不会启用。如果在 `.env` 中单独设置了其中某一项，
则以该设置为准。因此，无论是否使用该 profile，服务端均可将某类数据发送到其他后端，例如 Grafana Cloud 或
OpenTelemetry Collector。`OTEL_RESOURCE_ATTRIBUTES`（默认 `deployment.environment.name=production`）会直接传给服务端；
采样等其他 `OTEL_*` 设置，请写在覆盖文件中。所有变量见[可观测性](observability.md)。

Grafana 监听 `127.0.0.1:3000`（端口由 `GRAFANA_PORT` 设置），用 `ssh -L 3000:127.0.0.1:3000 <host>` 访问。
第一次登录用 `admin`/`admin`（或 `GRAFANA_ADMIN_USER` / `GRAFANA_ADMIN_PASSWORD`），登录后会要求设置新密码。
**Platypus** 文件夹中有两个仪表盘：

- **Platypus / Server**：HTTP 流量、延迟和错误，agent 连接，服务端到 agent 的 RPC 速率、错误和延迟，插件调用，
  可续传的任务，日志的接收和丢弃，数据库，Go 运行时，以及服务端的日志。
- **Platypus / Fleet**：按操作系统和版本统计的已注册和已连接的 agent，连接断开和重连的频率，插件和 RPC 的使用情况，
  agent 日志的转发和丢弃，agent 转发来的日志，以及警告和错误最多的主机。

在 Grafana 中，可以从日志跳到对应的链路（`trace_id`），也可以从链路跳回日志。在 Loki 中，流标签有
`service_name`、`service`（`platypus-server` 或 `platypus-agent`）和 `source`（`agent` 或 `plugin`）；
`project`、`hostname`、`host_id`、`agent_id` 和 `plugin` 是结构化元数据。例如：

```logql
{service_name="platypus-server", service="platypus-agent"} | hostname="web-01"
```

Prometheus 的数据保留 15 天（`PROMETHEUS_RETENTION`），Loki 和 Tempo 保留 14 天，各自使用单独的命名卷。
Prometheus 只抓取服务端自己的指标。agent 只有设置了 `--metrics-listen` 才会在自己的主机上提供指标。

Grafana 的预置配置（`deploy/grafana/provisioning`）和仪表盘（`deploy/grafana/dashboards`）与
[Helm chart](deploy-kubernetes.md#可观测性) 共用，chart 中放的是副本（用 `scripts/task gen -- helm` 生成；
两边不一致时 `task lint` 会失败）。数据源文件从 Grafana 的环境变量 `PLATYPUS_PROMETHEUS_URL`、
`PLATYPUS_LOKI_URL`、`PLATYPUS_TEMPO_URL` 和 `PLATYPUS_PYROSCOPE_URL` 读取地址。仪表盘通过变量选择数据源，
默认是预置的 UID（`prometheus`、`loki`），所以也能用在你已有的 Grafana 中：导入 JSON，
再在每个仪表盘顶部选择数据源。

## 反向代理 profile

`proxy` 这个 profile 会在服务端前面加上 [Caddy](https://caddyserver.com)。Caddy 从 Let's Encrypt 为
`PLATYPUS_DOMAIN` 申请公开受信任的证书，所以该域名必须解析到这台机器，并且外部能访问它的 80 和 443 端口。
Caddy 把所有请求转发给服务端，包括 agent 的 WebSocket。无论代理能读取哪些内容，agent 连接始终在 Noise
会话中端到端加密（见 [agent 连接](agent-link.md#在终止-tls-的代理后面运行)）。

```bash
COMPOSE_PROFILES=proxy
PLATYPUS_DOMAIN=platypus.example.com
PLATYPUS_EXTERNAL_ADDR=platypus.example.com:443
PLATYPUS_BIND=127.0.0.1        # the server's own port stays private
```

Caddy 不转发 UDP 443，所以 agent 只能根据连接（需要按下文设置可信代理）或通过网站得到
[公网地址](hosts.md#公网地址)。

修改以后生成的安装命令会使用新地址。已有的 agent 见[服务端的地址变更](#服务端的地址变更)。

服务端默认不信任任何代理的 `X-Forwarded-For` 请求头。所以有 Caddy 时，所有请求看起来都来自 Caddy 的地址，
登录限速和活动日志无法区分不同的客户端。要记录客户端的真实地址，在覆盖文件中给 Caddy 指定一个 Compose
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

只填写 Caddy 的地址，不要填写整个子网：发往已发布端口的请求，来源可能是该网络的网关地址，
而受信任的地址可以任意指定客户端地址。

Caddy 在 Compose 网络内用 TLS 连接服务端，使用服务端的自签名证书，Caddy 不验证该证书
（`deploy/compose/config/Caddyfile`）。如需在这段连接上停用 TLS，请在覆盖文件中为服务端设置
`PLATYPUS_LISTEN_PLAIN: "1"`，并把 `reverse_proxy` 的目标改成 `http://platypus-server:9443`。

## 服务端的地址变更

1. 把 `.env` 中的 `PLATYPUS_EXTERNAL_ADDR` 改为新的 `host:port`，然后执行 `docker compose up -d`。旧地址仍然有效。
2. 为 agent 设置新地址，见[服务端的地址变更](agent-link.md#服务端的地址变更)。

如果省略第一步，用新地址打开网页界面时，会询问管理员是否使用该地址。对 agent 和安装命令而言，这样已经足够。

每次启动 `cloudflared`，Cloudflare 快速隧道的名称都会变化。请使用命名隧道，或者为服务端配置第二个地址，使主机保持连接。
