# 安全加固

本文说明默认设置已经做了什么，以及服务端接入你不信任的网络之前，还需要你做什么。
控制了服务端的人，就能在每台主机上运行命令，所以请像对待跳板机一样对待它。

## 先做这几件事

1. **立刻创建第一个管理员**，使用很长的随机密码。在此之前，任何拿到首次登录用的密钥（数据目录里的 `bootstrap.secret`）的人，
   都能抢先创建。有了管理员以后，这个密钥会被删除。
2. **不要把 KEK 和数据放在一起**：同时拿到两者的人，能解开所有 CA 私钥。[备份](backup.md)里两者都有，用密码加密。
   `platypus-server install`、Compose 和 Helm 已经分开存放；直接运行 `platypus-server` 时，`ca.kek` 在数据目录里，
   日志里会有警告（`ca_kek_in_data_dir`）。见 [KEK](configuration.md#ca-的密钥加密密钥kek)。
3. **开启第二步验证**：先给自己设置，再要求所有管理员使用（见[下文](#第二步验证)）。
4. **使用浏览器能验证的证书**（见[下文](#tls)）。
5. **限制谁能访问 9443 端口。** agent 和浏览器共用这个端口。如果所有主机都在同一个网络或 VPN 里，就只在那里开放
   （`--listen 10.0.0.5:9443`、Compose 的 `PLATYPUS_BIND`、Helm 的 `networkPolicy.ingressFrom`，或防火墙）。对主机所在的网络，也请开放这个端口的 UDP：服务端只通过它告诉 agent
   [自己的公网地址](hosts.md#公网地址)。

## 默认设置

| | 默认 | 你要做的 |
|---|---|---|
| 9443 端口 | 监听所有网卡，TLS 1.2 或更新版本 | 按上面的方法限制访问 |
| 9443 端口的 UDP（STUN） | 只告诉询问者它自己的来源地址。回答不会比询问更长，每个地址每秒最多得到 50 个回答 | 不需要时设置 `--stun-listen=off` |
| 运维端口 9464（指标、pprof、健康检查；不需要登录） | 单个文件：127.0.0.1。Compose：只在自己的网络内。Helm：本命名空间和 `networkPolicy.metricsFrom` | 绝不要对外发布 |
| 运行用户 | `install`：非特权的系统用户，并有沙箱限制。镜像：uid 65532，没有任何 capability，根文件系统只读 | 不要用 root 直接运行 `platypus-server` |
| 文件 | 数据目录创建时权限为 0700；密钥文件和首次登录用的密钥为 0600 | 恢复备份时保持数据目录的权限 |
| 新主机 | 等待管理员批准 | 保持*需要管理员批准*开启 |
| Compose 可观测性 profile 里的 Grafana | `127.0.0.1:3000`，`admin` / `admin` | 第一次启动之前，在 `.env` 里设置 `GRAFANA_ADMIN_PASSWORD` |
| agent 对外访问 | 服务端；用其他方式得不到主机的[公网地址](hosts.md#公网地址)时，还会访问 `api.ipify.org` 或 `ident.me` | 在*管理 → 服务端设置*里关闭*向网站查询* |
| 对外访问 | 从 github.com 下载 agent 和地理位置数据，并用发布公钥验证 | `PLATYPUS_RELEASE_URL=off`，或使用镜像站 |

## 第二步验证

开启后，登录需要密码，以及验证器应用显示的 6 位验证码。每个用户在**账号 → 登录**里自己开启。

- 在**管理 → 设置**里可以**要求使用**：*要求第二步验证*，可选无人（默认）、管理员或所有人。这里的管理员是指服务端角色为 `admin`，
  或者服务端角色带有 `admin:` 权限的用户。设置立刻生效：还没有设置的人只能看到设置页面，他们的终端和隧道会断开。
  你自己必须先设置好，才能要求别人使用。
- **恢复代码**有 10 个，在设置时显示。每个可以代替验证码登录一次。请不要和手机放在一起。
- **手机和恢复代码都丢了**：由管理员在**管理 → 用户**里移除第二步验证；[设置新密码的链接](permissions.md#邀请链接和设置新密码的链接)不会移除它。移除之前，请先确认对方的身份，例如打电话核实。
- **最后一位管理员也丢了**：在服务端上运行 `platypus-server user remove-second-factor 用户名`，要使用服务端的配置和运行账号，
  例如在前面加上 `docker compose exec platypus-server`。服务端不用停。这个用户现有的登录会在 30 秒内失效。
- **访问令牌不受影响**，要求使用第二步验证时也一样。开启时请检查一遍已有的令牌：它们不需要验证码也能使用。
  但令牌不能移除任何人的第二步验证，也不能改动谁必须使用它。
- **改动管理员、改动自己的第二步验证和备份服务端**时，即使你已经登录，也要再次输入账号密码和验证码。这样，趁你的浏览器开着时操作的人，
  或者偷到会话的人，就不能把自己变成长期的管理员。见[权限和角色](permissions.md)。
- 服务端和手机的**时间**相差不能超过大约 30 秒。
- 验证器的密钥用 KEK 加密保存。KEK 丢失后，只有恢复代码可以用。

它不能防止假的登录页面把验证码立刻转交出去，在其他操作上也不能保护已经登录的浏览器。

### 用脚本添加管理员

访问令牌不能[改动管理员](permissions.md)。脚本要添加管理员或设置密码，需要在服务端上运行命令，
使用服务端的配置和运行账号，例如在前面加上 `docker compose exec platypus-server`：

```sh
platypus-server user make-admin alice --password-file /run/secrets/alice
platypus-server user set-password alice --password-file /run/secrets/alice
```

- `make-admin` 把已有的用户变成 `admin` 角色。用户不存在时会新建一个，密码从文件里读取，没有指定文件时在终端里询问。
- `set-password` 可以用于任何用户，会让他的会话和访问令牌全部失效。
- 两个命令都会以 `system:command-line` 记在活动日志里。服务端不用停，30 秒内生效。用 `--password-file /dev/stdin` 时，
  密码不必写进文件。
- 要收回别人的管理员角色，或者删除管理员，请登录后在**管理 → 用户**里操作。

## TLS

agent 用连接内部的一个固定密钥识别服务端（见 [agent 连接的安全](agent-link.md)）。但外层的 TLS 证书也必须有效，
浏览器、安装命令和 agent 都会检查它。有三种做法：

- **使用反向代理或 Ingress**，配公开受信任的证书：Compose 有[反向代理 profile](deploy-compose.md#反向代理-profile)，
  Kubernetes 有 [Ingress](deploy-kubernetes.md#tls-终止)。不要对外开放服务端自己的端口。在 `PLATYPUS_TRUSTED_PROXIES`
  里写上这个代理，而且只写它：登录限速和活动日志会从它的请求头里读取客户端地址。
  代理必须自己设置 `X-Forwarded-For`，或者删掉客户端发来的。nginx 里写
  `proxy_set_header X-Forwarded-For $remote_addr;`。如果只设置了 `X-Real-IP`，客户端就能冒充任何地址。
- **使用你自己的证书**：把 `cert.pem`（包含证书链）和 `key.pem`（权限 0600，运行服务端的用户能读）放进数据目录。
  证书必须包含 `--external-addr` 里的主机名。服务端不会修改这两个文件，续期后的文件会在一分钟内生效。
  如果证书来自私有 CA，续期时请用同一个 CA：agent 信任的是安装时使用的那个 CA。
- **使用服务端自己的证书**（默认）。浏览器不认识它，接受之前，请核对浏览器显示的 SHA-256 指纹和日志里
  `ingress_tls_cert_fingerprint` 那一行是否一致。证书有效期 30 天，服务端会在到期前 10 天续期，
  所以浏览器大约每 20 天会再问一次。agent、安装命令和 CLI 的 `--ca` 信任的是签发它的项目 CA，不受影响。

在你不信任的网络里，不要使用跳过 TLS 验证的安装命令。

## 机密信息

- 用文件（`*_FILE`）传入机密信息，不要把值写在 `.env` 里或命令行上（见[列表](configuration.md#机密信息和-_file-变量)）。
- 按 Compose 部署文档里的示例设置 `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN` 时，这个令牌永不过期、不限次数，
  还会自动批准主机。请设置 `..._TTL` 和 `..._MAX_USES`，或者去掉 `..._AUTO_APPROVE`。
- 生产环境绝不要使用 `--dev`。

## 用户

- Operator 在主机上运行命令时，用的是 agent 的账户：Linux 上通常是 root；agent 是
  [Windows 服务](agent-link.md#作为-windows-服务运行)时是 SYSTEM。
- 全局管理员越少越好；其他人只在需要的项目里得到一个角色。Operator 能读取和修改项目内主机上的文件，还能运行命令；
  Viewer 不能（见[内置角色](permissions.md#内置角色)）。
- 给脚本和 MCP 客户端各自单独的个人访问令牌，只给少量权限范围，并设置到期时间。
- [端口转发](port-forwarding.md)默认关闭。在服务端和项目里都开启之后，Operator 可以打开隧道，访问项目列表中的所有目标。
  较大的地址范围可能包含[云平台的元数据地址](port-forwarding.md#使用前需要知道)，也就能拿到云主机的凭据：只填写需要的地址。
  用 `--no-forwarding` 启动的 agent 从不转发。
- [远程桌面](remote-desktop.md)默认关闭。在服务端和项目里都开启之后，只有管理员可以打开桌面，除非你把 `desktops:open`
  加到其他角色。桌面可能是别人正在使用的会话。如果主机上的文字不应外传，请不要开启*传送剪贴板*。
- [经由其他主机连接](hosts-behind-hosts.md)默认关闭。在服务端和项目里都开启之后，项目的每台主机都会监听 7420 端口：
  只在主机之间开放它。用 `--no-relay` 启动的 agent 从不为其他主机转接。
- [直接复制大文件](command-line.md#直接复制大文件)默认关闭。在服务端和项目里都开启之后，有权复制文件的用户会知道主机的 IP 地址，
  主机也会向用户电脑提供的地址发送少量很小的 UDP 数据包。其他人无法连接：密钥只对一次复制有效。用 `--no-direct` 启动的 agent 从不直连。
- *管理 → 服务端设置 → 录像*设置终端和[远程桌面](remote-desktop.md#录像)是否录像。所有改动都记在活动日志里，日志可以下载。

## 及时更新

- 关注仓库的新版本和[安全公告](https://github.com/WangYihang/Platypus/security/advisories)。只有
  [最新的次版本](../../SECURITY.md#supported-versions)会得到修复。
- 核对你下载的文件（见[方法](quickstart.md#1-获取程序)）。每个版本都附有组件清单（`sbom.cdx.json`）。
- 每晚把[服务端的备份](backup.md)存到另一台机器，备份的密码另外保存，并试着恢复一次。
