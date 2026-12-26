# 端口转发

从自己的电脑访问主机所在网络中的服务：数据库、管理页面、SSH 端口。`platypus-cli`
在你的电脑上监听一个端口，由主机上的 agent 连接服务。主机不需要为此开放任何端口。

[English](../port-forwarding.md)

- [开启](#开启)
- [允许的目标](#允许的目标)
- [使用须知](#使用须知)
- [打开隧道](#打开隧道)
- [使用访问令牌](#使用访问令牌)
- [像 VPN 一样访问整个网络](#像-vpn-一样访问整个网络)
- [隧道的结束条件](#隧道的结束条件)
- [故障排查](#故障排查)

## 开启

默认是关闭的，两处都开启后才能使用：

1. **服务端**：*管理 → 服务端设置 → 端口转发*（需要 `admin:settings` 权限）。
   各项上限也在此处设置：每个用户、每台主机和总计可打开的隧道数，以及隧道的最长时长。
2. **项目**：项目中的*设置 → 端口转发*（需要 `projects:settings` 权限）。
   [允许的目标](#允许的目标)也在此处填写：未填写任何目标时，隧道无法连接任何地址。

![项目的端口转发设置](screenshots/port-forwarding-settings.webp)

之后，角色带有 `tunnels:open` 的每个人，都能通过本项目的任何主机访问列表中的所有目标。
内置角色中，**Operator 和 Admin 有这个权限**；你自己创建的角色只有在
拥有 Admin 的其他所有权限时才有，否则需要在*管理 → 访问控制*中添加。见[权限](permissions.md#内置角色)。

如果某台主机无论如何都不应转发端口，启动它的 agent 时加上 `--no-forwarding`。
对于 [Windows 服务](agent-link.md#作为-windows-服务运行)，先在同一个 PowerShell 中运行下面这一行，再运行安装命令；
把手动启动的 agent 改为服务时也一样：

```powershell
$env:PLATYPUS_AGENT_NO_FORWARDING = 'true'
```

之后再次运行安装命令时，即使没有这个选项，服务也会保留它。

**主机自己的端口仍然可以通过 `ssh` 访问。** 可以打开终端的人，能用[自己的 SSH 工具](ssh-tools.md#主机的端口)
通过 `ssh -L` 访问主机的 `localhost`，即使项目或服务端关闭了端口转发：在主机上打开 shell，本来就能访问这些端口。
用 `--no-forwarding` 启动的 agent 也会拒绝这种访问，这时 VS Code 不能用于这台主机。SSH 工具的开关位于项目的*设置 → SSH 工具*。通过这种方式无法访问其他地址。

## 允许的目标

每一条由地址或名称加端口组成：

| 写法 | 允许 |
|---|---|
| `10.0.3.7:22` | 一个地址的一个端口 |
| `10.0.3.0/24:443,8000-8100` | 一段地址的多个端口 |
| `[fd00:1::/64]:443` | IPv6，写在方括号中 |
| `db.internal:5432` | 一个名称，由主机解析 |
| `*.internal:443` | `internal` 下的所有名称 |
| `host:5432` | 主机自己：回环地址和它自己的所有地址 |
| `10.0.3.0/24:*` | 所有端口 |

agent 检查的是它实际连接的地址。访问主机自己必须有 `host` 这一条，地址范围包含主机的
地址也不够。名称同样不能指向主机自己或云平台的元数据地址。链路本地、组播和保留地址一律
拒绝，下面说的元数据地址除外。

修改会立即作用于已打开的隧道：列表不再允许的连接会断开。

## 使用须知

**较大的地址范围可能包含云平台的元数据地址。** 云主机从 `169.254.169.254` 这样的地址
取得自己的凭据。`0.0.0.0/0` 这样的范围会包含该地址，即使并非有意允许。能打开隧道的
用户，**即每个 Operator**，都可以获取项目中任何一台云主机的凭据，并以该主机的身份使用
云账号，隧道结束后仍然有效。Platypus 不会阻止，只会在项目设置中标出这样的条目，并在活动
日志中标出对这些地址的连接。请只填写需要的地址。

**你电脑上的端口没有密码。** 用 `-L` 打开的隧道存在期间，你电脑上的每个用户都能使用这个
端口。SOCKS 代理（`-D`）有密码，`--no-auth` 会去掉它。默认只有你自己的电脑能连接；
用 `--allow-remote` 可以监听其他机器能访问的地址。SOCKS 不加密，所以使用
`-D --allow-remote` 时，密码和流量会以明文经过你的本地网络。

**你访问的网页也能连接到该端口。** 与 `ssh -L` 相同，浏览器中的网页可以向该端口发送请求，
还可以通过 DNS 重绑定读取响应。不用时请结束隧道；服务本身没有密码时要特别小心。

**连接的用户和目标会记入活动日志**：每条隧道的用户、主机和时长，以及用它访问过的每个目标、
连接次数、字节数和失败次数，以及名称指向的地址。不记录传输的内容。

## 打开隧道

[安装 `platypus-cli`](command-line.md#安装)，版本与服务端一致。然后打开主机页面的**端口转发**：

![在主机页面打开隧道](screenshots/port-forwarding-host.webp)

1. 选择**单个目标**，填写从主机访问时使用的地址，例如 `db.internal:5432`；如果目标是主机自身，填写
   `localhost:5432`。或者选择 **SOCKS 代理**，由你的程序指定目标。
2. 复制命令，在你的电脑上运行。如果服务端使用自己生成的证书，页面会提供
   `platypus-ca.pem`，请把它保存到运行命令的文件夹。
3. 点击**获取代码**，在命令询问时粘贴。代码只能用一次，一分钟内有效，并且只用于它写明的服务端。

```console
$ platypus-cli forward -L 5432:db.internal:5432 --server https://platypus.example.com
Code from the web UI of https://platypus.example.com: platypus.example.com/9a3f6af4-….HGTCXHCE…
Forwarding 127.0.0.1:5432 to db.internal:5432
```

此时可用 `psql -h 127.0.0.1 -p 5432` 连接数据库。按 Ctrl+C 结束隧道。

使用 `-D` 时，命令会显示代理的地址：

```console
$ platypus-cli forward -D 1080 --server https://platypus.example.com
Code from the web UI of https://platypus.example.com: …
SOCKS proxy at socks5h://platypus:<password>@127.0.0.1:1080
$ curl --proxy 'socks5h://platypus:<password>@127.0.0.1:1080' http://wiki.internal/
```

`socks5h` 中的 `h` 表示由主机解析名称。代理只支持 TCP。

一条命令中可以写多个 `-L` 和 `-D`。端口前的 `[BIND:]` 指定监听的地址；端口写 `0` 表示
自动选择一个空闲端口。

## 使用访问令牌

用 `platypus-cli login` [登录](command-line.md#登录)后，指定主机即可，无需代码：

```bash
platypus-cli forward -L 5432:db.internal:5432 --host app-1
```

脚本请使用个人访问令牌。令牌必须写明 `tunnels:open` 这个 scope，没有写 scope 的令牌会被拒绝。

```bash
export PLATYPUS_SERVER=https://platypus.example.com
export PLATYPUS_TOKEN=pat_…
platypus-cli forward -L 5432:db.internal:5432 --project shop --host app-1
```

`--project` 可以写项目的名称或 ID；只有一个项目时不需要。

连接断开后，命令会自动重新连接。使用代码时无法自动重新连接，因为代码只能使用一次：请获取新的代码，再重新运行命令。

## 像 VPN 一样访问整个网络

使用 `--vpn` 后，任何程序都能用原来的地址访问主机所在网络中的服务，不需要设置代理。
**目前仅在 Linux 上测试过**，尚未在 macOS 和 Windows 上测试。

```console
$ sudo --preserve-env=PLATYPUS_SERVER,PLATYPUS_TOKEN \
    platypus-cli forward --vpn 10.0.5.0/24 --project shop --host app-1
Forwarding TCP connections to 10.0.5.0/24, through the network card platypus0
```

现在可以直接使用 `psql -h 10.0.5.20` 和 `http://10.0.5.30/`，按 Ctrl+C 结束。可以写多个
`--vpn`，也可以和 `-L`、`-D` 一起使用。如果用代码而不是令牌，请在主机页面选择
**SOCKS 代理**。

- **允许访问的目标仍由项目的列表决定。** `--vpn` 只指定本地电脑的哪些连接经由主机转发。
  不在[列表](#允许的目标)中的地址或端口会拒绝连接，命令会显示原因。
- **只支持 TCP。** 不支持 ping 和 UDP，也不能解析那个网络中的名称。请使用地址、在
  `hosts` 文件中加一行，或者使用 `-D`。
- **需要 root 或管理员权限**，用来创建虚拟网卡。在 Linux 和 macOS 上用 `sudo` 启动时，
  命令会在连接服务端之前放弃这些权限。在 Windows 上，请在以管理员身份运行的终端中
  启动，并把 [wintun.net](https://www.wintun.net) 的 `wintun.dll` 放到 `platypus-cli.exe`
  所在的文件夹。
- **使用 `sudo` 时无法读取已保存的登录信息**，因为该信息属于你自己的用户。请按上述方式使用访问令牌，或省略 `--host` 并改用代码。
- 命令运行期间，**你电脑上的每个用户都能使用该网络**，你访问的网页也可以，与 `-L` 相同。
  电脑上的容器也可能可以使用，其他电脑则不能。
- **你的电脑所在的网络，或者已经通过其他 VPN 访问的网络，会被拒绝**；包含 Platypus
  服务端地址的网络，以及比 `/8` 更大的网络也一样。请写一个更小的网络，或者使用 `-L` 或
  `-D`。

命令结束后，即使是被强制终止，系统也会删除网卡和它的路由。

## 隧道的结束条件

- 在打开的隧道列表中点击**结束**，主机页面和项目设置中都有。你能看到自己的隧道；有
  `projects:settings` 权限时能看到所有人的。
- 失去权限：你被移出项目、角色不再有这个权限、令牌被吊销，或者端口转发被关闭。
- 用代码打开的：获取代码的那个浏览器会话退出登录时。会话在最后一次使用网页界面 24 小时后
  结束，最迟在登录 30 天后结束。保持终端或远程桌面打开视为使用，保持隧道打开则不视为使用。用令牌打开的：令牌到期时。
- 服务端的上限：默认情况下，隧道 30 分钟没有连接就结束，连接 30 分钟没有数据就断开。
  还可以设置隧道的最长时间，默认没有。

隧道结束时，其所有连接同时断开，包括正在传输的连接。对程序而言，断开表现为连接被
重置，不会被误认为传输已完成。

## 故障排查

| 命令或页面的提示 | 处理方法 |
|---|---|
| port forwarding is turned off on this server / in this project | [开启](#开启) |
| the project does not allow … | 目标不在项目的列表中。访问主机自己时，列表中要有 `host:<端口>`，连接时写 `localhost` |
| the agent of this host does not forward ports | agent 比服务端旧，请升级；或者它启动时用了 `--no-forwarding` |
| the code is wrong, too old or was used before | 重新获取代码 |
| this code is for … | `--server` 的地址与页面的地址不同。如果页面是你自己的服务端，请使用页面的地址 |
| the code does not say which server it is for | 请复制完整的代码。如果代码已复制完整，说明服务端版本低于 `platypus-cli` |
| … overlaps … / this computer already reaches … | `--vpn` 不接管你的电脑自己在用的网络。请使用 `-L` 或 `-D` |
| want an https:// URL | 命令只通过加密连接发送你的令牌或代码。请使用服务端的 `https://` 地址 |
| 证书错误 | 用 `--ca` 指定服务端的 CA，主机页面可以下载这个文件 |

同时建立很多连接时，会变慢，但不会丢失：每条隧道每秒最多新建 50 个连接。通过同一台主机，
每个用户最多同时保持 128 个连接，所有用户合计最多 256 个，超出的会被拒绝。

设计、限制和测量结果见[端口转发](../design/port-forwarding.md)和 [`--vpn`](../design/vpn-mode.md) 的设计文档（英文）。
