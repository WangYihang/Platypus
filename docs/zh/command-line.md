# 命令行

用 `platypus-cli` 可以在自己的电脑上或脚本里操作主机：运行命令、复制文件、打开终端、
查看告警、转发端口。它只连接服务端，能做的事不会超过你的账号。

[English](../command-line.md)

- [安装](#安装)
- [登录](#登录)
- [它能做什么](#它能做什么)
- [运行命令](#运行命令)
- [复制文件](#复制文件)
- [打开终端](#打开终端)
- [在脚本中使用](#在脚本中使用)
- [多个服务端和项目](#多个服务端和项目)
- [用 Tab 键补全](#用-tab-键补全)

## 安装

Linux 和 macOS：

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh -s -- --cli
```

Windows：从[发布页](https://github.com/WangYihang/Platypus/releases)下载
`platypus-cli_windows_amd64.exe` 或 `platypus-cli_windows_arm64.exe`，改名为
`platypus-cli.exe`，放到 `Path` 中的某个文件夹。

版本请与服务端一致。

## 登录

```console
$ platypus-cli login https://platypus.example.com
Opening https://platypus.example.com/account/cli?…
Code from the web UI of https://platypus.example.com: …
```

浏览器中的页面会列出 `platypus-cli` 可以做的事。点击**获取代码**，粘贴到终端。
代码只能用一次，一分钟内有效，并且写明了它属于哪个服务端：`platypus-cli` 不会把它发给别的地址，
所以冒充的服务端什么也得不到。终端显示的地址必须与页面上说的一致；如果服务端有多个地址，用你打开的那个登录。
通过 SSH 登录时也可以这样做：在任何一台电脑的浏览器里打开这个地址即可。

登录有效期为 90 天。它是一个访问令牌，可以在 Web 界面的*账号 → 令牌*中看到和吊销；
`platypus-cli logout` 也会吊销它。

令牌保存在系统的密钥库中：macOS 的钥匙串、Windows 的凭据管理器，Linux 上则是
Secret Service（GNOME Keyring、KWallet）。如果没有密钥库，例如没有桌面环境的服务器，
令牌会存到一个只有你能读取的文件里，`login` 会显示它的位置。

**如果服务端使用自己生成的证书**，先在 Web 界面的*账号 → AI 客户端*中下载 CA 证书，
登录时加上 `--ca platypus-ca.pem`。证书检查无法关闭：否则中间人可以读到令牌。

## 它能做什么

| 命令 | |
|---|---|
| `login`、`logout`、`status` | 登录、退出；查看登录到了哪里 |
| `project list`、`project use NAME` | 列出你的项目；选择要使用的项目 |
| `host list`、`host show HOST` | 查看主机，可以用 `--tag`、`--status` 或 `-q` 加文字筛选 |
| `exec` | 在一台或多台主机上[运行命令](#运行命令) |
| `cp` | [复制文件](#复制文件) |
| `terminal HOST` | [打开终端](#打开终端) |
| `ssh setup` | [使用自己的 `ssh`、`scp`、`rsync` 和 VS Code](ssh-tools.md) |
| `task list`、`show`、`follow`、`cancel`、`retry` | 在多台主机上运行的任务 |
| `alert list`、`show`、`ack`、`take` | [告警](alerts.md) |
| `problem list` | 主机上现在有哪些问题 |
| `forward` | [端口转发](port-forwarding.md) |
| `plugin` | [开发自己的插件](../plugins/AUTHORS.md)（英文） |

`HOST` 是主机的名称或 ID。如果两台主机同名，命令会报错并列出两个 ID。
`platypus-cli COMMAND --help` 说明每个选项。

## 运行命令

要运行的命令写在两个短横线之后：

```console
$ platypus-cli exec web-1 -- uname -r
6.12.41
$ platypus-cli exec --tag role=web -- systemctl is-active nginx
Run on 2 hosts of shop (platypus.example.com): systemctl is-active nginx? [y/N] y
web-1 | active
web-2 | offline, nothing was sent
1 succeeded, 1 offline. To try the others again: platypus-cli task retry 5aae2c54-…
```

- **在指定的一台主机上**，输出和退出码就是该命令的。125 表示命令没能运行，或输出太长。
- **在多台主机上**，写出它们的名称，或使用 `--tag KEY=VALUE` 或 `--all`。使用标签或 `--all`
  时会先询问，`--yes` 表示同意。值为空时，例如变量没有设置而写成 `--tag role=`，会报错，
  而不是选中所有主机。尚未批准的主机不包括在内。
- **管道和主机上的变量**需要主机的 shell：
  `platypus-cli exec web-1 --shell -- 'df -h | tail -1'`。
- `--detach` 不等待结果。之后用 `platypus-cli task follow ID` 查看。
- **Ctrl+C 只是不再等待。** 已经在主机上运行的命令会继续。

命令运行超过 5 分钟会被停止。一台主机最多发送 900 KiB 的标准输出和 100 KiB 的标准错误；
在多台主机上运行时，每台各 16 KiB。超出时 `exec` 会说明：可以把输出写到主机上的文件，再用 `cp` 取回，
或者使用 `terminal`。

**输出按文本处理**，不是文本的内容会丢失。如果要得到一台主机输出的每个字节，请加上 `--raw`：

```bash
platypus-cli exec --raw web-1 -- tar -cz /etc/nginx > nginx.tar.gz
```

这需要主机上的 agent 也是这个版本。对于 Windows 主机，`--raw` 不会转换旧程序使用的字符编码。

**在 Windows PowerShell 5 中**，`>` 和 `|` 会把任何程序的输出转成另一种编码的文本，文件因此损坏。请让
`cmd` 来写文件：

```powershell
cmd /c 'platypus-cli exec --raw web-1 -- tar -cz /etc/nginx > nginx.tar.gz'
```

它还按控制台的代码页读取文本，所以中文等文字存入变量或经过 `|` 后会变成乱码。先执行这一行即可：
`[Console]::OutputEncoding = [Text.UTF8Encoding]::new()`。另外，参数里的 `"` 要写成 `\"` 才能传过去。

## 复制文件

`HOST:/path` 表示主机上的路径，其他都在你的电脑上：

```bash
platypus-cli cp nginx.conf web-1:/etc/nginx/nginx.conf
platypus-cli cp -r ./site web-1:/var/www/site
platypus-cli cp web-1:/var/log/syslog web-2:/var/log/dmesg ./logs
```

- 如果目标是目录，就复制到它里面。`-r ./site/.` 只复制 `site` 里面的内容。
- **已经存在的文件会保留**，除非加上 `--force`。复制目录时，其他文件照常复制，退出码为 1。
- 复制单个文件时，连接中断后会接着传，传完后才以它的名称出现。从主机复制目录是一次传完的：
  如果中断，请再运行一次命令。
- 可以运行的程序，复制后仍然可以运行。其他权限、所有者和时间不会复制。
- 复制到主机时，指向文件的链接会复制成文件，指向目录的链接会跳过。从主机复制时，指向目录之外的链接会跳过；
  在 Windows 上，还会跳过名称不被允许的文件，例如 `a:b` 或 `aux.txt`。
- `cp` 不能从一台主机复制到另一台主机。

文件名里有冒号时，前面要有斜线，例如 `./a:b`。

### 直接复制大文件

大文件可以在你的电脑和主机之间直接传输，不受服务端带宽的限制。这个功能默认关闭，管理员需要在两处开启：
*管理 → 服务端设置 → 直连复制*，以及项目的*设置 → 直连复制*。开启后，`cp` 会自动使用它：

- 复制总是先经过服务端开始。如果剩下的部分还需要 15 秒以上，`cp` 会同时尝试直连，至少快四分之一才会改用直连。
  直连中断或变慢时，会继续经过服务端复制。
- 在终端里，`cp` 会在结束时说明有多少内容是直接传输的。
- 大多数家用路由器和云主机都可以直连。UDP 被禁止的网络（许多办公网络是这样）无法直连；手机热点与路由器后面的主机之间也很少能直连。
- 双方借助服务端的 UDP 端口（[STUN](configuration.md)）找到对方，所以 9443 端口也要开放 UDP，或者在服务端设置里填写其他 STUN 服务器。
- 谁可以复制哪些文件仍由服务端决定。活动日志里会有记录，包括电脑连接时使用的地址。内容全程加密。你的电脑和主机会知道对方的 IP 地址。
- 从主机复制目录（`cp -r host:…`）仍然经过服务端。

`cp --no-direct` 只经过服务端。用 `--no-direct`（`PLATYPUS_AGENT_NO_DIRECT`）启动的 agent 从不直连。

## 打开终端

`platypus-cli terminal web-1` 打开主机常用的 shell；`--shell /usr/bin/fish` 可以换成别的。
shell 退出时它也结束，退出码相同。如果开启了录制，服务端会像录制
[Web 界面里的终端](terminal.md)一样录制它。

`--container shop-web` 会在主机的[容器里](inventory/software.md#container-terminal)打开 shell，可以写容器名称或完整 ID：先尝试 `bash`，没有就用 `sh`。

这里不能使用 `sz` 和 `rz`：请用 `cp`。要使用自己的 `ssh`、`scp` 或 VS Code，请运行一次 [`platypus-cli ssh setup`](ssh-tools.md)。

## 在脚本中使用

使用[访问令牌](api.md)时不需要登录：

```bash
export PLATYPUS_SERVER=https://platypus.example.com
export PLATYPUS_TOKEN=pat_…
export PLATYPUS_PROJECT=shop   # not needed if there is only one
export PLATYPUS_CA=platypus-ca.pem   # only for a certificate of its own

platypus-cli alert list --json | jq -r '.[] | select(.severity == "critical").title'
```

**`--json`** 输出 [API](api.md) 的对象，因此同样遵守
[API 的稳定性承诺](api.md#哪些内容保持不变)；列表是一个数组。不加 `--json` 的输出是给人看的，
以后可能改变。标准输出里只有结果。询问、进度和错误写到标准错误；使用 `--json` 时，
错误的格式是 `{"error": "…", "code": "…"}`。

`exec --json` 输出一个数组，每台主机一个对象：

```json
[
  {
    "host": "web-1",
    "host_id": "198886b7-a4bf-4fdb-9f31-9cb77ec2e302",
    "state": "succeeded",
    "exit_code": 0,
    "stdout": "6.12.41\n",
    "stderr": ""
  }
]
```

| 退出码 | |
|---|---|
| 0 | 完成 |
| 1 | 失败 |
| 2 | 命令写错了 |
| 3 | 被拒绝：没有登录，或没有权限。重试也没有用 |
| 4 | 不存在 |
| 5 | 不是每台主机都成功：有的失败或离线 |
| 6 | 连不上服务端，或不信任它的证书 |
| 130 | 你按了 Ctrl+C |

`exec` 用于指定的一台主机时，以及 `terminal`，退出码是命令或 shell 的退出码，也可能正好是 3。
使用 `--json` 时，只有 Platypus 自己的错误才会在标准错误里写出 `code`。

没有终端可以回答时，不会询问，而是报错，并说明该用哪个选项。

## 多个服务端和项目

每次登录是一个 profile，名称是服务端的名称，或由 `login --profile NAME` 指定。
`platypus-cli profile list` 列出它们，`profile use NAME` 切换；`--profile NAME` 或
`PLATYPUS_PROFILE` 只对一条命令生效。同样，`project use NAME` 选择项目，
`--project NAME` 或 `PLATYPUS_PROJECT` 只指定一次。变量没有设置而使 `--project` 或 `--profile` 为空时，会报错。

`PLATYPUS_SERVER` 和 `PLATYPUS_TOKEN` 优先于 profile；但 `--profile` 与令牌或另一个服务端的地址同时出现时会报错。profile 的令牌不会发送到其他地址。

## 用 Tab 键补全

可以补全命令、选项和主机名称：

| Shell | 写到这里 | |
|---|---|---|
| bash | `~/.bashrc` | `source <(platypus-cli completion bash)` |
| zsh | `~/.zshrc`，在 `compinit` 之后 | `source <(platypus-cli completion zsh)` |
| fish | `~/.config/fish/config.fish` | `platypus-cli completion fish \| source` |
| PowerShell | `$PROFILE` | `platypus-cli completion powershell \| Out-String \| Invoke-Expression` |

如果要写自己的程序，还有 [Python、Go 和 TypeScript SDK](sdk.md)。
