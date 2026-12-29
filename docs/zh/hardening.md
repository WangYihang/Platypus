# 安全加固

本文说明默认设置提供的保护，以及将服务端接入不受信任的网络之前还需完成的设置。
能够控制服务端的人可以在每台主机上执行命令，因此请按跳板机的标准保护服务端。

## 首要措施

1. **立刻创建第一个管理员**，使用很长的随机密码。在此之前，任何持有首次登录密钥（数据目录中的 `bootstrap.secret`）的人
   都可以创建该管理员。创建管理员后，该密钥会被删除。
2. **不要把 KEK 和数据放在一起**：同时拿到两者的人，能解开所有 CA 私钥。[备份](backup.md)中两者都有，用密码加密。
   `platypus-server install`、Compose 和 Helm 已经分开存放；直接运行 `platypus-server` 时，`ca.kek` 在数据目录中，
   日志中会有警告（`ca_kek_in_data_dir`）。见 [KEK](configuration.md#ca-的密钥加密密钥kek)。
3. **开启第二步验证**：先给自己设置，再要求所有管理员使用（见[下文](#第二步验证)）。
4. **使用浏览器能验证的证书**（见[下文](#tls)）。
5. **限制谁能访问 9443 端口。** agent 和浏览器共用这个端口。如果所有主机都在同一个网络或 VPN 中，就只在那里开放
   （`--listen 10.0.0.5:9443`、Compose 的 `PLATYPUS_BIND`、Helm 的 `networkPolicy.ingressFrom`，或防火墙）。对主机所在的网络，也请开放该端口的 UDP：服务端仅通过 UDP 向 agent 返回
   [主机的公网地址](hosts.md#公网地址)。

## 默认设置

| | 默认 | 建议措施 |
|---|---|---|
| 9443 端口 | 监听所有网卡，TLS 1.2 或更新版本 | 按上面的方法限制访问 |
| 9443 端口的 UDP（STUN） | 仅返回请求方的来源地址。响应长度不超过请求，每个地址每秒最多获得 50 个响应 | 不需要时设置 `--stun-listen=off` |
| 运维端口 9464（指标、pprof、健康检查；不需要登录） | 单个文件：127.0.0.1。Compose：只在自己的网络内。Helm：本命名空间和 `networkPolicy.metricsFrom` | 禁止对外发布 |
| 运行用户 | `install`：非特权的系统用户，并有沙箱限制。镜像：uid 65532，没有任何 capability，根文件系统只读 | 不要用 root 直接运行 `platypus-server` |
| 文件 | 数据目录创建时权限为 0700；密钥文件和首次登录用的密钥为 0600 | 恢复备份时保持数据目录的权限 |
| 新主机 | 等待管理员批准 | 保持*需要管理员批准*开启 |
| Compose 可观测性 profile 中的 Grafana | `127.0.0.1:3000`，`admin` / `admin` | 第一次启动之前，在 `.env` 中设置 `GRAFANA_ADMIN_PASSWORD` |
| agent 对外访问 | 服务端；用其他方式得不到主机的[公网地址](hosts.md#公网地址)时，还会访问 `api.ipify.org` 或 `ident.me` | 在*管理 → 服务端设置*中关闭*向网站查询* |
| 对外访问 | 从 github.com 下载 agent 和地理位置数据，并用发布公钥验证 | `PLATYPUS_RELEASE_URL=off`，或使用镜像站 |

## 第二步验证

开启后，登录需要密码，以及验证器应用显示的 6 位验证码。每个用户在**账号 → 登录**中自己开启。

- 在**管理 → 服务端设置**中可以**要求使用**：*要求第二步验证*，可选无人（默认）、管理员或所有人。这里的管理员是指服务端角色为 `admin`，
  或者服务端角色带有 `admin:` 权限的用户。设置立刻生效：还没有设置的人只能看到设置页面，他们的终端和隧道会断开。
  管理员必须先为自己设置，才能要求其他人使用。
- **恢复代码**有 10 个，在设置时显示。每个可以代替验证码登录一次。请不要和手机放在一起。
- **手机和恢复代码均丢失**：由管理员在**管理 → 用户**中移除第二步验证；[设置新密码的链接](permissions.md#邀请链接和设置新密码的链接)不会移除它。移除之前，请先确认对方的身份，例如打电话核实。
- **唯一的管理员丢失手机和恢复代码**：在服务端上运行 `platypus-server user remove-second-factor 用户名`，需使用服务端的配置和运行账号，
  例如在前面加上 `docker compose exec platypus-server`。无需停止服务端。这个用户现有的登录会在 30 秒内失效。
- **访问令牌不受影响**，要求使用第二步验证时也一样。开启时请检查一遍已有的令牌：它们不需要验证码也能使用。
  但令牌不能移除任何人的第二步验证，也不能更改要求使用第二步验证的范围。
- **更改管理员、更改自己的第二步验证和备份服务端**时，即使已登录，也需再次输入账号密码和验证码。因此，他人即使使用已登录的浏览器
  或窃取会话，也无法获得长期的管理员权限。见[权限和角色](permissions.md)。
- 服务端和手机的**时间**相差不能超过大约 30 秒。
- 验证器的密钥用 KEK 加密保存。KEK 丢失后，只有恢复代码可以用。

验证码无法防范即时转发验证码的钓鱼登录页面，[passkey](passkeys.md) 可以；除上述操作外，也无法保护已登录的浏览器。

### 通过脚本添加管理员

访问令牌不能[改动管理员](permissions.md)。脚本要添加管理员或设置密码，需要在服务端上执行命令，
使用服务端的配置和运行账号，例如在前面加上 `docker compose exec platypus-server`：

```sh
platypus-server user make-admin alice --password-file /run/secrets/alice
platypus-server user set-password alice --password-file /run/secrets/alice
```

- `make-admin` 将已有用户的角色设为 `admin`。用户不存在时会新建，密码从文件中读取，未指定文件时在终端中提示输入。
- `set-password` 可以用于任何用户，会让他的会话和访问令牌全部失效。加上 `--remove-passkeys` 时，
  还会移除他的 [passkey](passkeys.md#账号被他人使用过)。
- 两个命令都会以 `system:command-line` 记在活动日志中。无需停止服务端，30 秒内生效。用 `--password-file /dev/stdin` 时，
  密码不必写进文件。
- 要移除其他用户的管理员角色，或删除管理员，请登录后在**管理 → 用户**中操作。

## TLS

agent 用连接内部的一个固定密钥识别服务端（见 [agent 连接的安全](agent-link.md)）。但外层的 TLS 证书也必须有效，
浏览器、安装命令和 agent 都会检查它。有三种做法：

- **使用反向代理或 Ingress**，配公开受信任的证书：Compose 有[反向代理 profile](deploy-compose.md#反向代理-profile)，
  Kubernetes 有 [Ingress](deploy-kubernetes.md#tls-终止)。不要对外开放服务端自己的端口。在 `PLATYPUS_TRUSTED_PROXIES`
  中填写该代理，且只填写该代理：登录限速和活动日志从其请求头中读取客户端地址。
  代理必须自行设置 `X-Forwarded-For`，或删除客户端发送的请求头。在 nginx 中设置
  `proxy_set_header X-Forwarded-For $remote_addr;`。如果只设置了 `X-Real-IP`，客户端就能冒充任何地址。
- **使用你自己的证书**：把 `cert.pem`（包含证书链）和 `key.pem`（权限 0600，运行服务端的用户能读）放进数据目录。
  证书必须包含 `--external-addr` 中的主机名。服务端不会修改这两个文件，续期后的文件会在一分钟内生效。
  如果证书来自私有 CA，续期时请用同一个 CA：agent 信任的是安装时使用的那个 CA。
- **使用服务端自己的证书**（默认）。浏览器不信任该证书，接受之前，请核对浏览器显示的 SHA-256 指纹和日志中
  `ingress_tls_cert_fingerprint` 那一行是否一致。证书有效期 30 天，服务端会在到期前 10 天续期，
  因此浏览器大约每 20 天会再次提示。agent、安装命令和 CLI 的 `--ca` 信任的是签发它的项目 CA，不受影响。

在不受信任的网络中，请勿使用跳过 TLS 验证的安装命令。如果主机信任服务端的证书，网页界面生成的命令会验证该证书
（[判断方式](agent-link.md#不验证证书的情况)）。

## 机密信息

- 用文件（`*_FILE`）传入机密信息，不要把值写在 `.env` 中或命令行上（见[列表](configuration.md#机密信息和-_file-变量)）。
- 按 Compose 部署文档中的示例设置 `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN` 时，这个令牌永不过期、不限次数，
  还会自动批准主机。请设置 `..._TTL` 和 `..._MAX_USES`，或者去掉 `..._AUTO_APPROVE`。
- 生产环境中禁止使用 `--dev`。

## 用户

- Operator 在主机上执行命令时，使用 agent 的运行账号：Linux 上通常是 root；agent 是
  [Windows 服务](agent-link.md#作为-windows-服务运行)时是 SYSTEM。
- 请尽量减少全局管理员；其他人仅在需要的项目中获得角色。Operator 可以读取和修改项目内主机上的文件，并可执行命令；
  Viewer 不能（见[内置角色](permissions.md#内置角色)）。
- 给脚本和 MCP 客户端各自单独的个人访问令牌，只给少量权限范围，并设置到期时间。
- [端口转发](port-forwarding.md)默认关闭。在服务端和项目中都开启之后，Operator 可以打开隧道，访问项目列表中的所有目标。
  较大的地址范围可能包含[云平台的元数据地址](port-forwarding.md#使用须知)，从而可以获取云主机的凭据，因此请只填写需要的地址。
  用 `--no-forwarding` 启动的 agent 不会转发。
- [远程桌面](remote-desktop.md)默认关闭。在服务端和项目中都开启之后，只有管理员可以打开桌面，除非你把 `desktops:open`
  加到其他角色。桌面可能是他人正在使用的会话。如果主机上的文字不应外传，请不要开启*传送剪贴板*。
- [经由其他主机连接](hosts-behind-hosts.md)默认关闭。在服务端和项目中都开启之后，项目的每台主机都会监听 7420 端口：
  只在主机之间开放它。用 `--no-relay` 启动的 agent 从不为其他主机转接。
- [直接复制大文件](command-line.md#直接复制大文件)默认关闭。在服务端和项目中都开启之后，有权复制文件的用户会知道主机的 IP 地址，
  主机也会向用户电脑提供的地址发送少量很小的 UDP 数据包。其他人无法连接：密钥只对一次复制有效。用 `--no-direct` 启动的 agent 从不直连。
- [加入密钥](join-key.md)默认关闭。在项目中启用后，持有有效密钥的人无需批准即可向项目添加机器。请将密钥限定于自己的网络，
  设置较短的有效期和较少的主机数，用完后吊销。
- *管理 → 服务端设置 → 录像*设置终端和[远程桌面](remote-desktop.md#录像)是否录像。所有改动都记在活动日志中，日志可以下载。

## 及时更新

- 关注仓库的新版本和[安全公告](https://github.com/WangYihang/Platypus/security/advisories)。只有
  [最新的次版本](../../SECURITY.md#supported-versions)会得到修复。
- 核对你下载的文件（见[方法](quickstart.md#1-获取程序)）。每个版本都附有组件清单（`sbom.cdx.json`）。
- 每晚将[服务端的备份](backup.md)保存到另一台机器，将备份密码单独保存，并测试恢复。
