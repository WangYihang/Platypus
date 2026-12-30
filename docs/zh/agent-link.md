# agent 和它的连接

每个 agent 通过一个 HTTPS 地址连接服务端。在 HTTPS 之内，agent 和服务端用自己的密钥确认对方的身份，并把所有内容再加密一次。
所以两者之间可以有终止 TLS 的反向代理、Ingress 或 CDN：它们读不到连接的内容，改动也会被发现。

## 安装命令

在 *主机 → 注册* 中为主机生成安装命令。命令中有服务端的密钥，所以 agent 只和这个服务端通信。每个令牌只能使用一次。

- **不要在你不信任的网络中使用“跳过 TLS 验证”。** 此时网络路径上的任何人都可以替换脚本和程序。此选项只影响下载，不会保存。
  此选项默认关闭；[证书状态](#不验证证书的情况)会说明何时需要开启。
- 命令运行期间，主机的管理员能在进程列表中看到令牌，在 Linux 上其他用户也能看到。如果 Windows 记录命令行，令牌会写进安全日志。
- 脚本会把程序和服务端给出的校验和对比，不一致就不运行。
- 手动启动 agent 时，`GET /api/v1/install/trust` 给出 `--server-key`（`PLATYPUS_SERVER_KEY`）和 `--tls-ca`
  （`PLATYPUS_TLS_CA`；或 `--tls-ca-file`）的值。密钥可能以连字符开头，因此请使用等号，写作 `--server-key=KEY`。只有主机自己不会信任服务端的证书时，才有 CA。

### 不验证证书的情况

生成安装命令时，服务端会像新主机一样连接命令中的地址，检查该地址使用的证书，结果保留一分钟。
无论如何命令都会验证服务端，因此*跳过 TLS 验证*默认关闭；页面会说明证书是什么、以及何时需要开启。可以随时手动更改。

| 命令中的地址使用的证书 | 命令的行为 |
| --- | --- |
| 服务端自己的证书 | 命令带上服务端的 CA，新主机凭它信任服务端 |
| 由公共机构签发、在有效期内、包含该地址 | 用系统的根证书校验 |
| 已过期、属于其他名称，或服务端在此无法交出对应 CA | 验证会失败——请开启此选项，或修复证书 |
| 服务端无法连接该地址来检查，但该地址是[它自己的地址](#服务端的地址变更)之一 | 若服务端有自己的 CA，命令会带上它，这样能访问该地址的主机仍信任服务端；状态为 `unknown` |
| 不是服务端自己的地址 | 不带任何 CA；页面会说明 |

- 当该地址上的证书就是服务端自己的证书时，命令会带上服务端的 CA；当服务端无法连接该地址来检查、但自身有 CA 时，也会带上——这样能访问该地址的新主机仍可信任服务端。如果前面是使用公共证书的代理，或是明文监听，命令不带任何 CA，而是用系统的根证书校验服务端。
- 在 `unknown` 情况下命令带上了 CA，而前面实际上是使用公共证书的代理时，下载可能失败，因为所带的 CA 并不为该代理的证书背书。请修复服务端访问该地址的方式或其证书，而不要先去开启跳过开关；最快的办法是让服务端能访问它自己的地址，过约一分钟后再建立一个**新**链接——因为检查结果会缓存约一分钟。[经由其他主机](hosts-behind-hosts.md#添加新主机)的命令无需如此：它会先用所带的 CA、再用系统的根证书各试一次，两者都校验名称。
- 所带的 CA 会加入校验服务端的信任来源，并且始终校验名称。在许多系统上（例如 Debian 的 curl 与 wget，它们在 `--cacert`/`--ca-certificate` 之外仍保留系统根证书），系统的根证书同样有效，因此由公共机构签发的证书也会被接受；在 Windows PowerShell 5.1 上则只信任所带的 CA。
- BusyBox 的 `wget` 无法验证 TLS（也不认识 `--ca-certificate`），因此 `wget` 命令会拒绝它并提示改用 `curl`；在只有 BusyBox 的主机上请使用 `curl` 命令。
- 在 API 中，新安装链接的 `certificate`、`carries_server_ca` 和 `skip_tls_verify` 字段给出结果，`install_command` 与其一致。
- [经由其他主机](hosts-behind-hosts.md#添加新主机)的命令始终验证证书：只要服务端有自己的 CA，它们就会带上——无论直连命令对该地址的检查结果如何。网关是经由它自己的链路到达服务端、而忽略命令中的地址的，因此到达网关的证书就是服务端自己的证书。命令会先用所带的 CA、再用系统的根证书各试一次，两者都校验名称。

### 一个数据目录只运行一个 agent

要把主机换到另一个服务端，或者手动替换 agent，先停止正在运行的 agent（`kill <pid>`，或停止它的服务），再运行新的命令。
使用同一数据目录启动第二个 agent 时，后者等待五秒，显示正在运行的进程，然后以退出码 1 结束。它不做任何更改，也不消耗令牌。只有同一服务端的安装命令例外：它会将[新地址](#服务端的地址变更)提供给正在运行的 agent。

如果主机上已有 Windows 服务，或者在 Linux 上已有以 root 运行的 agent，没有相应权限的用户执行安装命令时，
命令不做任何更改，只显示说明。请以管理员或 root 身份执行一条新的安装命令，因为每次执行都会计入命令的使用次数。

从网页界面升级时，无需停止 agent 或运行安装命令。如果确实需要第二个 agent，请使用 `--data-dir`。

### 重启后自动运行和自我升级

**主机重启后**，Linux 上以 root 运行的 agent 由 cron 启动，因此 cron 必须支持 `/etc/cron.d`。在 Windows 上，agent 是
[一个服务](#作为-windows-服务运行)。在其他情况下，主机会保持离线，安装命令会给出提示：请安装 cron，或使用
[systemd 单元](#作为-systemd-服务运行)。开机时不下载任何东西。

**从网页界面升级时**，agent 检查发布版本的签名和程序的校验和，并且只接受更新的版本。agent 先测试新程序能否在这台主机上启动，
再替换自身的程序，并将旧程序保留为 `.bak`。任何一步失败，旧 agent 都会继续运行。如果新版本可以启动但无法连接，不会自动恢复为旧版本。

有两种 agent 不会升级，并会说明原因：

- 不能写入自己程序的 agent，例如 `ghcr.io/wangyihang/platypus-agent` 镜像。请用新镜像启动一个容器，并把数据目录放在卷上。
  自行构建的容器可以升级，但重新创建后会恢复为旧版 agent；
- Windows 上不是服务的 agent。请把它变成服务。

### 作为 systemd 服务运行

运行安装命令，再停止它启动的 agent，改由 systemd 启动。以 root 运行时，写在 `/etc/systemd/system/platypus-agent.service` 中：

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

删除的两个文件是 cron 任务。留着它们，cron 也会启动 agent。如果以普通用户运行，请加上 `User=`，并把两行中的主目录都换成那个用户的。

### 作为 Windows 服务运行

用“以管理员身份运行”打开 PowerShell，在其中运行安装命令。agent 会成为服务 `platypus-agent`，随 Windows 启动。
没有管理员权限时，agent 在当前窗口中运行，重启后不会恢复；这时请以管理员身份运行一条新的安装命令。

| | |
|---|---|
| 程序 | `C:\Program Files\Platypus\platypus-agent.exe` |
| 数据：身份、插件 | `C:\ProgramData\Platypus\agent` |
| 日志 | 数据目录中的 `logs\agent.log`，10 MB，另外保留两个更早的文件；崩溃信息在 `logs\stderr.log` |
| 账号 | `LocalSystem` |
| 出错退出时 | 前两次由 Windows 在 5 秒后重新启动，之后每次间隔一分钟 |

**服务以 `LocalSystem` 运行**：在 Platypus 中有权使用这台主机的终端或执行命令的人，在主机上拥有 SYSTEM 权限。
如果改用权限较低的账号，agent 将无法控制服务、查看所有文件和进程，也无法自我升级。

只有 SYSTEM 和管理员能读取或修改这些目录和这个服务。如果 `C:\ProgramData\Platypus` 属于其他人、其他人可以写入，
或者它是一个链接，安装就会停止。

如果升级到一半时断电，程序可能不在原处。请把旧程序放回去：

```powershell
Move-Item "$env:ProgramFiles\Platypus\platypus-agent.exe.bak" "$env:ProgramFiles\Platypus\platypus-agent.exe"; Start-Service platypus-agent
```

要删除服务、它的数据和程序：

```powershell
& "$env:ProgramFiles\Platypus\platypus-agent.exe" --service remove; Remove-Item -Recurse -Force "$env:ProgramFiles\Platypus"
```

**把手动启动的 agent**，或者由计划任务启动的 agent **变成服务**：

1. 停止它和它的计划任务。
2. 以管理员身份运行一条新的安装命令。主机记录不变：身份从当前用户主目录中的 `.platypus\agent` 复制。
   如果数据在其他位置，改用 `--service install --data-dir <directory>` 运行 agent 程序。
3. 主机上线以后，删除旧目录。里面还有这台主机的密钥。

## 证书有效期和续期

主机的证书有效期是 90 天（`--agent-cert-ttl`、`PLATYPUS_AGENT_CERT_TTL`，至少 1 小时；修改只影响新证书）。
过了大约三分之二时，已连接的 agent 会续期。续期失败会重试，剩余不到 3 天时在日志中记为错误。
过期的证书不能续期：离线更久的主机必须[重新注册](#恢复证书过期的-agent)。

吊销证书、拒绝、归档或[移除](#停止-agent-或移除主机)主机时，它的连接会立刻关闭。同一 agent、同一密钥的所有证书会一起吊销。

### 恢复证书过期的 agent

agent 会写入这样的日志，并且每小时重试一次：

```
certificate expired at <time> (offline longer than its lifetime, or installed by a version without renewal); it cannot renew itself; re-run the install command from the web UI to re-enroll this host
```

1. 在网页界面中生成一条新的安装命令，在主机上运行。旧的 agent 发现后会退出。
2. 主机会显示为一台新主机；如果设置为需要批准，它会等待批准。
3. 打开它的页面，让它[替换旧主机](#重新安装-agent-之后)，就能保留旧主机的 ID、名称、标签和历史。

## 主机记录和批准

新主机在 *主机 → 待批准* 中等待批准，除非它的令牌会自动批准，或者设置为不需要批准。批准之前，agent 不能连接。

agent 上报的机器 ID 未经验证，持有令牌的人可以发送任意内容。因此新的 agent 不会自动接管已有主机，必须由人工决定。

注册令牌可以限定一台机器，填它的 `/etc/machine-id` 的内容。其他机器上的 agent 会被拒绝；agent 版本过低或主机没有机器 ID，
因而未发送此 ID 时，也会被拒绝，原因记录在 agent 的日志中。此限制可防止误用，但无法防止攻击。
这个 ID 只用于这项检查：克隆出来的机器不会因此变成冲突。

### 重新安装 agent 之后

重新安装 agent 时，如果旧的数据目录已经不在，它就是一台新主机，可以立即使用，或者在批准之后使用。它连接后会上报机器 ID 和[硬件信息](#同一台机器的识别方式)。
如果其中一项与一台离线或已归档的主机相同，新主机的页面会提示，列表中会显示*重新安装？*。硬件相同时，等待批准的主机也会有提示。有 `hosts:manage` 权限的人可以选择：

- **替换旧主机** X，如果是同一台机器：X 保留 ID、名称、标签和历史，换成新的 agent。旧 agent 的证书会吊销。
  新主机的会话、录像、传输记录和任务会转到 X；它自己的标签、备注和为它采集的数据会被删除。agent 会重新连接一次，打开的终端和正在进行的传输会中断。
  如果新主机上还有没完成的任务，服务端会拒绝替换。
- **两台都保留**，如果这台机器是 X 的副本，例如克隆的虚拟机或用镜像恢复的机器。以后不再询问。

两台主机均在线时，无论 ID 是否相同，都视为两台机器：不会提示，也不能替换 X。新主机的页面显示“机器 ID 重复”以及它属于哪台主机，选择保留两台之后也一样。如果在 X 关机时启动它的副本，而硬件相同或者未知，仍然会有提示，所以替换之前请先确认。

旧主机已经[移除](#停止-agent-或移除主机)时没有提示，新主机直接得到这个机器 ID。重装操作系统后机器 ID 也会变，这时只能靠硬件识别。

旧版本的 agent 可能在注册时就发来机器 ID。如果它属于另一台主机，新主机要等待批准，即使令牌会自动批准。这个版本的 agent 发送它只用于检查令牌。

### 同一台机器的识别方式

两台主机上报的硬件 ID 相同，就是同一台机器。硬件 ID 是固件中的 UUID，和 `dmidecode -s system-uuid` 显示的一样。
如果其中一台没有，就看型号和序列号是否都相同，但只限物理机。

这**只是提示，不是证明**：agent 可以上报任何内容。提示不会影响批准，agent 也不会知道有提示，只有人才能替换主机。

- **多台同时在线的主机上报相同的值时，该值对这些主机均无效。** 它们可能是副本，或者厂商为所有机器写入了同一个值。
- **没有这些值的情况**：Linux 上的 agent 不是以 root 运行；agent 在容器中运行（否则得到的是宿主机的 ID）；虚拟化平台不提供，例如未加 `-uuid` 的 QEMU。厂商未填写的值（例如 `Default string`）也视为没有。主机页面会说明原因。
- **agent 在注册时就上报**，这样批准的人能看到提示。*拒绝*会删除这些值。
- 查看或搜索它们需要 `inventory:secrets` 权限。

如果一台主机上报的硬件和以前不同，例如磁盘被移到另一台服务器，这台主机会继续工作。[时间线](inventory/changes.md#变化)会多一条
“机器已更换”，每天最多一条；对应的[告警规则](alerts.md)默认关闭。

虚拟机副本的硬件 ID 取决于平台。**仅在 QEMU 和 Firecracker 上实际测试过**，其他信息来自厂商文档、源代码或第三方资料：

| 平台 | 副本得到 |
|---|---|
| 没有加 `-uuid` 的 QEMU、Firecracker | 没有硬件 ID（已测试） |
| Azure、Google Cloud、VirtualBox | 新的（厂商文档） |
| libvirt `virt-clone` | 新的（源代码） |
| AWS、Proxmox | 新的（第三方资料） |
| VMware | 选择 *I copied it* 后是新的；复制的 vApp 保留旧的（厂商文档） |
| Hyper-V | **旧的**（第三方资料） |

### 在线和离线

agent 已连接，并且最近一分钟内收到过它的消息，主机就是在线。连接关闭时，主机立刻变为离线；agent 没有响应时，在一分钟内变为离线。
[主机上线和离线的消息](alerts.md#主机上线和离线)和离线[告警](alerts.md)只看最近一分钟，因此短暂的重新连接（例如升级后）不会发出通知。

## 停止 agent 或移除主机

需要 `hosts:manage` 权限。在主机页面的 **⋯** 菜单中操作，或者调用 `POST …/hosts/:hid/stop` 和 `…/remove`：

| | 主机在线 | 主机离线 |
|---|---|---|
| **停止 agent** | agent 退出，主机重启后也不会再启动 | 不能操作 |
| **移除主机** | agent 删除自己的文件并退出，证书被吊销，主机被归档 | 证书被吊销，主机被归档。**文件留在主机上** |
| **归档主机** | 不提供 | 主机不再出现在列表中。如果 agent 重新连接，主机会恢复 |

停止和移除都会断开这台主机的终端、文件传输和端口转发，并记入活动日志。

**停止的 agent** 只能在主机上启动，页面会给出命令：对于用安装命令安装的 agent，命令会删除数据目录中的 `stopped` 文件并启动 agent；对于服务，则为 `systemctl enable --now` 或 `Start-Service`。也可以运行一条新的安装命令。`stopped` 文件存在时，服务无法启动。

**agent 会删除**：数据目录中自己的程序、身份、设置、插件和日志；`/etc/cron.d` 中自己的任务；`~/.platypus/proof.json`；Windows 上自己的服务；以及[上面的 systemd 单元](#作为-systemd-服务运行)。修改过的单元会停用并保留。修改过的 cron 任务原样保留，需手动删除其中启动 agent 的一行。同一主机上其他 agent 的文件也会保留。agent 只按代码中的固定清单删除，不跟随链接，目录为空时才删除目录。未删除的内容会在网页界面中逐项列出：

- 不是 agent 创建的文件，以及这些文件所在的目录；
- 不在 agent 自己目录中的程序：程序来自软件包、镜像或由他人放置；
- Windows 上正在运行的程序，Windows 下次重启时会删除它。

**agent 在容器中运行**，或作为普通用户的服务运行但无权修改该服务，或由 supervisord 等程序运行时，会被其他程序再次启动。此时停止操作会被拒绝，并提示应停止的对象；移除时会提示还需删除的内容。容器再次启动后，如果令牌仍然有效，agent 会注册为一台新主机，等待批准；令牌设为自动批准时，会直接批准。所以也要吊销这个令牌。

**agent 没有删除文件时**（主机离线，或 agent 版本过低，不支持此功能），服务端从此拒绝它，被拒绝的 agent 会退出。在主机上以运行 agent 的用户删除这些文件：

```sh
systemctl disable --now platypus-agent 2>/dev/null; pkill -u "$(id -u)" platypus-agent; rm -rf ~/.platypus/agent ~/.platypus/proof.json /etc/cron.d/platypus-agent /etc/systemd/system/platypus-agent.service
```

如需在这台主机上重新安装 agent，无需先删除这些文件：新的安装命令会重新注册这台主机。只有在 Windows 上没有管理员权限时，要先删除数据目录。如果用了 `--data-dir`，就改为删除那个目录。Windows 上的命令见[作为 Windows 服务运行](#作为-windows-服务运行)。

**一台主机上有多个 agent 时**，这条命令也会停止同一用户的其他 agent，要重新启动它们。如果第二个 agent 用自己的 `--data-dir` 运行第一个 agent 的程序，移除第一个就会删除这个程序：给每个 agent 各用一份程序。

## 在终止 TLS 的代理后面运行

1. 给代理配置主机信任的证书，并让它在 `/api/v1/agent/link` 上放行 WebSocket 升级请求。
2. 让代理连接服务端自己的 TLS 端口。或者用 `--listen-plain`（`PLATYPUS_LISTEN_PLAIN=1`）启动服务端，
   并把 `--listen` 设为**只有代理能访问**的地址：这时网页界面和 API 自己没有 TLS。
3. 把 `--external-addr` 设为公网的 `host:port`。其他地址在*管理 → 服务端设置 → 服务端地址*中添加，
   其他名称也可以用 `--agent-hostname` 添加（可以写多次；在 `PLATYPUS_AGENT_HOSTNAMES` 中用逗号分隔）。
   使用其他名称的 agent 会被拒绝。
4. 把[新地址](#服务端的地址变更)告诉已有的 agent。

## 服务端的地址变更

只记录了旧地址的主机会离线，但主机记录会保留。处理步骤：

1. 用新地址打开网页界面，以管理员身份登录。页面上方会询问地址是否已变更，选择*今后使用 …*。
   如果已经设置了新的 `--external-addr` 并重新启动了服务端，则不会询问。
2. 如果所有主机都已离线，*主机*页面会说明原因，并提供*生成命令*按钮。在每台主机上，以运行 agent 的用户执行这条命令。
   其他新生成的安装命令效果相同。

主机上的 agent 会改用新地址，并在几秒内重新连接。命令会显示结果，且不消耗注册令牌。
如果该 agent 属于另一个服务端，则不做任何更改。

| agent 的运行方式 | 处理方法 |
|---|---|
| 由安装命令启动，在后台运行 | 执行命令。macOS 上 v2.2.0 及更早版本的 agent 会提示需要修改的内容 |
| systemd 服务 | 执行命令。v2.2.0 及更早版本的 agent 会提示需要修改的内容 |
| Windows 服务 | 以管理员身份执行 Windows 命令 |
| 在容器中运行 | 把容器的 `PLATYPUS_SERVER` 改为新地址，然后重新创建容器 |
| 经由[其他主机](hosts-behind-hosts.md)连接 | 双方均为 v2.8.0 或更高版本时，中间的主机恢复后会自动恢复，无需处理 |

**[passkey](passkeys.md#更换域名)** 只能在添加时使用的域名下使用。更换域名之前，请确认所有用户都知道自己的密码；更换之后需重新添加。

**配置两个地址后**，其中一个失效时无需处理。在*管理 → 服务端设置 → 服务端地址*中每行填写一个地址，
例如隧道的地址和内网地址。服务端会把这些地址告诉所有已连接的 agent（v2.8.0 或更高版本），
agent 无法连接其中一个时，会尝试下一个。新的安装命令使用第一个地址。
**不再由你控制的地址应当移除**，否则主机会继续尝试连接它。

**Cloudflare 快速隧道**（`trycloudflare.com`）在每次启动 `cloudflared` 时都会得到新的随机名称。
这类名称被其他地址取代后，服务端会将其从列表中移除，因为它可能分配给他人；其他地址则会保留，直到你将其移除。
如需固定名称，请使用自己的域名创建命名隧道：先执行 `cloudflared tunnel create`，再执行 `cloudflared tunnel route dns`。
详见 [Cloudflare 文档](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/)（英文）。

地址与安全的关系见[设计文档](../design/server-addresses.md#what-an-address-can-do-for-an-attacker)（英文）。

## 密钥

服务端第一次启动时生成自己的密钥，用 [KEK](configuration.md) 加密后保存在数据库中。用 `platypus-server link-key` 可以列出密钥。

agent 把自己的密钥和证书、服务端的密钥和地址保存在数据目录中。只有运行它的用户能读取；在 Windows 上还有 SYSTEM 和管理员。

### 更换服务端密钥

```
platypus-server link-key rotate   # new primary; the old key stays accepted
# wait until every agent has connected at least once
platypus-server link-key retire   # stop accepting non-primary keys
```

**等每个 agent 都连接过，再停用旧密钥。** 在这期间没有连接过的 agent 必须重新安装。不需要重启任何东西。

如果密钥可能已经泄露，请立刻执行 `rotate` 和 `retire`，并重新安装所有 agent。
