# agent 和它的连接

每个 agent 通过一个 HTTPS 地址连接服务端。在 HTTPS 里面，agent 和服务端用自己的密钥确认对方的身份，并把所有内容再加密一次。
所以两者之间可以有终止 TLS 的反向代理、Ingress 或 CDN：它们读不到连接的内容，改动也会被发现。

## 安装命令

在 *主机 → 注册* 里为主机生成安装命令。命令里有服务端的密钥，所以 agent 只和这个服务端通信。每个令牌只能使用一次。

- **不要在你不信任的网络里使用“跳过 TLS 验证”。** 这时网络路径上的任何人都能换掉脚本和程序。它只影响下载，不会保存下来。
- 命令运行期间，主机的管理员能在进程列表里看到令牌，在 Linux 上其他用户也能看到。如果 Windows 记录命令行，令牌会写进安全日志。
- 脚本会把程序和服务端给出的校验和对比，不一致就不运行。
- 手动启动 agent 时，`GET /api/v1/install/trust` 给出 `--server-key`（`PLATYPUS_SERVER_KEY`）和 `--tls-ca`
  （`PLATYPUS_TLS_CA`；或 `--tls-ca-file`）的值。只有主机自己不会信任服务端的证书时，才有 CA。

### 一个数据目录只运行一个 agent

要把主机换到另一个服务端，或者手动替换 agent，先停止正在运行的 agent（`kill <pid>`，或停止它的服务），再运行新的命令。
用同一个数据目录启动第二个 agent 时，它等五秒，说明是哪个进程在运行，然后以退出码 1 结束。它不改动任何东西，也不会用掉令牌。

从网页界面升级不需要这样做。如果确实需要第二个 agent，请使用 `--data-dir`。

