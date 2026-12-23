# 网页终端

在主机页面点击 **Open terminal**，会在这台主机上启动一个 shell，显示在页面底部的面板里。
一台主机可以同时打开多个终端。关闭终端，里面的 shell 也会结束。

shell 以运行 agent 的用户身份运行，很多时候是 root。如果 agent 的环境变量和请求里都没有设置 `TERM`，
它的值就是 `xterm-256color`（Linux 和 macOS）。

Windows 上的终端使用 ConPTY，需要 Windows 10 1809 或 Windows Server 2019。在更旧的 Windows 上打开终端会报错，并说明原因。

## 选择 shell

默认情况下，服务端按主机的系统依次尝试常见的 shell，打开第一个能启动的：

| 系统 | 尝试的顺序 |
| --- | --- |
| Linux、BSD | `/bin/bash`、`/bin/sh` |
| macOS | `/bin/zsh`、`/bin/bash`、`/bin/sh` |
| Windows | `powershell.exe`、`cmd.exe` |

点击 **Open terminal** 旁边的箭头，可以选择别的 shell：该系统常见的 shell，或者通过 **Custom shell…** 填写任意路径，
比如 `/usr/bin/fish`。自己指定的 shell 启动不了时，不会改用别的。如果主机上没有它，或者 agent 的插件不允许运行它，
终端会关闭，并显示 agent 返回的错误。

浏览器会为每台主机记住上一次成功启动的 shell，下次打开终端时继续使用。选择 **Default** 会恢复成上表的顺序。
记住的 shell 如果启动不了，浏览器就不再记住它。

## 录像

录像包含终端显示过的内容和输入过的内容，密码也在内。项目里有 `recordings:read` 权限的人都能播放和下载录像，
内置角色 Viewer、Operator 和 Admin 都有这个权限。另见
[关闭录像和录像的保留时间](../object-storage.md#turning-recording-off-and-retention)。

## 用 rz 和 sz 传文件

在网页界面的终端里，可以用 `sz` 和 `rz` 传文件，主机上需要安装 `lrzsz` 软件包。它适合在操作主机时顺手传一个小文件；
文件夹和大文件请用 **Files** 页面。

- `sz report.pdf` 把文件传给你。点击 **Save** 下载它，同一条命令里的其他文件（`sz *.log`）也会一起下载，每个最大 1 GiB。
  更大的文件会再询问一次。
- `rz` 从你这里接收文件。点击 **Choose files…** 选择文件，它们会传到当前目录。`rz` 不覆盖已有的文件，`rz -y` 会覆盖。

点击 **Cancel**，或者在终端里按 Ctrl+C，会结束传输，shell 可以继续使用。取消或失败的传输只能从头再来，不能续传。

`sz` 需要 `files:read` 权限，`rz` 需要 `files:write` 权限，和 **Files** 页面一样。每个文件都会出现在 **Transfers** 和活动日志里。
对于传输的文件，终端录像里只有文件名和大小，没有内容。

有些文件里包含传输开始的标记，比如保存下来的终端会话。把这种文件打印出来，看起来就像运行了 `sz` 或 `rz`。
这时终端最多停顿 2 秒，然后继续。在你输入下一行之前，它不再识别传输：运行 `cat session.log; sz a.txt` 之后，
要再运行一次 `sz a.txt`。如果停顿结束后 `sz` 才开始，终端会显示 `rz` 和一行协议内容，然后等待；
按回车，大约 10 秒内就会出现下载提示。

如果 `sz` 什么也不显示，或者只显示一些协议内容，说明它一个文件都打不开，请检查文件名。

限制：每个文件小于 4 GiB，每条命令最多 1000 个文件。下载完成之前，内容都放在浏览器的内存里。
大小未知的文件（`sz -`）最大 1 GiB。Windows 主机上不能用，在 `tmux` 和 `screen` 里也不能用。

## 终端自己关闭时

终端里会显示原因：

- **到主机的连接断了**：agent 停止了，或者它的网络断了。等主机恢复在线后，打开一个新终端。
- **agent 重新连接了**：同一个 agent 建立了新连接，替换了终端正在使用的那个。偶尔出现，通常是网络断开后又恢复了。
- **你不再有访问权限**（关闭代码 4004，`access_ended`）：你退出了登录，会话或令牌被吊销或过期，
  或者你的角色在这个项目里不再有 `hosts:exec`。服务端每 15 秒检查一次打开的终端，不再有权限就关闭它，正在进行的文件传输也会中断。
  如果只是失去了 `files:read` 或 `files:write`，用 `sz` 或 `rz` 进行的传输会中断，终端仍然打开。
  服务端读不到数据库时，终端和传输最多还能继续 5 分钟。

如果终端总是在打开后几秒到一分钟内关闭，说明有两个身份相同的 agent 在运行，互相挤掉对方的连接。
这时主机页面会显示警告。可以这样找到它们：

- 在主机上用 `pgrep -af platypus-agent` 列出正在运行的 agent。留下一个，停掉另一个：运行 `kill <pid>`，或者停止它的服务。
- 服务端日志里，每个被替换的连接有一行 `link.displaced`，另外还有一行 `link.duplicate_agent`，
  两者都带有两个 agent 的地址（`client_ip`、`previous_client_ip`）。两个地址不同，说明是两台机器，
  其中一台是另一台的复制品，agent 也一起复制了。在复制出来的那台上停止 agent，删除它的数据目录
  （默认是 `~/.platypus/agent`），再运行一条安装命令。

当前版本的 agent 如果发现另一个 agent 正在使用同一个[数据目录](../agent-link.md#one-agent-per-data-directory)，就不会启动。
