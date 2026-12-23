# agent 连接的安全

agent 只通过一个 HTTPS 域名连接服务端。双方确认对方的身份时，不再依靠 TLS，而是在 HTTPS 连接里面再做一次
[Noise](https://noiseprotocol.org/noise.html) 握手，之后的所有内容都是端到端加密和认证的。
所以 agent 和服务端之间可以有任何终止 TLS 的反向代理、Kubernetes Ingress 或 CDN，它们只能看到 Noise 密文。

在这个改动之前安装的 agent（使用双向 TLS）连接不上，必须用新的安装命令重新安装。

## 各层保护

| 线路 | 用什么保护 |
| --- | --- |
| agent ↔ 代理 / 服务端 | 普通的 HTTPS。agent 信任系统的根证书，另外还可以指定一个 CA（`--tls-ca`、`--tls-ca-file`、`PLATYPUS_TLS_CA`）。 |
| agent 连接（`GET /api/v1/agent/link`，WebSocket 子协议 `ptps-link-v3`） | `Noise_XK_25519_ChaChaPoly_SHA256`，在 Noise 传输之上再运行 yamux。 |
| 注册（`POST /api/v1/agents/enroll`，`Content-Type: application/x-platypus-noise-enroll`） | `Noise_NK_25519_ChaChaPoly_SHA256`，一次请求和响应就完成。 |
| 升级时的下载 | 普通的 HTTPS，加上原有的清单签名和文件签名。 |
| [mesh](#mesh-网络) | 没有变化（双向 TLS，使用项目证书）。默认关闭。 |

### 连接为什么用 XK

agent 事先就知道服务端的静态密钥（安装时已固定），所以 `XK` 和 `IK` 都能用。选择 `XK` 的原因是：

* agent 在第三条消息里才发送自己的静态密钥和证书，这时服务端新生成的临时密钥已经混入。所以录下来的握手不能重放：
  重放的第三条消息解不开。用 `IK` 的话，第一条消息就足以认证 agent，把它重放给服务端，
  服务端会在确认密钥之前就登记这个会话，并顶掉真正的 agent 的会话；
* 即使服务端的静态密钥以后泄露，也查不出以前连接过的 agent 的身份（前向保密）。

代价是每次连接多出半个往返。

### 注册为什么用 NK

注册必须在一次 HTTP 请求里完成。`NK` 用固定的服务端密钥加密请求（安装令牌和 CSR），并向 agent 证明响应来自服务端。
这时 agent 还没有静态密钥，只能证明自己持有安装令牌。重放一次请求会用掉令牌的一次使用次数，但重放的人读不到响应。

## 数据格式

每次握手的第一条消息前面，都有一段明文的前导：

```
version (1 byte, currently 1)
key id  (8 bytes: SHA-256(server public key)[:8])
hostlen (1 byte)
host    (hostlen bytes: the hostname the agent dialled, lower case, no port)
```

服务端按 key id 选择自己的静态密钥，并拒绝不属于自己的主机名。Noise 的 prologue 是
`"platypus-link/1\x00" + purpose + "\x00" + host`（purpose 是 `link` 或 `enroll`）。
所以在途中修改前导，或者把注册消息当作连接握手来用，握手都会失败。

连接上的每条 Noise 消息，前面都有 2 字节的长度（大端）。一条传输消息最多带 65535 − 16 字节明文。
nonce 是隐含的，不在消息里发送，所以丢失、重放、乱序或被改过的帧都会解密失败，连接随即关闭。

连接握手里携带的数据：

* 第 3 条消息（agent → 服务端）：JSON `{"cert": "<base64 DER>"}`，即 agent 的项目证书。服务端检查：证书由项目 CA 签发，
  有 ClientAuth EKU，在 `issued_certs` 里并且没有吊销，属于这条主机记录所在的项目，
  并且证书里的 Ed25519 公钥转换为 X25519 后，与 agent 的 Noise 静态密钥相同。
* 第一条传输消息（服务端 → agent）：JSON
  `{"status": "ok|pending|rejected|denied|error", "message": "...", "server_keys": ["..."]}`。
  `pending` 表示主机在等待管理员批准。收到 `rejected` 或 `denied`，agent 就不再连接；只有一种例外：
  因为 agent 自己的证书过期而被拒绝时，它每小时重试一次（见[证书有效期和续期](#证书有效期和续期)）。
  `server_keys` 列出 agent 从现在起应该固定的密钥，主密钥排在最前面。

这些检查不只在连接时进行。吊销某条连接所用的证书，拒绝或归档它的主机，都会立刻关闭这条连接，
不管它在哪个副本上（通过总线事件 `agent.revoked`）。另外，每个副本每 2 分钟重新检查一次自己的连接
（`operations.RunLinkRecheck`）：如果证书已吊销或不在记录里，或者主机已拒绝或归档，就关闭连接。

同一轮检查还会关闭证书已过期的连接，看的是握手时使用的那份证书：用服务端的时钟与握手时记下的 `NotAfter` 比较，
日志里是 `link.revoked`，原因为 `certificate expired`。所以连接最多可能比它的证书多存在 2 分钟。只关闭使用这份证书的连接，
不影响该 agent 的其他连接；每个副本只关闭自己的，不经过总线。对长时间不断开的连接来说，这很正常：
续期（见下一节）只保存新证书，连接仍然使用握手时的那份。那份证书到期时连接被关闭，agent 把它当作普通的断线，
马上用磁盘上的新证书重新连接。只有没能续期的 agent，才会因为证书过期而被拒绝。

## 证书有效期和续期

agent 证书的有效期由 `--agent-cert-ttl` 设置（`PLATYPUS_AGENT_CERT_TTL`，默认 90 天，至少 1 小时），
从注册或续期时算起。修改它只影响之后签发的证书。

有效期过了三分之二时（随机提前或推后 5 %），已连接的 agent 会打开一个 `STREAM_TYPE_CERT_RENEW` 流。流的头部就是全部请求；
服务端返回一个 `CertRenewResponse`，然后关闭流。服务端（操作 `renew_agent_cert`，活动日志里是 `cert.renew`）会：

* 按数据库重新检查这条连接能不能接入：证书序列号有记录，是签发给这个 agent 的，没有吊销；主机没有被拒绝、不在等待批准、也没有归档。
  不符合就返回 `refused`；
* 找出同一 agent、同一密钥最新的未吊销证书，对它续期。长时间不断开的连接出示的可能是更早的证书，甚至已经过期；
  那份证书只用来证明 agent 和它的密钥；
* 如果要续期的证书已经过期，返回 `refused`（严格模式：过期的证书永远不能续期）；如果剩余时间超过有效期的一半，
  返回 `too_early`（不记入活动日志）。所以每份证书只续期一次；
* 为同一个公钥签发新证书（原因是 `rotation`）。签发在一个事务里进行：锁住当前证书的那一行，并确认它仍是这个密钥最新的证书。
  所以如果同时有人吊销证书，要么续期被拒绝，要么新证书也一起被吊销；如果同时有两次续期，其中一次会得到 `too_early`；
* PKI 或数据库出错时返回 `unavailable`。

agent 只接受符合这些条件的新证书：属于自己的密钥；agent 和项目与原来相同；由它已有的项目 CA 签发（这个 CA 不能变）；
到期时间更晚。检查有效期时，最早按证书的开始时间计算，所以 agent 的时钟比服务端慢也不会误拒。
然后 agent 用一次原子的重命名替换 `client.crt`。如果这期间磁盘上的密钥变了（主机重新注册过），就丢弃新证书，
并且不再在这条连接上续期。密钥始终不变。现有连接继续使用旧证书，下次连接时才出示新证书，
最晚是旧证书到期、服务端关闭连接的时候（见上文）。这条连接一直不断开的话，每份新证书到了时间，agent 都会继续续期。
旧证书不会被吊销，到期自然失效。

续期被拒绝后，`too_early` 等 6 小时再试，其他情况等一小时；但每次等待最多是证书剩余时间的四分之一（至少一分钟）。
剩余不到 3 天时，日志里记为错误。如果续期的流打不开或读不了，只要连接还在，就一直重试，间隔从一分钟逐渐增加到一小时，上限同上。
旧版服务端不认识这种流，会返回 `unsupported_type`，agent 就等到下次连接再试。

服务端自己用于 [mesh](#mesh-网络) 的证书固定为 30 天，与 `--agent-cert-ttl` 无关，每次启动服务端都会重新签发。

吊销针对的是密钥：吊销任何一份证书，会同时吊销项目里同一 agent、同一公钥的所有未吊销证书，并关闭用其中任何一份建立的连接。

### 用 v2.0.0-rc.1 注册的 agent

用 v2.0.0-rc.1 注册的 agent，证书只有 30 天有效期，也不会续期；由安装命令启动的那些还不能升级自己。
请在证书到期之前，按[升级服务端](upgrading.md#v200-rc1-的-agent)里的方法换掉它们。换上的新 agent 会像其他 agent 一样，
通过自己的连接给现有证书续期，新证书的有效期就是 `--agent-cert-ttl`。已经过期的，必须按下文恢复。

### 作为 systemd 服务运行

用安装命令注册主机以后，停止它启动的 agent，再让 systemd 启动已安装的程序。以 root 运行的 agent，
写在 `/etc/systemd/system/platypus-agent.service` 里：

```ini
[Unit]
Description=Platypus agent
Wants=network-online.target
After=network-online.target

[Service]
Environment=HOME=/root
ExecStart=/root/.platypus/agent/bin/platypus-agent
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
pkill platypus-agent
rm -f /root/.platypus/agent/reboot-command /etc/cron.d/platypus-agent
systemctl daemon-reload
systemctl enable --now platypus-agent
```

删除的两个文件是重启后启动 agent 的 cron 任务。留着它们，cron 也会启动 agent，而两个 agent 使用同一个数据目录时，
只有先启动的那个能运行。agent 从数据目录里得知自己的服务端和身份。如果 agent 以普通用户运行，
请加上 `User=`，并把两行里的主目录都换成那个用户的。

### 作为 Windows 服务运行

用“以管理员身份运行”打开 PowerShell，在里面运行安装命令。agent 会注册，然后成为服务 `platypus-agent`
（在 `services.msc` 里显示为 “Platypus agent”），随 Windows 启动。没有管理员权限时，agent 就在当前窗口里运行，
重启后不会恢复，安装命令也会这样提示。这时请以管理员身份运行一条新的安装命令。

| | |
|---|---|
| 程序 | `C:\Program Files\Platypus\platypus-agent.exe` |
| 数据：身份、插件 | `C:\ProgramData\Platypus\agent` |
| 日志 | 数据目录里的 `logs\agent.log`，10 MB，另外保留两个更早的文件；崩溃信息在 `logs\stderr.log` |
| 账号 | `LocalSystem` |
| 出错退出时 | Windows 在 5 秒后重新启动它，前两次如此，之后每次等一分钟 |

只有 SYSTEM 和管理员能读取或修改这些目录，也只有他们能启动、停止或修改这个服务。如果 `C:\ProgramData\Platypus`
已经存在，并且属于其他人、其他人可以写入，或者它是一个链接，安装就会停止。

服务以 `LocalSystem` 运行，就像 Linux 上的 agent 以 root 运行：在 Platypus 里能使用这台主机的终端或运行命令的人，
在主机上就是 SYSTEM。换成权限更小的账号，agent 就不能控制服务、读取安全事件日志和所有用户的文件、查看所有进程，
升级时也不能替换自己的程序。

agent 升级自己的方式与 Linux 上相同。Windows 不能替换正在运行的程序，所以先把旧程序改名为 `platypus-agent.exe.bak`。
如果电脑恰好在这两步之间断电（可能性很小），程序就不在原处了，服务无法启动，需要管理员把它放回去：

```powershell
Move-Item "$env:ProgramFiles\Platypus\platypus-agent.exe.bak" "$env:ProgramFiles\Platypus\platypus-agent.exe"; Start-Service platypus-agent
```

和 Linux 上一样，如果新版本能启动但连接不上，agent 不会自己退回旧版本。旧程序就是那个 `.bak` 文件。

要删除服务、它的数据和程序，以管理员身份运行：

```powershell
& "$env:ProgramFiles\Platypus\platypus-agent.exe" --service remove; Remove-Item -Recurse -Force "$env:ProgramFiles\Platypus"
```

**手动启动的 agent**，或者由计划任务启动的，也可以这样变成服务：先停止它和它的计划任务，再以管理员身份运行一条新的安装命令。
主机还是原来那一台。服务会从运行命令的用户的主目录里，复制 `.platypus\agent` 中的身份；插件由服务端重新下发。
如果数据在别的位置，请用 `--service install --data-dir <directory>` 运行 agent 程序。旧目录不会被改动；
主机上线以后请删除它，因为里面还有这台主机的密钥。如果忘了先停止手动启动的 agent，安装时会发现，
但 v2.0.0-rc.2 之前的 agent 发现不了。

### 恢复证书过期的 agent

如果 agent 离线的时间超过证书有效期，或者它是用不支持续期的版本注册的（v2.0.0-rc.1，证书 30 天），连接时会被拒绝。
它不会退出，而是写入日志：

```
certificate expired at <time> (offline longer than its lifetime, or installed by a version without renewal); it cannot renew itself; re-run the install command from the web UI to re-enroll this host
```

然后每小时重试一次。只有由安装命令启动（命令里带有令牌）的 agent 才会自己重新注册，而且只在这个进程第一次连接时
（如果注册时连不上服务端，会反复尝试）；以后重试时，绝不会用内存里留着的令牌重新注册。恢复的步骤：

1. 在网页界面的*注册*里生成一条安装命令，在主机上运行。agent 会用新的 agent ID 和密钥重新注册，替换过期的身份；
   旧的 agent 进程发现后会退出。
2. 新 agent 的主机处于待批准状态，并标明与旧主机冲突（机器 ID 相同）。批准时选择**替换**旧主机，
   就能保留旧主机的 ID、名称、标签和历史（见[主机记录和批准](#主机记录和批准)）。

## 主机记录和批准

每个注册的 agent 都有自己的证书和新的 agent ID，并记录在一行主机记录上。连接能不能接入（即上文的 `pending`），
看的就是这一行有没有批准：主机在*主机 → 待批准*里等待管理员批准，除非注册令牌会自动批准，或者设置为不需要批准。
等待批准的主机不会显示为在线，也不计入在线数量：它的 agent 已经注册，但还不能连接。

### 在线和离线

主机是否在线由服务端判断，网页界面、REST 和 MCP 显示的都是这个结果。主机在线要同时满足：已经批准；
它的 agent 在任意一个副本上有连接；最近一分钟内收到过 agent 的消息。所以最后一条连接关闭时，主机立刻变为离线；
如果 agent 没有了响应，或者持有连接的服务端被强制结束，则在一分钟内变为离线。打开着的页面大约 3 秒内跟着更新。

[外部通知](notifications.md)和离线[告警](alerts.md)只看最近一分钟：agent 升级或服务端重启后，如果 agent 马上重新连接，
页面上会短暂显示离线，但不会发出任何通知。

agent 发来的机器 ID 和指纹只是它自己的说法，而任何持有项目注册令牌的人都能注册 agent。
所以仅凭这两项，主机绝不会从一个 agent 转到另一个 agent：

* 同一个 agent（agent ID 相同）重新连接时，更新它自己的那一行，包括身份信息；如果主机已归档，会取消归档。
* 另一个 agent 报告的机器 ID 或指纹，与已属于别的 agent 的主机（不管已批准、待批准、已拒绝还是已归档）相同时，
  它得到自己的一行新记录，状态始终是 `pending`（即使令牌会自动批准），并标明与那台主机冲突。
  原来的主机、它的 agent 和批准状态都不变；冲突在日志里记为 `hosts.identity_conflict`。

待批准列表和主机卡片会显示冲突（“机器 ID与主机 X 相同”）。由有 `hosts:manage` 权限的管理员决定：

* **批准为新主机**（`POST /api/v1/projects/:pid/hosts/:hid/approve`）：两台主机都保留，各有自己的 agent，冲突标记清除。
* **替换 X**（`POST /api/v1/projects/:pid/hosts/:hid/replace`，请求体
  `{"replace_host_id": "<X>", "reason": "..."}`），用于重装过 agent 的机器：新 agent 接手 X 的那一行，所以 X 的 ID、名称、
  标签、历史和录像都保留；X 变为已批准（如果已归档，会取消归档）；待批准的那一行删除；X 的旧 agent 的所有证书被吊销，
  它的连接不管在哪个副本上都会关闭，并且不能再连接。这个决定在活动日志里记为 `host.replace`。
* **拒绝**，和其他待批准的主机一样。

如果 agent 接入时还没有主机记录，那么在连接第一次刷新、把它记到某一行上时，只要那一行没有批准，连接就会关闭。

注册令牌可以绑定机器 ID，但比较的是 agent 自己报告的机器 ID，所以它同样不是安全边界：
它只能避免给一台机器用的令牌被误用在另一台上。

## 密钥

服务端的静态密钥是一个 X25519 密钥，第一次启动时生成，保存在 `server_link_keys` 表里，私钥用服务端的 KEK 加密
（与其他密钥的做法相同）。服务端启动时会在日志里写出公钥：

```
platypus-server link-key          # list keys: id, state, public key
```

密钥写成不带填充的 URL 安全 base64（43 个字符）。agent 的静态密钥就是它原有的 Ed25519 身份密钥，转换为 X25519。

agent 把固定的服务端密钥保存在 `server_keys`，把额外的 TLS CA（如果有）保存在 `tls_ca.crt`，
都在当前身份目录里，和它的密钥、证书放在一起。服务端的地址在数据目录的 `server` 文件里：
已注册的 agent 启动时如果没有指定地址，就使用它。

只有运行 agent 的用户能读取这些文件。在 Windows 上，agent 每次启动时，都把数据目录的权限设为只允许 SYSTEM、管理员和自己的用户访问；
如果目录里还有其他文件，就只设置自己的文件。

## 安装命令

安装命令和安装包都带有服务端密钥，所以即使中间的代理被攻破，agent 也能验证服务端：

* `curl -fsSL https://<server>/api/v1/install/<token> | sh` 返回一个脚本，它设置 `AGENT_SERVER_KEY`，并运行
  `platypus-agent --server-key "$AGENT_SERVER_KEY"`。下载时使用系统信任的证书；如果服务端的证书不受系统根证书信任
  （默认就是由项目 CA 签发的证书），脚本还会导出 `PLATYPUS_TLS_CA`，内容是这个 CA。
* 安装包命令（`platypus-agent --server-key KEY pinst_...`）在命令行上带有密钥，所以安装包被换掉也改不了密钥。
* 手动运行 agent：`GET /api/v1/install/trust`（需要登录）返回 `{"server_key": "...", "tls_ca_pem": "..."}`，
  用 `--server-key` / `PLATYPUS_SERVER_KEY` 和 `--tls-ca`（base64 PEM）/ `--tls-ca-file` 传给 agent。

前两种命令都在命令行上把安装令牌传给 agent。这个进程运行期间，主机的管理员能看到令牌，在 Linux 上其他用户也能看到；
如果 Windows 设置为记录命令行，令牌还会写进安全日志。令牌只能使用一次。以后用来启动 agent 的服务或定时任务里没有它。

只有系统根证书无法为 `--external-addr` 的主机名验证服务端证书时，install trust 接口和安装脚本才会给出要信任的 CA。

### 一个数据目录只运行一个 agent

agent 运行期间一直锁住数据目录里的 `agent.lock`。不管用什么方式，再用同一个目录启动第二个 agent，它最多等五秒让第一个退出，
然后说明是哪个进程在运行，并以退出码 1 结束。它不会用掉安装令牌，也不改动任何东西。

所以，在 agent 正在运行的主机上再次运行安装命令，什么也不会改变。要把主机换到另一个服务端，或者手动替换 agent，
先停止正在运行的那个（`kill <pid>`，或停止它的服务），再运行命令。从网页界面升级不需要这样做。
证书过期的 agent 会放开这个锁，所以它还在运行时也能[恢复](#恢复证书过期的-agent)。

如果确实需要第二个 agent，例如连接另一个服务端，请用 `--data-dir` 给它单独的数据目录。

v2.0.0-rc.1 及之前的 agent 不使用这个锁。在 Linux 上，agent 启动时会在 `/proc` 里查找这样的进程（同一用户、同一数据目录），
找到了同样拒绝启动。在其他系统上，或者文件系统不支持加锁时，第二个 agent 会启动，之后服务端会
[发现这种情况](terminal.md#终端自己关闭时)。

### 程序文件的完整性

安装脚本里有当前发布清单列出的每个 agent 程序的 sha256。它把下载的程序与主机平台对应的那一个比较
（用 `sha256sum`、`shasum`、`sha256` 或 `openssl`；Windows 上用 `Get-FileHash`），不一致，或服务端没有给出时，
就删除下载的文件，不运行它。这个 sha256 写在脚本里，和脚本走的是同一个连接。脚本不检查清单的发布签名，
因为 POSIX sh 和 Windows PowerShell 5.1 里没有通用的 Ed25519 验证工具。如果服务端从官方发布页获取 agent 程序，
它会先检查签过名的校验和，再提供下载。

“跳过 TLS 验证”的安装命令（`download_tls=insecure`），只在下载脚本和第一次下载程序时不检查证书。
这时网络路径上的任何人都能换掉脚本，也就能换掉程序和对应的 sha256。所以只在你信任的网络里使用它，
用来应付主机验证不了的证书。这种不安全的方式不会保存下来。

### 重启后自动运行和自我升级

由安装脚本启动的 agent，会先把自己的程序（已验证）复制到 `~/.platypus/agent/bin/platypus-agent`（权限 0700），
再删除临时下载的文件，并写入 `~/.platypus/agent/reboot-command`。Linux 上的 cron-reboot 系统插件把它安装成一个 `@reboot` 任务。
这需要 Linux、以 root 运行的 agent，以及会读取 `/etc/cron.d` 的 cron。在 Windows 上，agent 则是[一个服务](#作为-windows-服务运行)。
在其他情况下，主机重启后会一直离线，安装命令也会这样提示：请安装 cron，或者把 agent 作为服务运行，
例如用 [systemd 单元](#作为-systemd-服务运行)。这个任务是：

```sh
export PLATYPUS_SERVER='host:port'; exec '/root/.platypus/agent/bin/platypus-agent' --detach
```

开机时不下载任何东西。自我升级时，agent 先验证发布清单的签名和程序的 sha256，并且只接受更新的版本（不能降级），
然后才替换已安装的程序。改动之前，它会先启动一次新程序，确认能在这台主机上运行；再一步完成文件替换，把旧程序留作 `.bak`，
然后以同一个进程 ID 继续运行新程序。所以不管 agent 是怎样启动的（在后台、在终端里、由 systemd 启动，或作为容器），
主机都会自己恢复连接。任何一步失败，旧 agent 都会继续运行。

有两种 agent 不能这样升级，它们会说明原因，并且什么也不改动：

* 不能写入自己程序所在位置的 agent，例如 `ghcr.io/wangyihang/platypus-agent` 镜像，它以普通用户运行。
  请改用新镜像启动一个容器，并把数据目录放在卷上。如果是你自己做的容器，里面的 agent 可以写入自己的程序，它能升级；
  但重新创建容器后，又会变回旧的 agent；
* Windows 上没有作为[服务](#作为-windows-服务运行)运行的 agent，因为没有什么能启动新的 agent。请把它变成服务。

用其他方式安装的 agent（systemd 单元、软件包）就在安装的位置运行；如果已经有 `reboot-command`，会改为指向那个程序。

更早版本安装的 agent 保存的命令，会在每次开机时用 curl 重新下载最新程序；如果安装时跳过了 TLS 验证，还会带上 `-k`。
换成这个版本后，agent 第一次启动时会把它改写成上面那种只用本地文件的命令，并删除旧的 `reboot-ca.crt`；
下次连接服务端时会更新 `/etc/cron.d`。

## mesh 网络

mesh 是服务端和 agent 之间的另一个网络，独立于上文说的连接。没有主机需要它：每个 agent 都有自己到服务端的连接，
这条连接的内容完全不经过 mesh，所以 mesh 也不能让连不上服务端的主机连上。目前只有服务端在 mesh 里有节点；
不管 agent 的 `--mesh-*` 选项和 `--peers` 怎么设置，它都不会加入。

新部署默认关闭 mesh。启用时，服务端在主端口的 `/api/v1/mesh/link` 接受 mesh 连接，
并在本地网络里广播自己（mDNS，除非关闭*局域网发现*）。停用时两者都没有。

在有这个设置之前就存在的部署，升级后 mesh 仍然启用。要修改它，设置 *管理 → 服务端设置 → mesh 网络 → 运行 mesh 网络*，
然后重启服务端；有多个副本时，每个都要重启。agent 不需要重启。

## 在终止 TLS 的代理后面运行

1. 让代理指向服务端，由代理终止 TLS，使用公开受信任的证书。代理必须在 `/api/v1/agent/link` 上放行 WebSocket 升级请求。
2. 可以保留服务端自己的 TLS 监听（代理会重新加密），也可以用 `--listen-plain`（`PLATYPUS_LISTEN_PLAIN=1`）运行服务端，
   并让 `--listen` 绑定在只有代理能访问的地址上。使用明文模式时，网页界面和 API 的 TLS 全靠代理，[mesh](#mesh-网络) 也不能使用。
3. 把 `--external-addr` 设为 agent 连接的公网 `host:port`。agent 可能使用的其他名称，用 `--agent-hostname` 添加
   （可以写多次；在 `PLATYPUS_AGENT_HOSTNAMES` 里用逗号分隔）。主机名不在这个范围内时，服务端会拒绝握手，也会拒绝安装令牌。
4. 在网页界面里生成安装命令，重新安装 agent。

## 更换服务端密钥

```
platypus-server link-key rotate   # new primary; the old key stays accepted
# wait until every agent has connected at least once
platypus-server link-key retire   # stop accepting non-primary keys
```

`rotate` 和 `retire` 直接修改数据库，从下一次握手开始生效，运行中的服务端不用重启。`rotate` 之后，
连接上来的 agent 会在欢迎消息里收到新的密钥列表并固定下来，新的安装命令也带有新密钥。在 `rotate` 和 `retire` 之间
没有连接过的 agent，只有已停用的旧密钥，必须重新安装。

如果服务端密钥可能已经泄露，请立刻执行 `rotate` 和 `retire`，并重新安装所有 agent。
