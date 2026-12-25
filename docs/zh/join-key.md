# 让主机自行加入

持有**加入密钥**的新主机会自行加入项目：不需要知道服务端地址，也不需要批准。适用于镜像，或一次添加大量主机。
只添加一台主机时，[安装命令](hosts.md#新主机)更方便，它还会下载 agent。

[English](../join-key.md)

## 启用

1. 在项目的*设置 → 通用 → 加入密钥*中启用（需要 `projects:settings` 权限）。默认关闭。
2. 如需让新主机自行查找其他主机，还要为服务端和项目启用[经由其他主机连接](hosts-behind-hosts.md#开启)。
   启用后，主机会在 7420 端口应答。未启用时，密钥会包含服务端地址，新主机必须能访问该地址。

## 创建密钥

在*主机 → 注册 → 加入密钥 → 新建加入密钥*中创建（需要 `hosts:enroll` 权限）。密钥**只显示一次**。

| | |
|---|---|
| 主机数 | 最多允许多少台主机使用，默认 100。选择*不限数量*后没有上限 |
| 有效期 | 默认 30 天。选择*永不过期*后，只有吊销才会使密钥失效 |
| 密钥中的服务端地址 | 能访问服务端的主机会直接加入 |
| 允许的网络 | 按服务端看到的地址判断。经由其他主机加入时，是那台主机的地址 |
| 标签 | 自动添加到每台加入的主机。如果标签决定[谁能看到主机](permissions.md)，则需要 `projects:settings` 权限 |
| 指定主机 | 项目中主机的地址，最多 8 个，用于[无法自动查找的网络](#无法自动查找时) |

**在密钥失效之前，持有它的人都可以向项目中添加机器**，请像密码一样保管。不再需要时，请在同一页面吊销；
已加入的主机不受影响。

密钥过期或用完后，使用含有该密钥的镜像创建的机器将无法加入。临近失效时，该页面会显示警告：请新建密钥并更新镜像。

## 在主机上使用

主机上需要已有 agent，然后运行：

```bash
platypus-agent join pjoin_...
```

命令行的内容对主机上的其他用户可见。改用文件则不会：

```bash
platypus-agent --join-key-file /etc/platypus/join-key
```

没有主机应答时，agent 会说明尝试过什么、需要检查什么，然后重试：起初间隔几秒，之后最长间隔 5 分钟。
主机加入后，同一条命令只负责连接，不再需要密钥。

## 在镜像中使用

镜像中需要包含三样内容：agent、仅 root 可读的密钥文件，以及一个服务。

- **制作镜像之前不要启动 agent。** 如果镜像包含 agent 的数据目录，用它创建的所有机器会成为同一台主机。
- 每台机器在加入时生成自己的身份。名称相同的机器也是各自独立的主机。
- 请按镜像的实际用途设置主机数和有效期，并将密钥限定于自己的网络。

### Linux

`/etc/systemd/system/platypus-agent.service`：

```ini
[Unit]
Description=Platypus agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/platypus-agent --join-key-file /etc/platypus/join-key --data-dir /var/lib/platypus-agent
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
chmod 600 /etc/platypus/join-key
systemctl enable platypus-agent
```

不要加 `--now`：服务应在新机器启动时运行，而不是在制作镜像时。

### Windows

在机器首次启动时安装服务，例如写在 `C:\Windows\Setup\Scripts\SetupComplete.cmd` 中：

```bat
C:\Platypus\platypus-agent.exe --service install --join-key-file C:\Platypus\join-key
del C:\Platypus\join-key
```

服务会保存一份只有 SYSTEM 和管理员可读的密钥，并在主机加入后将其删除。

### macOS

`/Library/LaunchDaemons/platypus-agent.plist`，所有者为 root：

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>platypus-agent</string>
  <key>ProgramArguments</key><array>
    <string>/usr/local/bin/platypus-agent</string>
    <string>--join-key-file</string><string>/etc/platypus/join-key</string>
    <string>--data-dir</string><string>/var/db/platypus-agent</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
</dict></plist>
```

在 Linux 和 macOS 上，密钥文件会保留。主机加入后，请将其删除。

## 无法自动查找时

新主机通过组播数据包查找同一网段中的主机，地址为 `239.255.74.20`，UDP 端口 7420。

- **AWS、Azure 和 Google Cloud 不转发此类数据包**，或默认不转发；许多无线网络和容器网络也是如此。
  在这些网络中，请在密钥中填写几台主机的地址，或包含服务端地址。
- 路由器不会转发组播，因此同一网段中至少要有一台在线主机。
- 主机的防火墙需要允许新主机访问 TCP 和 UDP 7420 端口。
- 新主机的防火墙需要允许应答进入。应答来自主机自己的地址，而不是组播地址。

## 使用前需要知道

- 应答的主机会得知新主机的地址，以及它持有本项目的密钥，但看不到密钥本身，也看不到与服务端通信的内容。
  网络中的其他机器只能看到有机器在查找 Platypus。
- **移除或拒绝主机时，请同时吊销密钥**：只要密钥仍然有效，持有它的人就可以删除 agent 的数据并重新加入。移除或归档主机时，对话框会提供吊销密钥的选项。
- **密钥属于项目，不属于创建者。** 镜像依赖这些密钥，因此创建者离开项目、失去 `hosts:enroll` 权限或账号被删除后，密钥仍然有效。
  移除成员、修改角色或限制主机时，如果你有 `hosts:enroll` 权限，对话框会列出该成员创建的密钥。请吊销对方可能仍持有的密钥。
- **如果主机长时间关机导致证书过期**，它会在下次启动时重新加入，并在列表中显示为一台新主机，但前提是主机上仍保留密钥，而且密钥仍然有效。
  Windows 服务已经删除了自己保存的密钥；在其他系统上，你可能也已删除密钥文件。此时请在主机上以 root 或管理员身份运行 `platypus-agent join`，并提供有效的密钥：
  主机上的 agent 会接收这个密钥并重新加入。
- 如果主机上已有属于此服务端的 agent，`platypus-agent join` 不会再次添加该主机，以 root 或管理员身份运行时也是如此；agent 只会采用密钥中的地址。
  如果已有的 agent 属于另一个服务端，命令会被拒绝。确实需要第二个 agent 时，请把 `PLATYPUS_DATA_DIR` 设为单独的目录。
- 如果密钥保存在每次启动都会读取的文件中，其中的地址会排在最后：只有主机已知的地址都没有应答时，才会尝试它。
- 尚未在真实的 macOS 机器上试用。
- **[服务端的地址变更](agent-link.md#服务端的地址变更)后**，已加入的主机会得到通知。如果镜像中的密钥只包含旧地址，只要所在网络中有此项目的主机应答，
  新主机仍可加入；在其他环境中，请创建新的加入密钥，并替换镜像中的密钥。
- [更换服务端密钥](agent-link.md#更换服务端密钥)后，请创建新的加入密钥。
- 在项目中关闭此功能后，所有加入密钥停止生效；重新启用后恢复。

[工作原理和安全性](../design/join-key.md)（英文）