v2.0.0-rc.1 及之前的 agent，只有在 Linux 上才能发现。在其他系统上，两个 agent 可能同时运行，之后服务端会
[发现这种情况](terminal.md#终端自己关闭时)。

### 重启后自动运行和自我升级

**主机重启后**，Linux 上以 root 运行的 agent 由 cron 启动，这个 cron 必须会读取 `/etc/cron.d`。在 Windows 上，agent 是
[一个服务](#作为-windows-服务运行)。在其他情况下，主机会一直离线，安装命令也会这样提示：请安装 cron，或者使用
[systemd 单元](#作为-systemd-服务运行)。开机时不下载任何东西。

**从网页界面升级时**，agent 检查发布版本的签名和程序的校验和，并且只接受更新的版本。它先试一次新程序能不能在这台主机上启动，
再替换自己的程序，把旧的留作 `.bak`。任何一步失败，旧 agent 都会继续运行。如果新版本能启动但连接不上，它不会自己退回旧版本。

有两种 agent 不会升级，并会说明原因：

- 不能写入自己程序的 agent，例如 `ghcr.io/wangyihang/platypus-agent` 镜像。请用新镜像启动一个容器，并把数据目录放在卷上。
  你自己做的容器可以升级，但重新创建后又会变回旧的 agent；
- Windows 上不是服务的 agent。请把它变成服务。

### 作为 systemd 服务运行

运行安装命令，再停止它启动的 agent，改由 systemd 启动。以 root 运行时，写在 `/etc/systemd/system/platypus-agent.service` 里：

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

删除的两个文件是 cron 任务。留着它们，cron 也会启动 agent。如果以普通用户运行，请加上 `User=`，并把两行里的主目录都换成那个用户的。

### 作为 Windows 服务运行

用“以管理员身份运行”打开 PowerShell，在里面运行安装命令。agent 会成为服务 `platypus-agent`，随 Windows 启动。
没有管理员权限时，agent 在当前窗口里运行，重启后不会恢复；这时请以管理员身份运行一条新的安装命令。

| | |
|---|---|
| 程序 | `C:\Program Files\Platypus\platypus-agent.exe` |
| 数据：身份、插件 | `C:\ProgramData\Platypus\agent` |
| 日志 | 数据目录里的 `logs\agent.log`，10 MB，另外保留两个更早的文件；崩溃信息在 `logs\stderr.log` |
| 账号 | `LocalSystem` |
| 出错退出时 | Windows 在 5 秒后重新启动它，前两次如此，之后每次等一分钟 |

**服务以 `LocalSystem` 运行**：在 Platypus 里能使用这台主机的终端或运行命令的人，在主机上就是 SYSTEM。
换成权限更小的账号，agent 就不能控制服务、查看所有文件和进程，也不能升级自己。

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

1. 停止它和它的计划任务。如果忘了停止，v2.0.0-rc.2 之前的 agent 不会被发现。
2. 以管理员身份运行一条新的安装命令。主机还是原来那一台：身份从你的主目录里的 `.platypus\agent` 复制。
   如果数据在别的位置，改用 `--service install --data-dir <directory>` 运行 agent 程序。
3. 主机上线以后，删除旧目录。里面还有这台主机的密钥。

## 证书有效期和续期

主机的证书有效期是 90 天（`--agent-cert-ttl`、`PLATYPUS_AGENT_CERT_TTL`，至少 1 小时；修改只影响新证书）。
过了大约三分之二时，已连接的 agent 会续期。续期失败会重试，剩余不到 3 天时在日志里记为错误。
过期的证书不能续期：离线更久的主机必须[重新注册](#恢复证书过期的-agent)。

吊销证书、拒绝或归档主机时，它的连接会立刻关闭。同一 agent、同一密钥的所有证书会一起吊销。

### 用 v2.0.0-rc.1 注册的 agent

**请在证书到期之前换掉它们**，方法见[升级服务端](upgrading.md#v200-rc1-的-agent)。它们的证书只有 30 天有效期，不会续期；
由安装命令启动的那些还不能升级自己。

### 恢复证书过期的 agent

agent 会写入这样的日志，并且每小时重试一次：

```
certificate expired at <time> (offline longer than its lifetime, or installed by a version without renewal); it cannot renew itself; re-run the install command from the web UI to re-enroll this host
```

1. 在网页界面里生成一条新的安装命令，在主机上运行。旧的 agent 发现后会退出。
2. 主机等待批准，并标明与旧主机冲突。选择**替换**旧主机，就能保留旧主机的 ID、名称、标签和历史。

## 主机记录和批准

新主机在 *主机 → 待批准* 里等待批准，除非它的令牌会自动批准，或者设置为不需要批准。批准之前，agent 不能连接。

agent 发来的机器 ID 只是它自己的说法，持有令牌的人可以发送任何内容。所以新的 agent 绝不会自己接管一台主机：
如果它的机器 ID 或指纹与另一台主机相同，它就要等待批准，即使令牌会自动批准，并且会显示冲突。有 `hosts:manage` 权限的人可以选择：

- **批准为新主机**：两台主机都保留。
- **替换 X**，用于重装过 agent 的机器：X 保留 ID、名称、标签、历史和录像，换成新的 agent。旧 agent 的证书会吊销。
- **拒绝**。

令牌可以绑定机器 ID。这能防止用错，但防不了攻击。

### 在线和离线

agent 已连接，并且最近一分钟内收到过它的消息，主机就是在线。连接关闭时，主机立刻变为离线；agent 没有响应时，在一分钟内变为离线。
[外部通知](notifications.md)和离线[告警](alerts.md)只看最近一分钟，所以短暂的重新连接，比如升级之后，不会发出通知。

## 在终止 TLS 的代理后面运行

1. 给代理配置主机信任的证书，并让它在 `/api/v1/agent/link` 上放行 WebSocket 升级请求。
2. 让代理连接服务端自己的 TLS 端口。或者用 `--listen-plain`（`PLATYPUS_LISTEN_PLAIN=1`）启动服务端，
   并把 `--listen` 设为**只有代理能访问**的地址：这时网页界面和 API 自己没有 TLS。这种模式下 [mesh](#mesh-网络) 不能使用。
3. 把 `--external-addr` 设为公网的 `host:port`。agent 使用的其他名称用 `--agent-hostname` 添加
   （可以写多次；在 `PLATYPUS_AGENT_HOSTNAMES` 里用逗号分隔）。使用其他名称的 agent 和令牌会被拒绝。
4. 生成新的安装命令，重新安装 agent。

## 密钥

服务端第一次启动时生成自己的密钥，用 [KEK](configuration.md) 加密后保存在数据库里。用 `platypus-server link-key` 可以列出密钥。

agent 把自己的密钥和证书、服务端的密钥和地址保存在数据目录里。只有运行它的用户能读取；在 Windows 上还有 SYSTEM 和管理员。

### 更换服务端密钥

```
platypus-server link-key rotate   # new primary; the old key stays accepted
# wait until every agent has connected at least once
platypus-server link-key retire   # stop accepting non-primary keys
```

**等每个 agent 都连接过，再停用旧密钥。** 在这期间没有连接过的 agent 必须重新安装。不需要重启任何东西。

如果密钥可能已经泄露，请立刻执行 `rotate` 和 `retire`，并重新安装所有 agent。

## mesh 网络

请让它保持关闭：没有主机需要它，它也不能让连不上服务端的主机连上。它是上文说的连接之外的另一个网络，目前只有服务端加入，
不管 agent 的 `--mesh-*` 和 `--peers` 怎么设置。

新部署默认关闭它。在有这个设置之前就存在的部署，升级后仍然启用。要关闭它，设置
*管理 → 服务端设置 → mesh 网络 → 运行 mesh 网络*，然后重启服务端的每个副本。
启用时，服务端在 `/api/v1/mesh/link` 接受 mesh 连接，并在本地网络里广播自己（mDNS，除非关闭*局域网发现*）。
