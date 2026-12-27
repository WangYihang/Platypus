# 升级服务端

本页讲的是第 2 版。不能从第 1 版升级：第 2 版是另一个程序，不会保留第 1 版的任何内容。请把它当作新程序[安装](install.md)。

> **正在从 v2.0.0 或它的候选版本升级？** 请先按照[该版本的说明](https://github.com/WangYihang/Platypus/blob/v2.2.0/docs/zh/upgrading.md)升级到 v2.2.0。
> 那里还说明了怎样手动备份，以及怎样处理 v2.0.0-rc.1 的 agent。

升级会中断多久，取决于服务端的运行方式：

| 部署方式 | 升级过程 |
|---|---|
| 单个文件（systemd） | 重启一次，中断几秒。 |
| Docker Compose | 重启容器，中断几秒；如果没有提前拉取镜像，还要加上拉取的时间。 |
| Kubernetes，一个副本 | 重启 pod，从新 pod 启动到通过 `/readyz` 期间会中断，一般是 10 到 30 秒。 |
| Kubernetes，多个副本 | 滚动更新，不停机：始终有副本处理请求，agent 会转到仍在运行的副本。[升级到 v2.8.0](#多个副本升级到-v280) 时要先停止所有副本。 |

前三种会中断，因为只有一个服务端在维持 agent 连接和提供 API。服务端恢复以后，agent 会自己重新连接：重试的间隔是随机的，
最长 20 秒；如果地址没有响应，20 秒后放弃这次尝试。后台任务会从中断的地方继续。只有多副本部署才需要
PostgreSQL 和 S3 对象存储（见[多副本](deploy-kubernetes.md#多副本)）。

不管用哪种方式：

1. 阅读[更新日志](../../CHANGELOG.md)中从当前版本到新版本的内容，或者较短的[新版本有什么变化](whats-new.md#升级之前)。
2. [备份服务端](backup.md)：一条命令，不用停止服务端。
3. 如果某个版本的说明要求逐个版本升级，就不要跳过中间的版本（见[分两个版本修改数据库结构](#分两个版本修改数据库结构)）。
4. 升级完服务端，再[升级 agent](#升级-agent)。

**退回旧版本。** 每次都要先备份，因为数据库迁移不能撤销。从 v2.8.0 [退回 v2.2.0](#数据与退回-v220)必须使用备份。从 v2.2.0 [退回 v2.1.0](#从-v210-升级到-v220)时，只要数据没有损坏，就用不到备份：直接用原来的数据库启动旧版本，不会丢失数据。
在其他版本之间退回，要恢复备份。启动哪个版本，写在命令里（脚本的 `PLATYPUS_VERSION=`、`docker run` 的镜像、Helm 的 `--version`）；
使用 Compose 时写在 `.env` 的 `PLATYPUS_VERSION` 里。

## 用一条命令升级

适用于 Docker Compose（在 Compose 文件所在的目录里运行），以及用 `platypus-server install` 安装的 systemd 服务（用 root 运行）：

```bash
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/upgrade.sh
sh upgrade.sh --dry-run
sh upgrade.sh
```

第一次运行只说明会做什么，不做任何改动：新旧版本、退回旧版本会不会丢数据、备份放在哪里。第二次运行会先问你，然后：

1. 检查新版本的签名，并在旧版本仍在运行时下载新版本；
2. 在当前目录做一份备份。这个文件只留在本机，所以没有密码（[这意味着什么](backup.md#做一次备份)）。确认一切正常以后，请把它删掉；
3. 启动新版本，等它完成数据库迁移。然后用 [agent 识别服务端的密钥](agent-link.md)确认这还是同一台服务端，而不是一个空数据库；
4. **如果新版本启动不了，或者没有原来的数据，自动退回旧版本。** 如果数据库已经被新版本改得旧版本用不了，脚本会恢复刚才的备份。
   备份之后几分钟里服务端保存的数据会丢失，脚本会明确告诉你。

不写版本号时升级到最新版本，也可以指定，例如 `sh upgrade.sh v2.2.0`。只有当前运行的是候选版本时，才会升级到候选版本。
加上 `--yes` 就不再询问。使用 Compose 时，脚本只把版本号和镜像的摘要写进 `.env` 的 `PLATYPUS_VERSION`，不改别的；
使用 systemd 时，旧程序保留为 `platypus-server.old`。

当前运行的版本必须是 v2.1.0 或更新，并且能访问 GitHub；也可以用 `--release-url` 指定镜像站，这时要写明版本号。
Kubernetes 请用 [Helm](#kubernetes)，用 `docker run` 启动的容器请[手动替换](install.md)。

使用 systemd 时，请把 `PLATYPUS_` 开头的设置写在 `/etc/platypus/platypus.env` 里：如果写在 drop-in 里，或者改了数据目录，
脚本会停下来，因为它可能备份错服务端。

**PostgreSQL：** 请先用 `pg_dump` 导出数据库；脚本既不导出，也不恢复它。

### 升级失败时

脚本最后会说明正在运行的是哪个版本。有四种情况它会停下来，剩下的需要你处理：

- **新版本还在运行，但 30 分钟后仍未就绪。** 它可能在执行[耗时较长的迁移](#耗时较长的迁移)，所以脚本不会停止它。
  请查看日志：`docker compose logs -f platypus-server` 或 `journalctl -fu platypus-server`。
- **脚本被中断**，例如按了 Ctrl-C，或者 SSH 连接断了。用 `docker compose ps` 或
  `systemctl status platypus-server` 查看是否有服务端在运行。如果没有，按下文手动恢复旧版本。
  通过 SSH 操作时，请在 `tmux` 或 `screen` 里运行脚本。
- **两个版本都启动不了。** 原因在日志里。使用 PostgreSQL 时，把你导出的数据恢复到一个空数据库，再启动旧版本。
- **恢复备份失败**，例如磁盘满了。备份文件还在：腾出空间，然后加上 `--replace` [恢复它](backup.md#恢复)。

要手动换回旧版本：把 `.env` 里的 `PLATYPUS_VERSION` 改成旧版本，然后运行 `docker compose up -d --wait`；
使用 systemd 时，用 `platypus-server.old` 覆盖 `platypus-server`，再重启服务。

## 新版本提醒

有新版本时，管理员会在状态栏和 *管理 → 服务端状态* 里看到提醒，并有链接指向更新内容和本指南。
如果正在运行的版本有已知的、已经修复的安全问题，提醒里会说明。管理员可以隐藏某个版本的提醒，
这对所有管理员生效，直到下一个版本发布。

为此，服务端每天向 `api.github.com` 查询一次版本列表；有新版本时，再从 `github.com` 下载它带签名的 `release.json`。
请求里不包含这台服务端的任何信息，但 GitHub 会看到请求来自哪个地址。只有运行候选版本的服务端才会收到候选版本的提醒，
`main` 分支的构建不会查询。

要关闭提醒，请在 *管理 → 服务端设置* 里关掉*有新版本时提醒管理员*（`updates.notice`）。
`--release-url off` 也会关闭它，同时关闭所有下载。

## 服务端收到 SIGTERM 后做什么

每种部署方式都用 SIGTERM 停止服务端（systemd、`docker compose`、kubelet）。服务端不会立刻退出，而是先收尾：

1. `/readyz` 立刻返回 503，负载均衡器不再发来新请求。
2. 拒绝新的 agent 连接（`503 Retry-After: 1`）。有多个副本时，还会交出 leader 角色，后台任务随即转到另一个副本。
   服务端自己为主机做的事也会停下，例如收集主机信息、安装系统插件，主机重新连接后继续。
3. 交出自己的 agent。每条连接不再接受新的流，等已经打开的流（RPC、命令、文件传输）结束，
   然后通知 agent 在 3 秒内重新连接，再关闭连接。具体延迟是随机的，避免一个副本的 agent 全部同时重连。
   前面有负载均衡器时，agent 会连到另一个副本。这期间发给该 agent 的请求会等它重新连上，不会失败。
4. 不会自行结束的连接会立刻关闭，与收尾时间的长短无关：终端、远程桌面、SSH 连接和端口转发，包括其他副本为本副本的主机打开的。
   关闭时使用 WebSocket 代码 1012 和原因 `connection_moved`，录像会正常保存。终端的标签页会保留，说明服务端已重启；
   服务端和主机都恢复连接后，可以在那里打开新的终端。
5. 正在处理的 HTTP 请求、命令和文件传输，最多有 `--shutdown-grace`（`PLATYPUS_SHUTDOWN_GRACE`，默认 20 秒）的时间完成，
   到时间还没结束的会被中断：
   - 浏览器里的上传和下载会在重启后[继续](transfers.md#断开后继续下载)，文件夹的打包下载会重新开始。
   - [批量任务](hosts.md#批量任务)（运行命令、升级 agent、安装插件）里还在执行的主机，状态变为 `unknown`，
     重试这个任务会再对它们执行一次。还没开始的主机，会由另一个副本执行，或在重启后执行
     （命令只有以 `async` 方式启动时才会这样）。
6. 在数据库里一次性关闭自己所有连接的会话，等录像摘要生成完，退出集群，然后退出进程。
   如果在这之前被强制结束，或者时间不够，下次启动时会关闭这些会话。

整个收尾和清理过程最多需要 `--shutdown-grace` 再加大约 15 秒，数据库很慢或某一步卡住时也一样：每一步都有自己的时限。
再过 2 秒还没有退出时，服务端会记录 `shutdown_forced`，并以代码 1 退出。进程管理器强制结束服务端之前，至少要留出这么多时间：
Compose 的 `stop_grace_period` 是 40 秒，chart 的 `terminationGracePeriodSeconds` 是 45 秒，systemd 默认的
`TimeoutStopSec` 是 90 秒。

## 单个文件

systemd 服务可以用[脚本](#用一条命令升级)升级。手动升级时，先[备份](backup.md)，然后用
[快速开始](quickstart.md#1-获取程序)里的脚本，把新版本装到旧版本的位置：

```bash
sudo systemctl stop platypus-server
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sudo PLATYPUS_VERSION=<new version> sh
sudo systemctl start platypus-server
```

数据库迁移在启动时执行。服务端恢复响应后，agent 会在 20 秒内重新连接。
升级会结束打开着的终端。它们的标签页会保留，可以在那里打开新的终端。

## 从 v2.2.0 升级到 v2.8.0

2.3 到 2.7 没有发布。只有一个服务端时，按[通常的步骤](#升级服务端)做就可以，也可以[用一条命令升级](#用一条命令升级)。
**有多个副本时，请先全部停止**，见[下文](#多个副本升级到-v280)。

主机不需要重新注册，已有的 agent 可以继续使用。服务端升级后也请[升级 agent](#升级-agent)：[SSH 工具](ssh-tools.md)、[加入密钥](join-key.md)、
[直连复制](command-line.md#直接复制大文件)、[插件的设置](plugins/USERS.md#设置和密钥)、STUN，以及[过去的网络](hosts.md#过去的网络)中的原因，都需要新版 agent；
agent 是旧版时，[拖入文件](transfers.md#拖入文件)后页面会请你填写文件夹。使用 SSH 工具和直连复制还需要新版 `platypus-cli`。

### 升级到 v2.8.0 之前

**服务端的飞书机器人已移除。** 如果设置了 `--feishu-webhook`，升级后那个群不再收到主机的消息，直到你用同一个地址[添加用于所有项目的渠道](notifications.md#改用渠道)。
这需要在网页界面里手动操作一次。机器人的其他旧设置也不再起作用。保留它们时服务端仍能启动，日志和*管理 → 服务端渠道*页面会列出它们，直到你删除。

**旧的访问令牌。** 在 REST API 中，少数在 v2.0.0 之前创建的令牌，实际权限超出它们列出的权限。现在每个令牌只能进行它列出的操作；没有权限的令牌，只能读取每个已登录用户都能读取的内容。
请查看*账户 → 令牌*，v2.2.0 会在那里标出这些旧令牌。为仍在使用的令牌加上所需的权限，或者吊销它。

**预设和安装链接**的 `plugin_specs` 不能再引用密钥。请删除这些引用，并在主机上填写插件的设置。如果预设里仍有这种引用，服务端不会用它生成安装链接。

**服务端的地址是否变过？** 例如 Cloudflare 快速隧道的名称改变后，所有主机都离线了。请先升级服务端，再[把新地址告诉主机](agent-link.md#服务端的地址变更)：
在每台主机上运行一条安装命令。在 Linux 上，由安装命令启动的 v2.2.0 或更早版本的 agent 会被替换；由系统服务或容器启动的 agent，需要手动把 `PLATYPUS_SERVER` 改为新地址一次，命令会给出提示。
agent 升级到 v2.8.0 并为服务端配置第二个地址后，就不需要再这样操作。

### 多个副本升级到 v2.8.0

**不能滚动升级。** 数据库迁移会[删除 v2.2.0 使用的内容](#分两个版本修改数据库结构)，第一个新副本启动后，旧副本不再就绪。请先导出数据库，停止所有副本，再按通常的方法升级：

```bash
kubectl -n platypus scale statefulset/platypus --replicas=0
kubectl -n platypus get pods --watch   # until none of the server is left
```

`helm upgrade` 会重新启动这些副本。使用 Argo CD 时，请先暂停 Application。如果仍有 v2.2.0 的副本在运行，它的 `/readyz` 会返回 503 和
`schema needs a server that knows version 144`，日志里也有这条信息，请停止它。agent 会自己重新连接。

### 升级到 v2.8.0 之后

**所有项目都会开启 SSH 工具。** 拥有 `hosts:exec` 权限的成员，可以用自己的 `ssh`、`scp` 和 VS Code 连接 agent 已升级的主机，使用的主机用户与终端相同。
shell 按终端的规则录像；`scp`、VS Code 和不带终端的命令[不会录像](ssh-tools.md#哪些会录像哪些不会)。如果不希望使用，请在升级服务端之后、升级 agent 之前，
在项目的*设置 → SSH 工具*里关闭。也可以通过 API 关闭：向 `PUT /api/v1/projects/{pid}/ssh_policy` 发送 `{"enabled": false}`。

**服务端端口还需要开放 UDP**（默认 9443），包括防火墙和端口映射。这样 agent 会向你的服务端查询自己的[公网地址](hosts.md#公网地址)，不必询问网站；直连复制也需要它。不开放也不影响其他功能。

- **Compose**：[用一条命令升级](#用一条命令升级)不会修改你的 Compose 文件。请在 `ports` 里加一行，然后运行 `docker compose up -d`：

  ```yaml
      ports:
        - "9443:9443"
        - "9443:9443/udp"
  ```

  如果 `.env` 里设置了 `PLATYPUS_BIND` 或 `PLATYPUS_PORT`，这一行写成 `"${PLATYPUS_BIND:-0.0.0.0}:${PLATYPUS_PORT:-9443}:9443/udp"`。

- **`docker run`**：加上 `-p 9443:9443/udp`。
- **Helm**：如果你的 `Service` 可以同时使用 TCP 和 UDP，把 `service.stun` 设为 `true`。Ingress 不转发 UDP。
- **systemd**：只需要开放防火墙。

不需要 UDP 端口时，设置 [`--stun-listen=off`](configuration.md)。不希望 agent 询问网站时，在*管理 → 服务端设置 → 主机的公网地址*里关闭*向网站查询*；
v2.8.0 之前的 agent 不受这项设置影响，仍会询问网站。

**已经打开的页面和终端：** 请重新加载页面一次。打开着的终端在这次升级时仍可能让停止过程多等 20 秒，标签页也会关闭，因为停止的是 v2.2.0。
从 v2.8.0 起，终端会立刻结束，标签页会保留，状态栏也会提示重新加载页面。

**请查看*管理 → 服务端状态*。** 现在它检查的[不只是备份](observability.md#网页界面里的服务端状态)，因此可能列出升级之前就存在的问题。

**磁盘即将写满时，可能立即出现告警。** 新规则[磁盘即将写满](alerts.md#规则)在所有项目中开启。在渠道里选择这条规则之前，任何渠道都不会发送这种告警。
*用量过高*只在新建的项目中开启，已有项目的设置不变。

**告警渠道：** 每周摘要的时区改为渠道的时区，用于消息里的所有时间，你原来选择的时区会保留。在 API 里是渠道的 `time_zone`；`weekly_summary.time_zone` 会被拒绝。
通知主机上线和离线的渠道现在会[发送更多内容](alerts.md#主机上线和离线)，不包括 IP 地址、人员姓名和备注。在渠道里开启这种通知，还需要 `hosts:read` 和 `inventory:read` 权限。

**默认关闭的功能：** [加入密钥](join-key.md)和[直连复制](command-line.md#直接复制大文件)。创建者离开后，加入密钥仍然有效，因为镜像依赖这些密钥。
在已有 agent 的主机上执行安装命令时，即使数据目录不同，也不会再添加一台主机。

### v2.8.0 的脚本和 API

- **用首次启动的密钥登录**（`POST /api/v1/auth/token`）已移除，令牌的 `scopes_enforced` 字段和 `scopes_bind` 警告也已移除。这样登录的脚本需要改用[访问令牌](api.md#令牌)。这个密钥仍可用于创建第一个管理员。
- **读取插件日志**需要 `hosts:logs` 权限，只有 `plugins:read` 不再够用。请为读取这种日志的访问令牌和自定义角色加上它。内置角色要么两种权限都有，要么都没有。
- **`GET /api/v1/info`** 只向全局管理员返回所有项目的主机和会话数量。其他用户得到的结果中没有这些字段。
- **安装命令**：注册预设的 `skip_tls_verification` 已移除。服务端会[检查证书](agent-link.md#什么时候不验证证书)，并在新安装链接的 `skip_tls_verify` 里说明命令是否跳过验证。
- **服务端前面有 `--trusted-proxy` 里的代理时**，主机的 `egress_ip` 现在是主机自己的地址，不再是代理的地址。

### 数据与退回 v2.2.0

**过去的网络**从升级时开始记录：此后，服务端会保存[每台主机经由哪台主机连接](hosts.md#过去的网络)。主机何时在线，升级之前的也能看到。主机更换路径的原因，要等它的 agent 升级到 v2.8.0 之后才能知道。

**旧插件：** 如果插件的签名不包含 `plugin.yaml`，v2.8.0 的 agent 不再运行它。只有从 v2.0.0-rc.1 升级上来的 agent 才可能有这种插件。服务端自带的插件会自动替换；第三方插件需要重新签名并重新安装。

**数据库：** 迁移 000141 到 000155 增加表和列，重建渠道的表，并删除飞书机器人的表。

**退回 v2.2.0：** 它无法用升级后的数据库启动，请还原备份。备份之后服务端保存的数据会丢失，包括之后加入的主机。`platypus-cli ssh setup --remove` 可以删除它写入的 SSH 配置。

## 从 v2.1.0 升级到 v2.2.0

按[通常的步骤](#升级服务端)做就可以，也可以[用一条命令升级](#用一条命令升级)。不需要修改任何设置，已有的 agent 可以继续使用；只有[向多台主机发送同一个文件](transfers.md#向多台主机发送同一个文件)和指定了主机用户的角色需要新版 agent。

**不再有 Swagger UI。** 打开 `/swagger/index.html` 会转到*帮助*里的 API 参考，需要先登录。
原来的 *Try it out* 由每个接口的 `curl` 示例代替，复制后填入[访问令牌](api.md#令牌)即可使用。程序仍然可以从 `/swagger/doc.json` 读取接口描述，不需要登录。

**告警渠道**仍然使用英文，需要中文时请在渠道里选择。服务端的飞书机器人仍然使用中文；把 [`--notify-language`](configuration.md) 设为 `en-US` 可以改成英文。

**Webhook（JSON）：** 有人[开始处理或放弃处理告警](alerts.md#谁在处理告警)时，消息里告警的 `event` 是新增的 `taken` 或 `released`。
如果你的程序把 `opened` 以外的值都当作告警结束，需要修改。

**主机无法运行命令时，API 会返回错误：** `POST …/exec` 返回 409，错误代码是 [`not_run`](api.md#错误) 或 `plugin_not_installed`。
以前返回的是带有 `error` 字段的 200，现在已没有这个字段。如果你的程序读取这个字段，需要修改。命令以退出码结束时，仍然返回 200。

**只读用户（Viewer）能在主机页面上看到谁正在操作这台主机**，因为他们有权查看活动日志。不希望显示时，请使用不含 [`activity:read`](permissions.md) 的角色。

**有多个副本时**，等所有副本都升级后，再设置[访问的结束时间](permissions.md#会自动结束的访问)和发送[邀请链接](permissions.md#邀请链接和设置新密码的链接)：
旧副本会忽略结束时间，而且不给出提示；它也不认识邀请链接。
旧副本还不认识[只访问部分主机](permissions.md#只访问项目里的部分主机)的限制，会让这样的成员看到所有主机。
它也会忽略[角色里指定的主机用户](permissions.md#为角色指定主机上的用户)，使用这个角色的人会以 agent 的用户身份操作；它也不认识共享终端的链接。
退回旧版本后也是如此，所以请先移除这些成员，并收回这样的角色。

**数据库：** 迁移 000127 到 000140 增加列、表和索引，并把权限 `desktops:open` 加给角色 Admin，以及和它权限相同的角色；其他数据不变。多个副本可以逐个更新。
等所有副本都升级后，再设置渠道的语言和在新主机上运行的脚本，以及开启远程桌面。

**退回 v2.1.0：** 用原来的数据库启动旧版本，SQLite 和 PostgreSQL 都可以，不会丢失数据。再次升级之前，旧版本发给所有渠道的消息都是英文，
也不会在新主机上运行脚本；这期间批准的主机，会在再次升级后运行这些脚本。旧版本不能打开桌面，并且会把桌面的录像列为终端录像，但无法播放。
如果在旧版本中删除了这样的录像（手动删除，或保留期已到），文件仍会留在存储的 `recordings/<id>/` 中，
再次升级后也不会清理，需要手动删除。

## 耗时较长的迁移

迁移执行完之前，服务端不响应任何请求，包括 `/livez`。所有迁移在同一个事务里：如果中途停止服务端，
什么都不会改变，下次启动时从头再来。

**迁移 000102** 会重建登录事件的五个索引。在有 1,000 台主机、一年数据的情况下，SQLite 上用了 3 到 8 分钟，
较长的是刚重启过机器、磁盘还没有缓存的情况；PostgreSQL 上大约 1 分钟。登录事件越多，时间越长。我们的 Compose 文件和
Helm chart 会等待 30 分钟；如果用 SQLite 并且有几千台主机，请先调大 `startupProbe.failureThreshold` 或 `start_period`。

使用 PostgreSQL 的多副本部署中，其他副本这时会继续工作：页面能打开，终端和 `/readyz` 正常，用量数据照常保存。
其他改动大多要等迁移完成，例如新的登录事件，但不会失败。

## Docker Compose

最简单的是用[脚本](#用一条命令升级)。手动升级的步骤见 [Docker Compose：升级](deploy-compose.md#升级)，其中也包括换成新版本的 Compose 文件。先拉取镜像（`docker compose pull`）可以缩短中断时间，
然后运行 `docker compose up -d --wait`。健康检查使用 `/readyz`，所以迁移完成、服务端就绪以后，`--wait` 才会返回，
最多给迁移 30 分钟。如果你复制过旧的 compose 文件，请把其中的 `start_period` 从 `30s` 改成 `30m`；
否则 `--wait` 大约 75 秒后就会放弃，而服务端仍在继续。

## Kubernetes

命令见 [Kubernetes 部署：升级](deploy-kubernetes.md#升级)。有多个副本时，chart 会配置好不停机的滚动更新，但[升级到 v2.8.0](#多个副本升级到-v280) 除外：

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
| 属于另一种版本的 Platypus（不是版本号不同） | 拒绝启动（`this database belongs to another edition of Platypus`）：请使用同一种版本的程序。其他版本可以直接使用开源版的数据库，但之后无法退回，除非恢复之前的备份。 |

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
到目前为止，以这种方式切换过的格式有：压缩的环境快照（见[主机资产](host-inventory.md#存储和清理)），
以及[第二步验证](hardening.md#第二步验证)：只要还有不支持它的旧版本副本在运行，就不能设置。退回这样的旧版本后，
只用密码就能登录，已经设置了第二步验证的用户也一样。[会自动结束的访问](permissions.md#会自动结束的访问)也是如此：
有这样的旧副本在运行时不能设置结束时间，旧版本也不理会已经设置的结束时间。退回之前，先移除访问应当结束的成员。

**把多个副本逐个更新到 v2.2.0 时**，等所有副本都更新完再重置密码。旧副本不会让该用户创建的[链接](permissions.md#邀请链接和设置新密码的链接)失效，
也不会让给他设置新密码的链接失效，所以重置之后这些链接还能用。

## 新旧版本同时运行

更新期间，以及先升级一部分副本时，相邻两个版本的副本会同时运行，连接着的 agent 也有几个不同的版本。各部分的保证是：

* **副本之间。** 副本之间的通道会为每个连接协商协议版本。旧副本不认识的操作，会返回 `unsupported_op`，
  调用方改用旧的做法。总线事件带有版本号，不认识的字段和主题会被忽略。
  这一点用模拟的旧版副本测试过（`internal/cluster/skew_test.go`）。
* **访问令牌。** 等所有副本都升级后，再把已有的令牌限制到[指定的项目或地址](api.md#只用于指定项目的令牌)：
  旧副本上已经打开的连接不受这个限制。
* **网页界面和 REST API。** 除更新日志的 *Removed* 一节列出的内容以外，JSON 只会增加：只有新字段和新接口。
  从新副本加载的页面能配合旧副本使用，反过来也一样。完整的承诺见[使用 REST API](api.md#哪些内容保持不变)。
* **agent。** 服务端会继续接受上一个协议版本的 agent：`MinSupportedProtocolVersion` 最多比 `ProtocolVersion` 低一，
  并且两者不会在同一个版本里一起提高（`internal/link/version.go`，由测试保证）。新的流类型和消息都是可选的：
  旧 agent 会拒绝不认识的流类型（包括收尾通知），服务端随后改用旧的做法；这样的 agent 会在连接关闭后，
  按自己的重试间隔重新连接。请先升级服务端，再升级 agent。

## 升级 agent

agent 从服务端下载新版本来升级自己。可以在主机页面升级一个，也可以批量升级多个
（[批量操作 → 升级](hosts.md#升级-agent)）；只能升级到更新的版本。批量升级不受服务端重启影响，进度在
*活动 → 任务*里查看（见[批量任务](hosts.md#批量任务)）。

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
服务端会使用下一个来源，并在日志里写入 `agent_releases_outdated`，注明位置和两个版本。要消除警告，请删除它们；使用 Compose 时：

```bash
docker run --rm -v platypus_platypus_data:/data alpine:3.22 rm -r /data/releases
```

你用 `task release:dev` 构建的 agent，以及服务端读不了的清单（`agent_releases_unreadable`），都不会被跳过。
运行过 `main` 构建的服务端换成正式发布的版本时，要用同样的方法删除它们，否则会优先于镜像里的 agent。
