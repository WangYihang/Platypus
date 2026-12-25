# 2.1.0 的新内容

这里列出从 v2.0.0 升级到 v2.1.0 有哪些变化。每一处变化，以及相关的接口和设置，都写在[更新日志](../../CHANGELOG.md)里。

- **从 2.0.0 的候选版本升级**：还要看[v2.0.0 带来的变化](https://github.com/WangYihang/Platypus/blob/v2.0.0/docs/zh/whats-new.md#升级之前)。
- **第 1 版**：第 2 版是另一个程序，不能从第 1 版升级过来。请看本页最后一节。

## 升级之前

升级的步骤和退回的方法，见[升级服务端](upgrading.md#从-v200-升级到-v210)。

- **每次都要先备份。** 这一次要手动升级服务端；从 v2.1.0 开始，可以[用一条命令升级](upgrading.md#用一条命令升级)。
- **访问令牌不能再创建、修改或删除管理员。** 脚本请在服务端上使用 [`platypus-server user`](hardening.md#用脚本添加管理员)。
- **修改管理员时，要再次输入你自己的密码**；如果你有第二步验证，还要输入验证码。使用会话的程序会收到 403，`confirmation_required`。
- **在终端里输入的内容**有了专门的权限 `recordings:read-input`，只有 Admin 有。其他人看到和下载的是屏幕上显示过的内容。
  如果你自己创建的角色需要它，请手动加上。在 API 里，`.../cast` 不包含输入的内容，也不支持只取一段。见[输入的内容](terminal.md#输入的内容)。
- **服务端每天向 GitHub 查询一次新版本**，不会发送自己的任何信息。可以[关闭](upgrading.md#新版本提醒)。
- **新增了一条默认开启的告警规则**：*定时脚本失败*。
- **Python 客户端**的调用更短了。所有 API 操作都改成了 `client.api` 的方法；`wait_for_task` 已经去掉，请用 `task.results()`。
- **新角色的标识**只能用小写字母、数字和连字符。创建令牌的请求里如果有服务端不认识的字段，会被拒绝。
- **桌面应用和 `platypus-cli` 要和服务端一起升级。** 旧版本不认识第二步验证和新的登录代码。
- **暂时没有可以下载的桌面应用。** 请使用网页界面，或者用源代码[自己构建](../../desktop/README.md#build)。
- **先升级服务端，再升级 agent**，在网页界面里点击**升级…**。下面标有“需要新版 agent”的内容，要先升级 agent 才能使用。

## v2.0.0 之后的新内容

### 终端和文件

- `platypus-cli` 只需[登录一次](command-line.md#登录)，就可以打开终端、运行命令和复制文件，一台或多台主机都可以。
- 网络足够快时，下载速度大约是以前的八倍（需要新版 agent）。使用 `platypus-cli` 和各语言的客户端时，连接断开后[可以接着下载](transfers.md#断开后继续下载)。

### 主机和主机信息

- Docker 和 Podman 的[容器](inventory/software.md#容器)：查看日志，启动、停止和重启。
- [已知漏洞](inventory/software.md#已知漏洞)：哪些已安装的软件包有漏洞、有多严重、哪个版本修复了它。由管理员开启。
- [主机报告](host-report.md)可以下载为 PDF，有中文和英文，需要注意的内容排在最前面。
- 重新安装系统以后，Platypus 可以[根据硬件认出机器](agent-link.md#怎样识别同一台机器)，并提示替换旧主机（需要新版 agent）。
- 在 RHEL 7、RHEL 8 和 CentOS 7、Rocky Linux 8 等同类系统上，以前可能缺少最近的 SSH 登录记录，现在不会了。
- 大约每 64 个服务端中有一个，其 Windows 安装命令会报错停止，现在可以正常使用。

### 告警

- [告警静音](alerts.md#静音)：可以马上开始，也可以提前安排；范围可以是一台主机、带某个标签的主机或整个项目。
- 三台或更多主机的同一种告警，在消息里合并为一行。

### 一次操作多台主机

- [脚本](scripts.md)：保存下来，手动或定时运行。
- 用 apt 或 dnf [安装软件包更新](inventory/software.md#安装更新)。安装前会先检查，并显示将有哪些变化。
- [检查连通性](hosts.md#检查连通性)：这些主机能否连接某个地址和端口（需要新版 agent）。

### 网络

- [经由其他主机连接](hosts-behind-hosts.md)：不能直接访问服务端的主机，可以通过另一台主机连接（需要新版 agent）。由管理员开启。
- 用 `platypus-cli forward --vpn` [像 VPN 一样访问整个网络](port-forwarding.md#像-vpn-一样访问整个网络)。仅支持 TCP，尚未在 macOS 和 Windows 上测试。

### 插件

- [Web 服务器](plugins/WEB_SERVERS.md)插件检查 Nginx 和 Caddy，[数据库](plugins/DATABASES.md)插件检查 PostgreSQL、MySQL、MariaDB 和 Redis。
  两个都随服务端提供，[由你决定安装到哪些主机](plugins/USERS.md#服务端自带的插件)。它们用于 Linux，不会改动主机上的任何内容（需要新版 agent）。

### 用户、角色和令牌

- 登录可以使用[第二步验证](hardening.md#第二步验证)，配合验证器应用。管理员可以要求必须使用。
- 访问令牌可以只用于[指定的项目](api.md#只用于指定项目的令牌)或地址，也可以[更换密钥](api.md#更换令牌的密钥)。令牌的页面会显示它用过哪些权限。

### 服务端

- 用一条命令或在网页界面里[备份和恢复](backup.md)，备份是一个加密的文件。只支持 SQLite。
- 使用 Docker Compose 或 systemd 时，可以[用一条命令升级](upgrading.md#用一条命令升级)。如果新版本不能启动，会自动退回旧版本。
- Compose 文件和 Helm chart 都是发布文件的一部分，并且有签名保护。

### 给你自己的程序

- [Python、Go 和 TypeScript SDK](sdk.md)，三者有同样简短的调用。

## 如果你用过第 1 版

第 1 版是反弹 shell 管理工具。第 2 版是另一个程序，用来管理你自己的主机。不能从第 1 版升级过来，它的 `config.yml` 和连接都不会保留。
请把第 2 版当作新程序[安装](install.md)，再用**添加主机**逐台添加。

- **每台主机上运行一个 agent**，由它通过 TLS 连接服务端。新主机要等你批准后才能使用。服务端不再监听反弹 shell。
- **在浏览器里操作**，有用户、角色和项目。第 1 版的命令行，包括 `Jump`、`Interact` 等命令，已经没有了。
- **REST API 完全不同。** 为第 1 版写的脚本和它的 Python SDK 都不能用。见[使用 REST API](api.md)。

第 1 版不会再有修复。它的最后一个版本 [v1.5.1](https://github.com/WangYihang/Platypus/releases/tag/v1.5.1) 仍可以在 GitHub 上找到。介绍第 1 版的演讲资料也在那里：
[KCon 2019](https://github.com/WangYihang/Presentations/blob/master/2019-08-24%20Introduction%20to%20Platypus%20(KCon)/Introduction%20to%20Platypus%20on%20KCon%202019.pdf) 和
[GCSIS 2021](https://github.com/WangYihang/Presentations/blob/master/2021-04-24%20Introduction%20to%20Platypus%20(GCSIS)/Introduction%20to%20Platypus%20on%20GCSIS%202021.pptx)。
