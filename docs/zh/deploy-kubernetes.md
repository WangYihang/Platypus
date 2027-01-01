# Kubernetes 部署

Helm chart `deploy/helm/platypus` 以 StatefulSet 运行 `platypus-server`，数据放在 PersistentVolumeClaim 中。
默认是一个副本，配合 PostgreSQL 和 S3 可以运行[多副本](#多副本)。chart 默认还会在集群内安装一套可观测性组件
（Prometheus、Grafana、Loki、Tempo、Pyroscope），并完成与服务端的对接。每次发布都会把 chart 推送到
`oci://ghcr.io/wangyihang/charts/platypus`，版本号与服务端相同，只是去掉了 `v`。

| 对象 | 用途 |
|---|---|
| StatefulSet `<release>`（`replicaCount`，默认 1） | 服务端；数据目录在 PVC `data-<release>-<n>` 上 |
| Service `<release>-replicas`（headless，多副本时才有） | 副本之间的通道，端口 9444，只能在集群内访问 |
| Secret `<release>-replica`（多副本时才有，设置了 `cluster.existingSecret` 则不创建） | 各副本共用的密钥 |
| Service `<release>` | 网页界面、API、安装脚本和 agent 连接（端口 9443） |
| Service `<release>-ops`（headless） | 9464 端口上的 `/metrics`、`/debug/pprof/`、`/livez`、`/readyz`，只能在集群内访问 |
| Ingress 或 HTTPRoute（可选） | 唯一的对外域名，在这里终止 TLS |
| Secret `<release>-kek`（设置了 `kek.existingSecret` 则不创建） | CA 的密钥加密密钥 |
| ConfigMap `<release>-config` | 服务端的 YAML 配置文件（来自 `config:`） |
| NetworkPolicy、ServiceAccount（不带 API 令牌）、PDB（可选；多副本时始终创建） | |
| ServiceMonitor、PrometheusRule（可选） | 供 Prometheus Operator 使用 |
| ConfigMap `<release>-dashboard-*`、`<release>-grafana-datasources` | 供 Grafana sidecar 读取的仪表盘和数据源 |
| 依赖 `prometheus`、`grafana`、`loki`、`tempo`、`pyroscope` | 可观测性组件（`observability.enabled`） |

使用默认的 SQLite 数据库和本地对象存储时，chart 只运行一个服务端。`replicaCount > 1` 需要 PostgreSQL 和 S3，
缺少时 chart 会报错，不会安装。

* [安装](#安装)
* [配置项](#配置项)
* [对外开放服务端](#对外开放服务端)：Ingress、cert-manager、Gateway API、LoadBalancer
* [KEK 和其他机密信息](#kek-和其他机密信息)
* [多副本](#多副本)
* [升级](#升级)
* [备份和恢复](#备份和恢复)
* [可观测性](#可观测性)
* [Argo CD](#argo-cd)
* [用 kustomize 代替 Helm](#用-kustomize-代替-helm)
* [修改 chart](#修改-chart)

## 安装

需要：

* Kubernetes 1.27 或更新版本；
* 默认的 StorageClass，或者自己设置 `persistence.storageClass`；
* Helm 3.8 或更新版本（需要它的 OCI 功能）；
* 如果要从集群外访问服务端，还需要 Ingress 控制器或 Gateway API 的某个实现。cert-manager 可选。

1. 创建 KEK。请自己创建，并保存一份副本，不要和数据卷的备份放在一起。
   （也可以让 chart 生成，见 [KEK 和其他机密信息](#kek-和其他机密信息)。）

   ```bash
   kubectl create namespace platypus
   kubectl -n platypus create secret generic platypus-kek \
     --from-literal=ca.kek="$(openssl rand -hex 32)"
   ```

2. 编写配置。最重要的一项是对外域名，供 agent 和浏览器使用：

   ```yaml
   # platypus-values.yaml
   hostname: platypus.example.com
   ingress:
     enabled: true
     className: nginx          # or traefik, ...
     certManager:
       issuer: letsencrypt     # a ClusterIssuer you already have; omit to bring your own TLS Secret
   kek:
     existingSecret: platypus-kek
   ```

3. 安装，并等到就绪：

   ```bash
   helm install platypus oci://ghcr.io/wangyihang/charts/platypus \
     --version 2.13.0 -n platypus -f platypus-values.yaml
   kubectl -n platypus rollout status statefulset/platypus
   ```

   如果集群无法访问该仓库，可在发布页下载同一个 chart（从 v2.1.0 开始提供），文件名为 `platypus-<version>.tgz`，
   并用该文件的路径代替 `oci://…` 和 `--version`；镜像也需从自己的镜像仓库获取。

4. 创建第一个管理员。打开 `https://<hostname>/`，粘贴一次性密钥。镜像中没有 shell，
   所以要用一个与服务端共享进程命名空间的临时容器来读取这个文件：

   ```bash
   kubectl -n platypus debug -q -i platypus-0 --image=busybox:1.37 \
     --target=platypus --profile=restricted -- cat /proc/1/root/app/data/bootstrap.secret
   ```

   管理员创建后，该文件会自动删除。

用 `helm status platypus -n platypus` 可以再次查看这些提示。日志以 JSON 格式写到标准输出，用
`kubectl -n platypus logs -f platypus-0` 查看。

## 配置项

所有配置项在 `values.yaml` 中都有说明。`values.schema.json` 会拒绝未知的键和错误的类型。主要的配置项有：

| 配置项 | 默认值 | 含义 |
|---|---|---|
| `hostname` | | 网页界面、API 和 agent 连接的对外域名，Ingress 或 HTTPRoute 会使用它。 |
| `externalAddr` | `<hostname>:443` | agent 连接的 `host:port`（`--external-addr`），会出现在每一条安装命令中。没有设置 `hostname` 时，是集群内的 Service 名称。 |
| `agentHostnames` | `[]` | agent 连接时可以使用的其他名称（`--agent-hostname`）。 |
| `image.repository`、`image.tag`、`image.digest` | `ghcr.io/wangyihang/platypus-server`，标签取 chart 的 `appVersion` | |
| `server.listenPlain` | `auto` | 前面有 Ingress 或 HTTPRoute 时用明文 HTTP，否则用服务端自己的 TLS。见 [TLS 终止](#tls-终止)。 |
| `server.trustedProxies` | `auto` | 受信任的代理，服务端采用其 `X-Forwarded-For` 中的客户端地址（`--trusted-proxy`）。见[客户端地址](#客户端地址)。 |
| `config` | `{log-level: info}` | 服务端的[配置文件](configuration.md)，例如 `plugin-index`、`release-url`、`llm-base-url`。 |
| `kek.existingSecret`、`kek.secretKey` | `""`、`ca.kek` | 存放 KEK 的 Secret。 |
| `secrets.existingSecret`、`secrets.llmApiKey`、`secrets.pyroscopePassword` | | 其他机密信息。 |
| `objectStorage.backend`、`objectStorage.s3.*`、`objectStorage.presignTTL` | `local` | 把录像、agent 程序和插件文件存到兼容 S3 的存储桶；凭据来自 `objectStorage.s3.existingSecret` 或 pod 的 AWS 角色。见[对象存储](object-storage.md)。 |
| `persistence.size`、`.storageClass`、`.existingClaim` | `10Gi` | 数据卷。删除 StatefulSet 时，它的 claim 会保留（`persistence.retentionPolicy`）。 |
| `service.type` | `ClusterIP` | `LoadBalancer` 会直接对外开放服务端。 |
| `service.stun` | `false` | 同时开放该端口的 UDP，供 agent 获取主机的[公网地址](hosts.md#公网地址)。适用于 `NodePort`，以及支持在同一个 Service 中使用 TCP 和 UDP 的 `LoadBalancer`。请同时设置 `service.externalTrafficPolicy: Local`，否则服务端得到的可能是节点的地址，而不是主机的地址。Ingress 不转发 UDP。 |
| `ingress.*`、`httpRoute.*` | 关闭 | 见[对外开放服务端](#对外开放服务端)。 |
| `resources` | 请求 100m CPU 和 256Mi 内存，内存上限 2Gi | 足够管理 1,000 台主机。有 5,000 台主机时，服务端最多用了 2.3 GB，请调高 `resources.limits.memory`，例如 `4Gi`。见[性能](performance.md#5000-台主机)。 |
| `networkPolicy.enabled` | `true` | 主端口对所有来源开放，或只对 `networkPolicy.ingressFrom` 开放。运维端口对本命名空间和 `networkPolicy.metricsFrom` 开放。出站不受限制，除非设置了 `networkPolicy.egress`。 |
| `replicaCount`、`cluster.*` | `1` | 见[多副本](#多副本)。 |
| `server.shutdownGraceSeconds`、`server.preStopDelaySeconds`、`terminationGracePeriodSeconds` | `20`、`5`、`45` | 停止 pod 时的三个时间，单位是秒。依次是：处理完现有请求和连接的时限（`--shutdown-grace`）、在这之前的 preStop 等待、强制结束 pod 之前的总时限。总时限小于前两者之和加 15 秒时，chart 会报错。见[升级服务端](upgrading.md#kubernetes)。 |
| `rollout.partition` | `0` | StatefulSet 的 `rollingUpdate.partition`：只更新序号大于或等于该值的 pod，用于金丝雀发布（先升级一部分）。 |
| `podDisruptionBudget.enabled` | `false` | 只有一个副本时，`minAvailable: 1` 会让排空节点（drain）的操作一直等待，直到你自己删除 pod。多副本时始终会创建 PDB，`maxUnavailable` 为 1。 |
| `metrics.serviceMonitor.enabled`、`metrics.prometheusRule.enabled` | `false` | 供 Prometheus Operator 使用。 |
| `observability.enabled` | `true` | 集群内的可观测性组件，见[可观测性](#可观测性)。 |
| `server.env`、`server.envFrom`、`server.extraArgs` | | 其他任何设置。`server.env` 中的值优先于 chart 设置的值。 |

pod 以 uid/gid 65532 运行，根文件系统只读，只有 `/app/data` 和 64 MiB 的 `/tmp` 可写。它没有任何 capability，
不允许提升权限，不带 ServiceAccount 令牌，并使用 RuntimeDefault 的 seccomp 配置。

探针都使用运维端口：

* `startupProbe` 访问 `/livez`，为数据库迁移预留 30 分钟；
* `livenessProbe` 访问 `/livez`；
* `readinessProbe` 访问 `/readyz`，检查数据库、迁移和数据目录，使用 S3 时还检查存储桶
  （见[可观测性](observability.md#健康检查)）。

部分设置由 chart 通过环境变量提供：`PLATYPUS_LISTEN`、`PLATYPUS_LISTEN_PLAIN`、`PLATYPUS_METRICS_LISTEN`、
`PLATYPUS_DATA_DIR`、`PLATYPUS_EXTERNAL_ADDR`、`PLATYPUS_AGENT_HOSTNAMES`、`PLATYPUS_CA_KEK_FILE`，
以及可观测性组件的地址。环境变量优先于 `config` 配置文件。

## 对外开放服务端

agent 和浏览器使用同一个 HTTPS 域名。agent 连接是 `/api/v1/agent/link` 上的 WebSocket（子协议
`ptps-link-v3`），其中运行一个 Noise 会话，用服务端密钥验证身份；agent 在安装时固定该密钥
（见 [agent 连接](agent-link.md)）。任何终止 TLS 的 Ingress、Gateway 或负载均衡器均可置于服务端前面，
因为它们只能接触到 Noise 密文。一个域名、一个普通的 Ingress 和一张证书就够了，不需要 TLS 透传，也不需要第二个端口。

agent 连接的是 `externalAddr`，默认是 `<hostname>:443`。使用未知名称的连接会被服务端拒绝；
别名需加入 `agentHostnames`，或在服务端设置中添加。如需更改该地址，见[服务端的地址变更](agent-link.md#服务端的地址变更)。

### TLS 终止

启用 `ingress.enabled` 或 `httpRoute.enabled` 后，服务端以 `--listen-plain` 运行（`server.listenPlain: auto`）：
Ingress 终止 TLS，再用明文 HTTP 访问 pod。这种方式最简单，对任何控制器都适用。

* agent 连接和注册过程仍然是端到端加密的。
* 如需限制集群内对该明文端口的访问，请将 `networkPolicy.ingressFrom` 设为控制器所在的命名空间。

如需在 Ingress 与 pod 之间继续使用服务端自身的 TLS（重新加密），请设置 `server.listenPlain: false`，
并将控制器配置为：后端使用 HTTPS，且不验证证书（该证书由服务端的项目 CA 签发）。

* ingress-nginx：`nginx.ingress.kubernetes.io/backend-protocol: HTTPS`。
* Traefik：Service 端口名为 `https` 时会自动使用 HTTPS，chart 用的正是这个名字。
  此外还需要一个 ServersTransport，在其中设置 `insecureSkipVerify`，或指定该 CA。
* Gateway API：使用 BackendTLSPolicy。

### 客户端地址

服务端将客户端地址写入活动日志，登录限速也按该地址计算。服务端只接受 `--trusted-proxy` 指定的代理发送的
`X-Forwarded-For`，其他来源的一律忽略。`server.trustedProxies: auto` 时，如果启用了 Ingress 或 HTTPRoute，
chart 会信任私有地址段（`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`、`100.64.0.0/10`、`fc00::/7`），
因为控制器从 pod 或节点的地址发起连接；未启用时，不信任任何代理。

受信任地址段中的任何 pod 都可以冒充任意客户端地址。因此，如果已知控制器的 pod 地址段，请将列表缩小到该地址段，
并让 `networkPolicy.ingressFrom` 只包含控制器所在的命名空间：

```yaml
server:
  trustedProxies: [10.42.0.0/16]
```

`[]` 表示不信任任何代理，这时所有请求看起来都来自控制器。

### 浏览器响应头

服务端在每个响应中都会带上自己的 `Content-Security-Policy`（只允许来自服务端的脚本，禁止其他页面嵌入）、
`X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: same-origin` 和 `Cross-Origin-Opener-Policy: same-origin`。从主机读取的文件，
一律作为下载发送（`Content-Disposition: attachment`）。请让代理原样传递这些响应头。
如果代理再加一条更严格的策略，两条会同时生效，网页界面可能因此无法正常使用。

### ingress-nginx

```yaml
hostname: platypus.example.com
ingress:
  enabled: true
  className: nginx
  certManager: {issuer: letsencrypt}
```

ingress-nginx 会关闭空闲 60 秒的代理连接。chart 默认的 `ingress.annotations` 把 `proxy-read-timeout` 和
`proxy-send-timeout` 设为一小时，供需要等待主机的文件传输使用，还把请求体的上限设为 256 MiB。
agent 连接、终端、端口转发和实时更新每分钟至少发送一次数据，所以 WebSocket 不需要更长的超时，也不需要其他设置。

### Traefik

```yaml
hostname: platypus.example.com
ingress:
  enabled: true
  className: traefik
  annotations: {}            # the nginx defaults are harmless but unused
  certManager: {issuer: letsencrypt}
```

Traefik 默认就能代理 WebSocket，不需要加注解。如果想用 Traefik 自己的 ACME resolver 代替 cert-manager：

* `certManager.issuer` 留空；
* 设置 `ingress.tls.enabled: false`；
* 加上注解 `traefik.ingress.kubernetes.io/router.tls.certresolver: <resolver>` 和
  `traefik.ingress.kubernetes.io/router.entrypoints: websecure`。

### cert-manager

`ingress.certManager.issuer` 会给 Ingress 加上 `cert-manager.io/cluster-issuer`；设置了 `issuerKind: Issuer`
时，加的是 `cert-manager.io/issuer`。随后 cert-manager 会将 TLS 证书写入 Secret `<release>-tls`
（`ingress.tls.secretName`）。Let's Encrypt 的 ClusterIssuer 每个集群只需要创建一次：

```yaml
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: letsencrypt
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    email: admin@example.com
    privateKeySecretRef: {name: letsencrypt-account}
    solvers:
      - http01: {ingress: {ingressClassName: nginx}}
```

不用 cert-manager 时，自己创建这个 Secret（`kubectl create secret tls platypus-tls --cert=... --key=...`），并设置
`ingress.tls.secretName: platypus-tls`。

### Gateway API

```yaml
hostname: platypus.example.com
httpRoute:
  enabled: true
  parentRefs:
    - {name: public, namespace: gateway-system, sectionName: https}
```

chart 只创建 HTTPRoute。Gateway 由你自己管理，TLS 在它的 HTTPS 监听器上终止。如果 Gateway 带有
`cert-manager.io/cluster-issuer` 注解，并且 cert-manager 已开启 Gateway API 支持，cert-manager 会将证书写入 Gateway 的 Secret。
Envoy Gateway、Cilium、Istio 等实现默认允许 WebSocket 升级。如果你的实现设置了请求超时或空闲超时，
请把它调到一分钟以上。

### LoadBalancer

没有 Ingress 时，服务端使用自己的 TLS：证书由它的项目 CA 签发，安装命令会让 agent 信任这个 CA。这时可以用
LoadBalancer 类型的 Service 直接对外开放：

```yaml
service:
  type: LoadBalancer
  loadBalancerSourceRanges: [203.0.113.0/24]
externalAddr: platypus.example.com:9443   # the name or IP of the load balancer
```

运维端口不会出现在这个 Service 中。

## KEK 和其他机密信息

所有项目 CA 的私钥都用 KEK 加密：

* 丢失 KEK 后，所有已注册的 agent 都必须重新安装；
* 同时持有 KEK 和数据卷副本的人，可以解密 CA 私钥。

所以 KEK 不能在升级时重新生成，chart 也不会这样做。提供 KEK 有两种方式：

* **`kek.existingSecret`**。推荐这种方式。使用 Argo CD、`helm template` 模式的 Flux、kustomize，
  或其他不连接集群就渲染的工具时，必须用这种方式。Secret 由你手动创建，或者用 Sealed Secrets、
  External Secrets 或 SOPS 创建，chart 只负责挂载。
* **只生成一次。** 没有设置 `kek.existingSecret` 时，`helm install` 会创建 `<release>-kek`，内容是 32 个随机字节。之后：
  * 升级时，chart 用 `lookup` 读回这个密钥，渲染出同样的值；
  * 该 Secret 是 `immutable` 的，误改会失败，不会替换密钥；
  * 它带有 `helm.sh/resource-policy: keep`，因此 `helm uninstall` 会保留该 Secret，用相同的 release 名称重新安装时继续使用；
  * 如果该 Secret 已不存在，`helm upgrade` 会报错并停止，不会生成新的密钥；
  * 删除命名空间时，它仍会一起被删除，所以请备份。

  在 `helm template` 和 `--dry-run` 下，`lookup` 读不到任何内容。GitOps 工具就是这样渲染的，每次同步都会得到一个新密钥，
  所以它们必须使用 `kek.existingSecret`。

KEK 以只读方式挂载在 `/run/secrets/platypus-kek/ca.kek`（`PLATYPUS_CA_KEK_FILE`），只有服务端所在的组能读。

LLM 的 API key（用于生成录像摘要）和 Pyroscope 密码的用法相同，任选一种：

* 用 `secrets.existingSecret` 指定一个 Secret，里面有 `llm-api-key`、`pyroscope-password` 中的一个或两个键
  （没有的键会跳过）；
* 用 `secrets.llmApiKey` 和 `secrets.pyroscopePassword`，把它们写进 `<release>-secrets`。

其他机密信息请用 `server.env` 加 `valueFrom`。

## 多副本

多个副本共用一个 PostgreSQL 数据库和一个 S3 存储桶。chart 不包含这两者；PostgreSQL 建议的设置见
[数据库指南](database.md#postgresql-的设置)。agent 和浏览器通过 Service 可以连到任意一个副本。
发给某个 agent 的请求，会通过内部的加密通道转发到它所连接的副本。吊销和实时事件会传到所有副本；
后台任务由选举出来的一个副本执行。设计、限制和指标见[多副本设计](../design/multi-replica.md)。

```yaml
replicaCount: 3
secrets:
  existingSecret: platypus-secrets   # with a database-url key (postgres://…)
objectStorage:
  backend: s3
  s3: {endpoint: …, bucket: …, existingSecret: platypus-s3}
cluster:
  # Optional: a Secret you manage with a replica-secret key of at least
  # 32 characters. Without it the chart creates <release>-replica once.
  existingSecret: platypus-replica
```

这时 chart 会：

* 设置 `PLATYPUS_CLUSTER`，用 pod 名称作为副本 ID，在 pod IP 的 `cluster.port`（9444）端口上监听，并将该地址通告给其他副本；
* 创建 headless Service `<release>-replicas`，并在 NetworkPolicy 中加一条规则，只允许其他副本访问这个端口。
  主 Service 上没有这个端口，所以 `service.type: LoadBalancer` 不会把它暴露出去。请保持 `networkPolicy.enabled` 开启，
  或以其他方式限制该端口的访问：能够访问该端口的人，只需再获得副本密钥即可连接；
* 创建 `maxUnavailable: 1` 的 PodDisruptionBudget。

如果设置了 `replicaCount > 1`（或 `cluster.enabled`），却使用 SQLite、本地对象存储或 `persistence.existingClaim`，
`helm template` 会失败。服务端自己也会拒绝在 SQLite 或本地存储上以 `--cluster` 启动。

工作负载仍然是 StatefulSet：

* 每个副本重启后 ID 不变，所以能立刻接管数据库中自己原来的记录；
* 每个副本有自己的卷，用来暂存录像；
* 滚动更新按顺序进行，一次替换一个副本。

副本收到 SIGTERM 后不会立即退出，而是先排空（drain）：

* `/readyz` 立刻变为失败，不再接受新的 agent 连接，并交出 leader 角色；
* 把自己的 agent 交给其他副本，每条连接要等上面的请求、命令和文件传输结束以后才交出；
* 正在处理的请求，最多有 `server.shutdownGraceSeconds` 的时间完成。

因此，逐个替换副本即可不停机升级（见[升级服务端](upgrading.md#kubernetes)），但[升级到 v2.8.0](upgrading.md#从-v220-升级到-v280) 和[升级到 v2.9.0](upgrading.md#从-v280-升级到-v290) 除外。

从一个副本改为多个副本：

1. 仍只运行一个副本，先迁移到 PostgreSQL 和 S3。
2. 设置 `cluster.enabled: true`（可选）。
3. 调大 `replicaCount`。

agent 不需要任何改动。

## 升级

1. 阅读[更新日志](../../CHANGELOG.md)，并[备份](#备份和恢复)数据卷和 KEK。有多个副本时，[升级到 v2.8.0](upgrading.md#从-v220-升级到-v280) 和[升级到 v2.9.0](upgrading.md#从-v280-升级到-v290) 之前要先全部停止，再备份。
2. 升级到新版本的 chart，它默认使用同一版本的镜像：

   ```bash
   helm upgrade platypus oci://ghcr.io/wangyihang/charts/platypus \
     --version <new> -n platypus -f platypus-values.yaml
   kubectl -n platypus rollout status statefulset/platypus
   ```

StatefulSet 会替换 pod。只有一个服务端时，新 pod 启动期间会短暂中断，一般是 10 到 30 秒。

有多个副本时不会停机：pod 从序号最大的开始，一次替换一个。每个 pod 在 preStop 等待期间退出 Service，
收到 SIGTERM 后排空，将 agent 交给仍在运行的副本；接替的 pod 变为 Ready 后，才会替换下一个 pod。

数据库迁移在启动时执行，且只执行一次（由首个新 pod 获取数据库锁）。迁移完成之前 `/readyz` 一直失败；
启动探针为迁移预留 30 分钟。旧 pod 会在迁移后的数据库结构上继续运行。agent 会自动重新连接。

相关设置（`server.shutdownGraceSeconds`、`server.preStopDelaySeconds`、`terminationGracePeriodSeconds`，
以及用于金丝雀发布的 `rollout.partition`）和两个版本同时运行的规则，见[升级服务端](upgrading.md)。

退回旧版本的方法也见该文档。操作之前务必先备份。

## 备份和恢复

备份是一个加密的文件，里面有数据和 KEK，在服务端运行时生成。请将密码写入文件 `password` 并妥善保存：
没有密码则无法使用备份。详见[备份和恢复服务端](backup.md)。

```bash
kubectl -n platypus exec -i platypus-0 -- \
  platypus-server backup --password-file /dev/stdin < password > platypus.tar.gz.age
```

也可以为 `data-platypus-0` 创建 VolumeSnapshot。快照不包含 KEK，需另外备份：

```bash
kubectl -n platypus get secret platypus-kek -o jsonpath='{.data.ca\.kek}' | base64 -d > ca.kek
```

**恢复到新的集群**时，先从备份中取出 KEK，用作[安装](#安装)第 1 步的 Secret，再安装 chart：

```bash
age -d platypus.tar.gz.age | tar xzO keys/ca.kek > ca.kek
kubectl -n platypus create secret generic platypus-kek --from-file=ca.kek
```

接下来（在原来的集群中恢复时从这里开始），停止服务端，用一个挂载了数据卷的 pod 读入备份：

```bash
image=ghcr.io/wangyihang/platypus-server:<version>
kubectl -n platypus create secret generic platypus-backup --from-file=password
kubectl -n platypus scale statefulset/platypus --replicas=0
kubectl -n platypus wait --for=delete pod/platypus-0
kubectl -n platypus run platypus-restore -i --rm --restart=Never --image="$image" --overrides='
  {"apiVersion": "v1", "spec": {
     "securityContext": {"runAsUser": 65532, "runAsGroup": 65532, "fsGroup": 65532},
     "volumes": [{"name": "data", "persistentVolumeClaim": {"claimName": "data-platypus-0"}},
                 {"name": "kek", "secret": {"secretName": "platypus-kek"}},
                 {"name": "password", "secret": {"secretName": "platypus-backup"}}],
     "containers": [{"name": "platypus-restore", "image": "'"$image"'", "stdin": true, "stdinOnce": true,
                     "args": ["restore", "--replace", "--data-dir", "/app/data",
                              "--ca-kek-file", "/kek/ca.kek", "--password-file", "/password/password"],
                     "volumeMounts": [{"name": "data", "mountPath": "/app/data"},
                                      {"name": "kek", "mountPath": "/kek"},
                                      {"name": "password", "mountPath": "/password"}]}]}}' < platypus.tar.gz.age
kubectl -n platypus delete secret platypus-backup
kubectl -n platypus scale statefulset/platypus --replicas=1
```

原来的数据会移到数据卷的 `before-restore-<time>` 文件夹中。如果 Argo CD 开启了 self-heal，请先暂停这个
Application，否则它会把服务端重新启动。多副本部署的[数据保存在 PostgreSQL 和 S3 中](backup.md#postgresql-和-s3)。

## 可观测性

`observability.enabled: true`（默认）时，chart 会安装下面这些固定了版本的依赖：

| 组件 | Chart | 作用 | chart 填好的服务端设置 |
|---|---|---|---|
| Prometheus | `prometheus-community/prometheus` | 抓取运维 Service（`job="platypus-server"`），并计算告警规则 | |
| Grafana | `grafana-community/grafana` | 通过 sidecar 加载仪表盘和数据源 | |
| Loki | `grafana-community/loki`（单体模式，文件系统存储） | 通过 OTLP 接收日志：服务端自己的，以及 agent 转发来的 | `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` |
| Tempo | `grafana-community/tempo` | 通过 OTLP/HTTP 接收链路追踪 | `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` |
| Pyroscope | `grafana/pyroscope` | 持续性能剖析 | `PLATYPUS_PYROSCOPE_URL` |

chart 用的是普通的 `prometheus` chart，而不是 kube-prometheus-stack，因为它更轻：只有一个 Deployment
和它的配置重载程序，没有 operator，也没有 CRD（CRD 会增加使用 Argo CD 和升级的复杂度）。Alertmanager、node exporter、
kube-state-metrics、Pushgateway 和针对整个集群的抓取任务均未启用。

保留时间和存储：

* Prometheus 保留 15 天，使用 8 GiB 的卷；
* Loki 和 Tempo 保留 14 天，各用 10 GiB。

每个组件自己的配置写在对应的键下面：`prometheus:`、`grafana:`、`loki:`、`tempo:`、`pyroscope:`。

Grafana 不对外开放，用端口转发访问。它的管理员密码自动生成，保存在 Secret `<release>-grafana` 中：

```bash
kubectl -n platypus get secret platypus-grafana -o jsonpath='{.data.admin-password}' | base64 -d
kubectl -n platypus port-forward svc/platypus-grafana 3000:80
```

如果要对外开放 Grafana，使用 `grafana.ingress` 下的配置项。

**Platypus** 文件夹中有 Server 和 Fleet 两个仪表盘，说明见
[Docker Compose](deploy-compose.md#可观测性-profile)。数据源（UID 为 `prometheus`、`loki`、`tempo`、
`pyroscope`）、从日志到链路的跳转和 Loki 标签，均与 Docker Compose 相同。

### 使用已有的后端

要使用自己的后端，可以用 `observability.<name>.enabled: false` 关闭单个组件，或用
`observability.enabled: false` 全部关闭，再把 chart 指向你的后端：

```yaml
observability:
  enabled: false
  prometheus: {url: http://prometheus-operated.monitoring:9090}
  loki: {url: http://loki-gateway.monitoring}          # logs go to <url>/otlp/v1/logs, or set otlpEndpoint
  tempo: {url: http://tempo.monitoring:3200, otlpEndpoint: http://tempo.monitoring:4318/v1/traces}
  pyroscope: {url: http://pyroscope.monitoring:4040}
grafanaDashboards: {namespace: monitoring}    # where your Grafana's sidecar looks
grafanaDatasources: {enabled: true, namespace: monitoring}
```

URL 留空时，不发送对应的数据。请求头、采样等其他 `OTEL_*` 设置，请用 `server.env`，见[可观测性](observability.md)。

使用 kube-prometheus-stack 时：

* 开启 `metrics.serviceMonitor.enabled` 和 `metrics.prometheusRule.enabled`；
* 在它们的 `.labels` 下加上你的 Prometheus 用来筛选的标签，例如 `release: kube-prometheus-stack`；
* 将 kube-prometheus-stack 所在的命名空间加入 `networkPolicy.metricsFrom`。

它的 Grafana sidecar 会自动加载仪表盘 ConfigMap（标签 `grafana_dashboard: "1"`，文件夹注解 `grafana_folder`）。

### 告警

规则写在 `alertRules` 中，自带的 Prometheus 和 PrometheusRule 都会加载：

| 告警 | 触发条件 |
|---|---|
| `PlatypusServerDown` | 运维端口连续 2 分钟抓取不到 |
| `PlatypusServerNotReady` | 服务端在运行，但数据库查询（即 `/readyz` 的数据库检查）连续 5 分钟失败。运维 Service 会列出未就绪的 pod，所以 Prometheus 仍能抓取它们。 |
| `PlatypusLogIngestDropping` | 每秒丢弃的转发日志超过 1 行（服务端限速、批次大小或 agent 缓冲区），持续 15 分钟 |
| `PlatypusAgentLinkChurn` | 30 分钟内，平均每个在线 agent 建立连接超过两次（agent 数至少按 5 计算），持续 15 分钟 |
| `PlatypusAgentLinkFailures` | 每秒失败的连接握手超过 0.1 次，持续 15 分钟 |

chart 不带 Alertmanager，所以这些告警只显示在 Prometheus 和 Grafana 中。如需发送告警通知，请将
`prometheus.serverFiles."prometheus.yml".alerting` 指向自己的 Alertmanager。

自带的 Prometheus 通过 `values.yaml` 中的 YAML 别名得到同一份规则。所以覆盖 `alertRules` 只会改变 PrometheusRule；
要改自带的 Prometheus 的规则，请设置 `prometheus.serverFiles."alerting_rules.yml"`。

有些依赖的 chart 使用固定的对象名称（例如 Tempo 的 ConfigMap 就叫 `tempo`），所以每个命名空间最多安装一个带可观测性组件的 release。

## Argo CD

有两个 Application 示例：

* `deploy/argocd/application.yaml` 从 GHCR 安装已发布的 chart。GHCR 是 OCI 格式的 Helm 仓库，所以 Argo CD 需要一个带
  `enableOCI: "true"` 的仓库 Secret，它就在同一个文件中。
* `deploy/argocd/application-git.yaml` 使用本仓库某个标签下的 chart。Argo CD 会根据 `Chart.lock` 自己运行
  `helm dependency build`。

Argo CD 用 `helm template` 渲染 chart，所以：

* 先创建 KEK Secret，并设置 `kek.existingSecret`。如果由 chart 生成，KEK 在每次同步时都会改变
  （见 [KEK 和其他机密信息](#kek-和其他机密信息)）。
* 自带的 Grafana 也会在每次同步时重新生成管理员密码。请像示例那样设置 `grafana.admin.existingSecret`。
* `ServerSideApply=true` 可以避开注解的大小限制；用客户端 apply 时，仪表盘 ConfigMap 会超过这个限制。

### App of apps

要把 Platypus 和其他应用放在一起管理，把 Application（连同你的配置）提交到根 Application 监视的 Git 仓库中，例如
`apps/platypus.yaml`：

```yaml
# root Application, once per cluster
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata: {name: root, namespace: argocd}
spec:
  project: default
  source: {repoURL: https://git.example.com/infra.git, targetRevision: main, path: apps}
  destination: {server: https://kubernetes.default.svc, namespace: argocd}
  syncPolicy: {automated: {prune: true, selfHeal: true}}
```

Secret 也可以放在同一个仓库中，用 SealedSecret 或 ExternalSecret 的形式，单独做成一个 Application，并给它更小的
`argocd.argoproj.io/sync-wave`，这样在服务端启动之前它们就已经存在。

升级时修改 `targetRevision`，请先阅读[升级说明](#升级)。恢复备份时如果手动执行了 `kubectl scale`，Argo CD 的 self-heal 会撤销该更改。

## 用 kustomize 代替 Helm

`deploy/kustomize/base` 是用 `deploy/kustomize/values.yaml` 从 chart 渲染出来的普通清单：Ingress 的域名是
`platypus.example.com`，使用已有的 KEK Secret `platypus-kek`，不带可观测性组件。
`deploy/kustomize/overlays/example` 是一个 overlay，用来设置域名和 cert-manager 的 issuer：

```bash
kubectl create namespace platypus
kubectl -n platypus create secret generic platypus-kek --from-literal=ca.kek="$(openssl rand -hex 32)"
kubectl apply -k deploy/kustomize/overlays/example
```

base 是生成的，和 chart 不一致时 `task lint -- docs` 会失败。需要其他组合时，用 chart 渲染你自己的 base：

```bash
helm template platypus deploy/helm/platypus -n platypus -f my-values.yaml > platypus.yaml
```

## 修改 chart

* `scripts/task gen -- helm` 把 `deploy/grafana`（仪表盘和数据源文件，与 Docker Compose 共用）复制到 chart 的
  `files/grafana`，因为 Helm 不能读取 chart 以外的文件。它还会重新渲染 kustomize 的 base。
* `scripts/task lint -- docs` 会运行 `deploy/helm/check.sh`，检查：
  * `files/grafana` 中的副本是最新的；
  * 用默认配置和每一个 `ci/*-values.yaml`，`helm lint --strict` 和 `helm template`（包括配置项的 schema）都能通过。
    这些文件覆盖了：Ingress 加已有的 Secret 和 operator 对象、Gateway API 加已有的后端，以及 LoadBalancer；
  * schema 会拒绝错误的配置；
  * kustomize 的 base 是最新的。

  没有 `helm` 时，只检查副本，其余的跳过并给出提示。
* 依赖的版本在 `Chart.yaml` 中固定，由 `Chart.lock` 锁定；依赖本身不提交到仓库，只提交锁文件。检查脚本会运行
  `deploy/helm/deps.sh`，用单独的仓库配置把依赖下载到 `charts/`。也可以手动下载：

  ```bash
  helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
  helm repo add grafana-community https://grafana-community.github.io/helm-charts
  helm repo add grafana https://grafana.github.io/helm-charts
  helm dependency build deploy/helm/platypus
  ```

  要更新依赖的版本，在 `Chart.yaml` 中修改，运行 `helm dependency update deploy/helm/platypus`，再检查渲染结果。
* `scripts/task k8s:smoke` 在一个临时的 kind 集群中测试 chart。它会：
  1. 创建集群并安装 chart；
  2. 等 Service 和运维端口上的 `/readyz` 就绪；
  3. 升级为使用 Ingress 的配置（明文 HTTP），检查自动生成的 KEK 没有变，agent 连接的 WebSocket 升级也正常；
  4. 删除集群。

  选项：
  * `IMAGE_TAG=dev` 加载本地用 `scripts/task image -- server IMAGE_TAG=dev` 构建的镜像；
  * `OBSERVABILITY=1` 加上可观测性组件，并检查 Prometheus 能抓取服务端，Grafana 有数据源和仪表盘；
  * 环境变量 `SMOKE_PRELOAD=1` 先在宿主机上拉取所有镜像，再加载到节点中，用于节点自己不能拉取镜像的情况。
* `task release` 打包 chart 时，会按发布标签设置 chart 的 `version` 和 `appVersion`（见[发布流程](../releasing.md)）。
