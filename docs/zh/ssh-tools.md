# 用自己的 SSH 工具

在自己的电脑上，用 `ssh`、`scp`、`rsync`、`git` 和 VS Code 操作 Platypus 中的主机。主机不需要 SSH 服务，
也不需要开放端口，你也不需要密钥：连接由 `platypus-cli` 传送，由主机上的 agent 应答。

[English](../ssh-tools.md)

- [设置](#设置)
- [支持的功能](#支持的功能)
- [主机上的用户身份](#主机上的用户身份)
- [Windows 主机](#windows-主机)
- [录像范围](#录像范围)
- [主机的端口](#主机的端口)
- [在项目中关闭](#在项目中关闭)
- [连接的结束条件](#连接的结束条件)
- [故障排查](#故障排查)

## 设置

每台电脑只需设置一次。电脑上需要有 `ssh`（Linux、macOS 和 Windows 都自带），以及与服务端版本相同的
[`platypus-cli`](command-line.md#安装)：

```console
$ platypus-cli login https://platypus.example.com
$ platypus-cli ssh setup
Your SSH configuration has 12 hosts of the project now. Try: ssh web-01
$ ssh web-01
```

在主机页面的**SSH 工具**中可以找到这两条命令。

![主机页面上的 SSH 工具](screenshots/ssh-tools-host.webp)

- **有新主机或主机改名后，再运行一次 `setup`。** 该命令会替换此前写入的内容。
- **有些主机会被跳过**：名称已在你的 SSH 配置中使用、有两台主机同名，或 SSH 不支持该名称。`setup` 会说明原因。
  `--prefix shop-` 会为每个名称添加前缀：`ssh shop-web-01`。
- **名称中有大写字母时**，也可以用小写：`ssh win-01` 能连接 `WIN-01`，除非另一台主机用了这个小写名称。
- **还有其他项目时**，加上 `--project 名称` 再运行一次。
- `platypus-cli ssh setup --remove` 会删除它写入的全部内容。

`setup` 把内容写入单独的文件 `~/.ssh/platypus_config`，并在 `~/.ssh/config` 的开头加一行来引用它。
这个文件中有 `StrictHostKeyChecking no`。此处这样设置是安全的：Platypus 通过 agent 的证书识别主机，
到服务端的连接也经过加密和验证，因此检查主机密钥不会提高安全性。该设置只对此文件中的主机有效。

## 支持的功能

| | |
|---|---|
| `ssh web-01`、`ssh web-01 uptime` | 打开 shell，或运行命令并得到它的退出码 |
| `scp`、`sftp`、`rsync` | 使用 `rsync` 时，主机上也要安装它 |
| `git clone web-01:repos/shop.git` | 主机上要有 `git` |
| VS Code：*Remote-SSH: Connect to Host…* | 主机名称会出现在它的列表中。VS Code 会在主机上安装自己的服务，为此主机或你的电脑需要能访问互联网 |
| `ssh -L 8080:localhost:8080 web-01`、`ssh -D` | 只限[主机自己的端口](#主机的端口) |

**不支持**：`ssh -R`、在主机上使用你的 SSH agent（`ssh -A`）、显示主机上的窗口（`ssh -X`），以及容器。
要进入容器，请用 [`platypus-cli terminal --container`](command-line.md#打开终端)。

## 主机上的用户身份

与 Platypus 的[终端](terminal.md)中相同：如果[你的角色指定了用户](permissions.md#为角色指定主机上的用户)，则使用该用户；
否则使用运行 agent 的用户，通常是 root。用户不可自行选择：如果你在该主机上的用户不是 root，`ssh root@web-01` 会被拒绝。
如果写的正是该用户，且服务端和 agent 均为 v2.14.0 或更高版本，则可以连接。
所需权限也相同，即 `hosts:exec`；可连接的主机与网页界面中可见的主机一致。
`scp` 和 `sftp` 可执行的文件操作由该用户在主机上的权限决定，不受*文件*页面的权限和限制约束。

## Windows 主机

`ssh win-01` 打开 PowerShell，与 Platypus 的终端相同，命令也在 PowerShell 中运行。`scp` 的路径写成
`win-01:C:/logs/app.log`；在 `sftp` 中要写 `/C:/logs`。除非自己安装，否则没有 `rsync`。
指定了主机用户的角色会被拒绝，与终端相同。

不带终端时，Windows PowerShell 用 Windows 的旧代码页输出，所以 `你` 或 `ä` 这样的字符可能会变成乱码。
需要 UTF-8 时，在命令前加一行：

```console
$ ssh win-01 '[Console]::OutputEncoding = [Text.Encoding]::UTF8; Write-Output "你好 äöü"'
你好 äöü
```

如果命令将输入的文本原样输出，请勿添加这一行，不添加时输出即为正确。文件会原样复制。
出错后（例如使用了 `Write-Error`），PowerShell 可能会显示并非由你输入的行，例如 `$platypus_ok = $?`：
这是 Platypus 为获取退出码而附加在命令后的内容。

已在 Windows Server 2022 上测试用 VS Code 打开文件夹。VS Code 只等待几秒，供其服务在主机上启动。
在性能很低的测试机上，等待时间不足，调大该时限后才能使用。VS Code 在 Windows 上会查找名为 `sshd` 的进程，所以 agent 用数据目录中的
`ssh\sshd.exe` 处理连接。这是 agent 自己的副本，第一次连接时创建，删除 agent 时一起删除，不监听任何端口。安全软件可能会询问是否允许这个程序。

## 录像范围

如果服务端[录制终端](terminal.md#录像)，`ssh` 中带终端的内容也会以同样的方式录制：shell，以及用 `ssh -t` 运行的命令，
例如 `ssh -t web-01 htop`。录像包括画面和输入的内容，能查看的人也相同。如果录制无法开始，shell 仍然会打开并提示未录制，活动日志中会有一条 `shell.unrecorded`。

**以下内容不会录制：**

- **VS Code**，包括其中的终端。活动日志只显示它启动了 shell、使用了端口。
- **`scp` 和 `sftp`。** 活动日志只记录打开了文件传输，不记录文件名和文件内容。
- **不带终端的命令**，例如 `ssh web-01 uptime`、`rsync` 和 `git`。活动日志记录命令，但不记录其输出。

活动日志还会记录每次连接的用户、主机和时长，以及每个转发的端口。如果要求所有操作都有录像，请在项目中关闭 SSH 工具。

## 主机的端口

`ssh -L` 和 `ssh -D` **只能访问主机自己**，即 `localhost`、`127.0.0.1` 或 `::1`。VS Code 需要这个功能。
即使项目或服务端关闭了[端口转发](port-forwarding.md)，它也可以使用：能在主机上打开 shell 的人，本来就能访问主机自己的端口。
只有以 `--no-forwarding` 启动的 agent 会拒绝，因为该选项由主机的管理者设置。**VS Code 不能用于这样的主机**；
shell、命令和 `scp` 不受影响。要访问主机所在网络中的其他服务，请用
`platypus-cli forward`，允许哪些目标由项目的列表决定。

`ssh -L` 指向其他目标时，仍会在你的电脑上打开端口，但连接会立即断开。用 `ssh -v` 可以看到原因。

## 在项目中关闭

默认开启。在项目的*设置 → SSH 工具*中可以关闭（需要 `projects:settings` 权限）。打开的连接会立即结束，
新连接被拒绝时会说明原因。网页界面中的终端不受影响。

## 连接的结束条件

- 你失去访问权限：你被移出项目、角色不再有 `hosts:exec`，或者 `platypus-cli` 的登录满 90 天到期或被吊销。
  大约 15 秒内生效。
- 管理员关闭了 SSH 工具，或者 agent 或服务端重新启动。

在连接中启动的程序会随连接一起结束。已脱离连接的程序会继续运行，与其他 SSH 相同：
`tmux`、`screen`、`nohup setsid …`。VS Code 在主机上的服务也会继续运行一段时间。

## 故障排查

| `ssh` 的提示 | |
|---|---|
| `Could not resolve hostname web-01` | SSH 配置中没有这个名称：再运行一次 `platypus-cli ssh setup` |
| ssh is turned off in this project | 项目管理员[可以开启](#在项目中关闭) |
| the agent of this host is too old for ssh | [升级 agent](upgrading.md) |
| on this host you are deploy, as your role decides | 不要写用户名：`ssh web-01` |
| the agent of this host is too old to check the user | 不要写用户名，或[升级 agent](upgrading.md) |
| not another user: leave out the user | 服务端版本比 `platypus-cli` 旧。不要写用户名 |
| the user … was not found on this host | 你的角色指定的用户在这台主机上不存在 |
| the agent cannot become another user on Windows | 你的角色指定了用户，而 Windows 主机只接受没有指定用户的角色 |
| the agent of this host runs with --no-forwarding | [`ssh` 不能访问它的端口](#主机的端口)，所以 VS Code 和 `ssh -L` 不能使用 |

`platypus-cli status` 会显示你是否仍处于登录状态。

**尚未测试**：macOS 主机，以及在 macOS 电脑上使用。

设计，以及没有采用的方案：[SSH 工具](../design/ssh-tools.md)（英文）。
