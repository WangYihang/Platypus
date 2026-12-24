# 升级服务端

本页讲的是第 2 版。不能从第 1 版升级：第 2 版是另一个程序，不会保留第 1 版的任何内容。请把它当作新程序[安装](install.md)。

> **正在从 v2.0.0-rc.1 升级？** 它的 agent 证书只有 30 天有效期，而且不能续期；由安装命令启动的 agent，
> 点击**升级…** 会失败。请在升级服务端以后，并且在主机注册后 30 天内，
> [用一条命令换掉它的 agent](#v200-rc1-的-agent)。

升级会中断多久，取决于服务端的运行方式：

| 部署方式 | 升级过程 |
|---|---|
| 单个文件（systemd） | 重启一次，中断几秒。 |
| Docker Compose | 重启容器，中断几秒；如果没有提前拉取镜像，还要加上拉取的时间。 |
| Kubernetes，一个副本 | 重启 pod，从新 pod 启动到通过 `/readyz` 期间会中断，一般是 10 到 30 秒。 |
| Kubernetes，多个副本 | 滚动更新，不停机：始终有副本处理请求，agent 会转到仍在运行的副本。 |

前三种会中断，因为只有一个服务端在维持 agent 连接和提供 API。服务端恢复以后，agent 会自己重新连接：重试的间隔是随机的，
最长 20 秒，旧版 agent 最长一分钟；如果地址没有响应，20 秒后放弃这次尝试。后台任务会从中断的地方继续。只有多副本部署才需要
PostgreSQL 和 S3 对象存储（见[多副本](deploy-kubernetes.md#多副本)）。

不管用哪种方式：

1. 阅读[更新日志](../../CHANGELOG.md)中从当前版本到新版本的内容，或者较短的[新版本有什么变化](whats-new.md#升级之前)。
   如果从 v2.0.0-rc.1 或 v2.0.0-rc.2 升级，还要看那里为你的版本列出的链接。
2. [备份](#备份和恢复)数据和密钥。
3. 如果某个版本的说明要求逐个版本升级，就不要跳过中间的版本（见[分两个版本修改数据库结构](#分两个版本修改数据库结构)）。
4. 升级完服务端，再[升级 agent](#升级-agent)。

**退回旧版本。** 每次都要先备份，因为数据库迁移不能撤销。从 v2.0.0 [退回 v2.0.0-rc.3](#从-v200-rc3-升级到-v200)，
或者从 v2.0.0-rc.3 [退回 v2.0.0-rc.2](#从-v200-rc2-升级到-v200-rc3)时，只要数据没有损坏，就用不到备份：直接用原来的数据库启动旧版本，不会丢失数据。
在其他版本之间退回，要恢复备份。启动哪个版本，写在命令里（脚本的 `PLATYPUS_VERSION=`、`docker run` 的镜像、Helm 的 `--version`），
或者写在单个文件 `compose.yaml` 的 `image:` 一行，完整的 Compose 配置则写在 `.env` 里。

## 备份和恢复

备份有两部分：

* 数据：数据库、录像、TLS 密钥、agent 连接用的密钥，里面还有密码哈希；
* 密钥 `ca.kek`（KEK），用来解开服务端 CA 的私钥。

两部分必须放在**不同**的地方：同时拿到两者的人，能解开所有 CA 私钥；丢了密钥，这些私钥就没了：
服务端仍然能启动，但会拒绝所有已经接入的 agent。请先停止服务端，否则数据库的副本可能是坏的。下面每条检查命令都必须打印出带有
`platypus.db` 或 `ca.kek` 的一行。放在 PostgreSQL 数据库或存储桶里的数据不在这些文件里，要在那边另外备份。

恢复时，要用同一份备份里的密钥，以及做备份时的那个版本。如果换了新机器，先[安装](install.md)那个版本。

### 备份：系统服务

`/var/lib/platypus` 只是一个链接，直接打包它只会得到这个链接。数据在 `/var/lib/private/platypus` 里：

```bash
sudo systemctl stop platypus-server
sudo sh -c 'umask 077 && tar czf /root/platypus-data.tar.gz -C /var/lib/private platypus'
sudo tar tzf /root/platypus-data.tar.gz | grep platypus.db
sudo cp /etc/platypus/ca.kek /root/platypus-ca.kek
```

如果你写过 `/etc/platypus/platypus.env`，也一起备份。然后升级，或者用
`sudo systemctl start platypus-server` 重新启动服务端。恢复：

```bash
sudo systemctl stop platypus-server
sudo mv /var/lib/private/platypus /var/lib/private/platypus.old
sudo tar xzpf /root/platypus-data.tar.gz -C /var/lib/private
sudo install -m 600 /root/platypus-ca.kek /etc/platypus/ca.kek
sudo systemctl start platypus-server
```

确认一切正常后，删除 `/var/lib/private/platypus.old`。

如果你是自己直接运行 `platypus-server` 的，停止它，再复制 `data` 目录。密钥也在里面，就是 `data/ca.kek`。

### 备份：单个容器

适用于[安装](install.md#docker)里的 `docker run` 命令。密钥在同一个卷里，所以这一个文件就是完整的备份，
拿到它的人也就同时拿到了两部分：

```bash
docker stop platypus
docker run --rm -v platypus_data:/data:ro -v "$PWD":/backup alpine:3.22 \
  sh -c 'umask 077 && tar czf /backup/platypus-data.tar.gz -C /data . && tar tzf /backup/platypus-data.tar.gz | grep platypus.db'
```

这个文件属于 root。然后升级，或者用 `docker start platypus` 重新启动服务端。恢复：

```bash
docker rm -f platypus
docker volume rm platypus_data
docker run --rm -v platypus_data:/data -v "$PWD":/backup:ro alpine:3.22 \
  tar xzpf /backup/platypus-data.tar.gz -C /data
```

然后重新运行“安装”里的 `docker run` 命令。

### 备份：Docker Compose

在 Compose 文件所在的目录里运行：

```bash
docker compose stop platypus-server
docker run --rm -v platypus_platypus_data:/data:ro -v "$PWD":/backup alpine:3.22 \
  sh -c 'umask 077 && tar czf /backup/platypus-data.tar.gz -C /data . && tar tzf /backup/platypus-data.tar.gz | grep platypus.db'
```

这些文件属于 root。密钥在哪里，要看你用的是哪种配置：

* [安装](install.md#docker-compose)里的**单个文件 `compose.yaml`** 把它放在单独的卷里：

  ```bash
  docker run --rm -v platypus_platypus_key:/key:ro -v "$PWD":/backup alpine:3.22 \
    sh -c 'umask 077 && tar czf /backup/platypus-key.tar.gz -C /key . && tar tzf /backup/platypus-key.tar.gz | grep ca.kek'
  ```

* **[完整的配置](deploy-compose.md)**把它放在 `secrets/ca.kek`，复制这个文件即可。

然后升级，或者用 `docker compose up -d --wait` 重新启动服务端。

恢复数据：

```bash
docker compose down
docker volume rm platypus_platypus_data
docker compose up --no-start
docker run --rm -v platypus_platypus_data:/data -v "$PWD":/backup:ro alpine:3.22 \
  tar xzpf /backup/platypus-data.tar.gz -C /data
```

然后恢复密钥。如果用的是单个文件：

```bash
docker run --rm -v platypus_platypus_key:/key -v "$PWD":/backup:ro alpine:3.22 \
  tar xzpf /backup/platypus-key.tar.gz -C /key
```

如果用的是完整的配置，把它放回 `secrets/ca.kek`，并让用户 65532 能读取。然后启动服务端：

```bash
docker compose up -d --wait
```

### 备份：Kubernetes

见 [Kubernetes 部署：备份和恢复](deploy-kubernetes.md#备份和恢复)。

## 服务端收到 SIGTERM 后做什么

每种部署方式都用 SIGTERM 停止服务端（systemd、`docker compose`、kubelet）。服务端不会立刻退出，而是先收尾：

1. `/readyz` 立刻返回 503，负载均衡器不再发来新请求。
2. 拒绝新的 agent 连接（`503 Retry-After: 1`）。有多个副本时，还会交出 leader 角色，后台任务随即转到另一个副本。
3. 交出自己的 agent。每条连接不再接受新的流，等已经打开的流（RPC、终端、文件传输）结束，
   然后通知 agent 在 3 秒内重新连接，再关闭连接。具体延迟是随机的，避免一个副本的 agent 全部同时重连。
   前面有负载均衡器时，agent 会连到另一个副本。这期间发给该 agent 的请求会等它重新连上，不会失败。
4. 正在处理的 HTTP 请求和长时间打开的流，最多有 `--shutdown-grace`（`PLATYPUS_SHUTDOWN_GRACE`，默认 20 秒）的时间完成。
5. 到时间还没结束的，会被关闭，并注明原因：
   - 终端以 WebSocket 代码 1012 和原因 `connection_moved` 关闭，网页界面显示 “connection moved: the
     server is restarting for an upgrade. Reopen the terminal to continue.”。重新打开终端就行，不管 agent 已经连到哪里。
   - 被中断的文件传输标记为失败，并带有 “connection moved” 消息，请重新开始。
   - [批量任务](hosts.md#批量任务)（运行命令、升级 agent、安装插件）里还在执行的主机，状态变为 `unknown`，
     重试这个任务会再对它们执行一次。还没开始的主机，会由另一个副本执行，或在重启后执行
     （命令只有以 `async` 方式启动时才会这样）。
6. 等录像摘要生成完，退出集群，然后退出进程。

整个收尾和清理过程最多需要 `--shutdown-grace` 再加大约 15 秒。进程管理器强制结束服务端之前，至少要留出这么多时间：
Compose 的 `stop_grace_period` 是 40 秒，chart 的 `terminationGracePeriodSeconds` 是 45 秒，systemd 默认的
`TimeoutStopSec` 是 90 秒。

## 单个文件

先[备份](#备份系统服务)。然后用[快速开始](quickstart.md#1-获取程序)里的脚本，把新版本装到旧版本的位置：

```bash
sudo systemctl stop platypus-server
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sudo PLATYPUS_VERSION=<new version> sh
sudo systemctl start platypus-server
```

数据库迁移在启动时执行。服务端恢复响应后，agent 会在 20 秒内重新连接，旧版 agent 在一分钟内。
升级时打开着的终端会关闭，并显示 “connection moved” 消息，重新打开即可。

## 从 v2.0.0-rc.3 升级到 v2.0.0

按[通常的步骤](#升级服务端)做就可以：先备份，再更换服务端，然后在一台主机上点击**升级…**，没有问题再升级其他主机。
不需要修改任何设置。活动日志从此会记录完整的命令，谁能看到见[新版本有什么变化](whats-new.md#升级之前)。

**数据库：** 迁移 000113 给活动日志增加一个保存完整命令的列，以及搜索它的索引。有一百万条活动时也只要一瞬间，SQLite 和 PostgreSQL 都一样。
多个副本可以逐个更新。升级之前的命令仍然只有缩短后的内容。

**退回 v2.0.0-rc.3：** 直接用原来的数据库启动旧版本，SQLite 和 PostgreSQL 都可以。不会丢失数据，但旧版本只显示缩短后的命令，新的命令也只记录缩短后的内容。
已经升级的 agent 不用动，它们可以配合旧的服务端工作。只有数据损坏时才恢复备份：备份以后的数据会丢失，备份以后添加的主机要重新安装 agent。

**从 v2.0.0-rc.2 升级**可以直接升到 v2.0.0，下一节的内容也要看。

## 从 v2.0.0-rc.2 升级到 v2.0.0-rc.3

按[通常的步骤](#升级服务端)做就可以：先备份，再更换服务端，然后在一台主机上点击**升级…**，没有问题再升级其他主机。
不需要修改 Platypus 的设置。如果你的反向代理只设置了 `X-Real-IP`，请先看[安全加固](hardening.md#tls)。
也请先检查你的脚本：[新版本有什么变化](whats-new.md#升级之前)列出了脚本可能不能再做的事。

**数据库：** 迁移 000112 给主机表增加一个空的列。主机很多时也只要一瞬间，多个副本可以逐个更新。

**退回 v2.0.0-rc.2：** 直接用原来的数据库启动旧版本，SQLite 和 PostgreSQL 都可以。新的列不影响它，不会丢失数据。
已经升级的 agent 不用动，它们可以配合旧的服务端工作。只有数据损坏时才恢复备份：备份以后的数据会丢失，备份以后添加的主机要重新安装 agent。

## 耗时较长的迁移

迁移执行完之前，服务端不响应任何请求，包括 `/livez`。所有迁移在同一个事务里：如果中途停止服务端，
什么都不会改变，下次启动时从头再来。

**迁移 000102** 会重建登录事件的五个索引。在有 1,000 台主机、一年数据的情况下，SQLite 上用了 3 到 8 分钟，
较长的是刚重启过机器、磁盘还没有缓存的情况；PostgreSQL 上大约 1 分钟。登录事件越多，时间越长。我们的 Compose 文件和
Helm chart 会等待 30 分钟；如果用 SQLite 并且有几千台主机，请先调大 `startupProbe.failureThreshold` 或 `start_period`。

使用 PostgreSQL 的多副本部署中，其他副本这时会继续工作：页面能打开，终端和 `/readyz` 正常，用量数据照常保存。
其他改动大多要等迁移完成，例如新的登录事件，但不会失败。

## Docker Compose

步骤见 [Docker Compose：升级](deploy-compose.md#升级)。先拉取镜像（`docker compose pull`）可以缩短中断时间，
然后运行 `docker compose up -d --wait`。健康检查使用 `/readyz`，所以迁移完成、服务端就绪以后，`--wait` 才会返回，
最多给迁移 30 分钟。如果你复制过旧的 compose 文件，请把其中的 `start_period` 从 `30s` 改成 `30m`；
否则 `--wait` 大约 75 秒后就会放弃，而服务端仍在继续。

## Kubernetes

命令见 [Kubernetes 部署：升级](deploy-kubernetes.md#升级)。有多个副本时，chart 会配置好不停机的滚动更新：

* **一次一个 pod。** StatefulSet 从序号最大的开始替换，等新 pod 变为 Ready 以后，才替换下一个。
  PodDisruptionBudget（`maxUnavailable: 1`）保证节点排空时也一次只停一个副本。
* **preStop。** 发送 SIGTERM 之前，pod 的 preStop 钩子会等待 `server.preStopDelaySeconds`（5 秒；镜像里没有 shell，
  所以用的是 `platypus-server pre-stop`）。Kubernetes 会立刻把正在终止的 pod 移出 Service 的端点，但 kube-proxy、
  Ingress 控制器和云负载均衡器要过一会儿才知道。这段等待就是留给它们的，避免新连接发到已经停止监听的 pod。
* **收尾时间。** `server.shutdownGraceSeconds`（20 秒）通过 `PLATYPUS_SHUTDOWN_GRACE` 传入。
  `terminationGracePeriodSeconds`（45 秒）至少要等于 preStop + 收尾时间 + 15 秒，否则 chart 会拒绝渲染。
* **就绪检查。** 每 5 秒检查一次 `/readyz`，失败两次就把 pod 移出端点。所以副本连不上数据库时，大约 10 秒内就不再收到请求。
  正在收尾的 pod 早已移出。
* **迁移。** 第一个新 pod 在启动时执行新的迁移。迁移在一个持有 PostgreSQL advisory lock 的事务里进行，
  即使几个 pod 同时启动，也只执行一次。只要迁移只做扩展（见下文），
  旧 pod 就能在新的数据库结构上继续运行并保持就绪。

### 用 partition 先升级一个副本

`rollout.partition`（默认 0）就是 StatefulSet 的 `rollingUpdate.partition`：只更新序号大于或等于它的 pod。
要先在一个副本上试用新版本：

```bash
helm upgrade platypus … --set rollout.partition=2   # with 3 replicas: only platypus-2
kubectl -n platypus rollout status statefulset/platypus
# watch it, then finish the rollout
helm upgrade platypus … --set rollout.partition=0
```

在你把 partition 改回 0 之前，两个版本会同时运行，这符合[新旧版本同时运行](#新旧版本同时运行)的规则。
如果先升级的副本有问题，而这个版本只包含扩展迁移，把镜像改回旧版本就行，旧版本能在新的数据库结构上运行。
如果版本里有收缩迁移，就不能这样退回，只能恢复备份。

### Argo CD

Argo CD 使用的是同一个 StatefulSet，所以修改 chart 版本或 `image.tag` 后同步，副本也会以同样的方式逐个更新。
有两点要知道：

* Argo CD 的健康检查会等 StatefulSet 更新完，所以在最后一个 pod 变为 Ready 之前，Application 一直显示 Progressing。
* 要先升级一个副本，就在 Application 的配置里提交 `rollout.partition`，同步，检查没有问题后提交 `0`，再同步一次。

见 [Kubernetes 部署：Argo CD](deploy-kubernetes.md#argo-cd)。

## 分两个版本修改数据库结构

滚动更新期间，两个版本的服务端共用一个数据库。所以迁移必须让上一个版本仍能工作：

* **扩展（expand）**，任何版本都可以做：增加表、可为空或有默认值的列、索引、触发器。旧版本会忽略它不认识的内容。
* **收缩（contract）**，只能在之后的版本做：删除或重命名旧版本用过的内容，重建表。
  必须等到没有比扩展版本更旧的服务端在运行。

因此，不兼容的结构变化要用两个版本完成：版本 N 加上新结构，并同时写入新旧两种；版本 N+1（或更晚）用标记为
`-- platypus:contract` 的迁移删除旧结构。从 N-1 直接升级到 N+1 就不能滚动升级了：要么停止 N-1 的所有副本，
要么先升级到 N。更新日志会写明哪个版本包含收缩迁移。

服务端在启动时和 `/readyz` 里都会检查数据库结构：

| 数据库里的结构 | 服务端的行为 |
|---|---|
| 比程序旧 | 执行迁移（在锁内，只执行一次），然后启动。 |
| 相同 | 启动。 |
| 比程序新，只有扩展迁移 | 启动并保持就绪：这就是更新期间的 N-1。 |
| 比程序新，并且有收缩迁移要求更新的服务端 | 拒绝启动（`database schema is newer than this server supports`）；已经在运行的，`/readyz` 会失败。 |

收缩迁移会写明能在它之上运行的最旧的服务端：`-- platypus:contract requires=000052 <why>` 表示执行它以后，
只有包含第 52 号迁移的服务端才能使用这个数据库。没有 `requires=` 时，就以这个收缩迁移自己的版本为准。
给贡献者的规则见[设计文档](../design/postgres.md#the-expandcontract-rule-438)。

## 新的存储格式

新的存储格式（例如压缩的列、新的数据编码）要等所有副本都能读取以后才会写入。每个副本在自己的心跳记录里写明能读取哪些格式。
写入时，先用所有副本都认识的格式，直到所有在线的副本都列出了新格式。多副本时，这发生在上一版本的最后一个副本停止以后，
也就是更新完成后几秒，不需要手动操作。只有一个服务端时会立刻切换。读取时新旧两种格式都接受，
所以切换之前写入的记录仍能读取。

因此，先升级的那部分副本可以像其他只含扩展迁移的版本一样退回：只要还有旧副本在运行，就不会写入它读不了的内容。
更新全部完成后，数据库里就有了新格式的记录，这时要退回旧版本只能恢复备份。
到目前为止，以这种方式切换过的格式有：压缩的环境快照（见[主机资产](host-inventory.md#存储和清理)）。

## 新旧版本同时运行

更新期间，以及先升级一部分副本时，相邻两个版本的副本会同时运行，连接着的 agent 也有几个不同的版本。各部分的保证是：

* **副本之间。** 副本之间的通道会为每个连接协商协议版本。旧副本不认识的操作，会返回 `unsupported_op`，
  调用方改用旧的做法。总线事件带有版本号，不认识的字段和主题会被忽略。
  这一点用模拟的旧版副本测试过（`internal/cluster/skew_test.go`）。
* **网页界面和 REST API。** 在同一个主版本内，JSON 只会增加：只有新字段和新接口。字段不会被删除、重命名或改变含义，
  所以从新副本加载的页面能配合旧副本使用，反过来也一样。要去掉的字段会先标记为弃用（并写进更新日志），
  在之后的主版本里才删除。完整的承诺见[使用 REST API](api.md#哪些内容保持不变)。
* **agent。** 服务端会继续接受上一个协议版本的 agent：`MinSupportedProtocolVersion` 最多比 `ProtocolVersion` 低一，
  并且两者不会在同一个版本里一起提高（`internal/link/version.go`，由测试保证）。新的流类型和消息都是可选的：
  旧 agent 会拒绝不认识的流类型（包括收尾通知），服务端随后改用旧的做法；这样的 agent 会在连接关闭后，
  按自己的重试间隔重新连接。请先升级服务端，再升级 agent。
  比 v2.0.0-rc.1 新的 agent 连接 v2.0.0-rc.1 的服务端时收不到插件，因为那个版本的插件用的是旧的签名方式，
  所以在上面不能使用终端、文件和命令。哪些版本一起测试过，见[兼容性](https://platypus.execve.workers.dev/zh/platforms/)。

## 升级 agent

agent 从服务端下载新版本来升级自己。可以在主机页面升级一个，也可以批量升级多个
（[批量操作 → 升级](hosts.md#升级-agent)）；只能升级到更新的版本。批量升级不受服务端重启影响，进度在
*活动 → 任务*里查看（见[批量任务](hosts.md#批量任务)）。有些旧版服务端只在内存里保存批量升级；
从这样的版本更新多个副本时，期间不要启动批量升级：旧副本看不到新副本上的批次，可能把同一个 agent 升级两次。

### v2.0.0-rc.1 的 agent

**这些 agent 要用另一种方法，而且必须在注册后 30 天内完成。** 它们的证书有效期是 30 天，不能续期。由安装命令启动的
agent 也不能升级自己，因为它删除了自己的程序文件，所以点击**升级…** 会失败，并显示 `install_failed`。
在 Linux 和 macOS 上，rc.1 在每台主机上留下了一个文件，它会从服务端下载 agent 并启动。请在主机上，
以运行 agent 的用户身份，结束旧的 agent 并运行这个文件：

```bash
pkill platypus-agent; sh ~/.platypus/agent/reboot-command
```

也可以用[批量操作 → 执行命令](hosts.md#运行命令)，一次处理多台 Linux 主机。这条命令必须在运行它的 agent 结束以后仍能继续：

```bash
setsid sh -c 'sleep 2; pkill platypus-agent; sleep 1; sh ~/.platypus/agent/reboot-command' >/dev/null 2>&1 &
```

每台主机会离线几秒，然后以同一台主机的身份重新上线，运行的是新 agent。从这以后，它会自己续期证书，也能自己升级。
请先在一台主机上试。它下载 agent 的方式和当初的安装命令相同；如果你当时选了不检查证书，这次也不会检查。
装有 cron 的 Linux 主机会在下次重启时自动这样做。在 Windows 上，请停止 agent，再以管理员身份运行一条新的安装命令，它会安装为[服务](agent-link.md#作为-windows-服务运行)。

证书已经过期的主机，需要[恢复](agent-link.md#恢复证书过期的-agent)。

### 服务端提供哪些 agent

按下面的顺序，使用第一个存在的来源：

1. 使用 S3 [对象存储](object-storage.md)时，存储桶里的 `releases/`；
2. 数据目录里的 `releases/`；
3. 容器镜像里自带的 agent；
4. 完整构建里自带的 agent；
5. 与服务端版本相同的 GitHub Release。

镜像里有 Linux、macOS 和 Windows 的 agent，都是 amd64 和 arm64。其他平台的 agent，会在第一次需要时从同一版本的
GitHub Release 下载，并验证签名。如果访问不了（`--release-url off`，或没有外网），这类主机会被当作不支持的平台拒绝，
**添加主机**会说明原因。

前两个来源用于你自己发布的 agent，升级以后仍然保留。如果那里的 agent 所属的版本比服务端旧，
服务端会使用下一个来源，并在日志里写入 `agent_releases_outdated`，注明位置和两个版本。用 Compose 从 v2.0.0-rc.1
升级以后，会出现这条警告，这是正常的，因为它的镜像把 agent 放进了数据卷。要消除警告，删除它们：

```bash
docker run --rm -v platypus_platypus_data:/data alpine:3.22 rm -r /data/releases
```

你用 `task release:dev` 构建的 agent，以及服务端读不了的清单（`agent_releases_unreadable`），都不会被跳过。
运行过 `main` 构建的服务端换成正式发布的版本时，要用同样的方法删除它们，否则会优先于镜像里的 agent。
