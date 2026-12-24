---
title: Platypus 2.0.0 发布
description: Platypus 2 是什么、能做什么，从 v2.0.0-rc.1 升级前要注意什么，还有哪些地方没测过。
# 发布当天的日期，例如 2026-12-31。draft 改成 false 以后，不填日期就无法构建。
date: 2026-12-24
draft: false
---

Platypus 用来在浏览器里管理自己的主机。它由一个服务端和装在每台主机上的 agent 组成。

第 1 版是反弹 shell 管理工具。第 2 版是另一个程序，不能从第 1 版升级过来。[第 1 版](/v1/)不会再有修复。

## 能做什么

装好服务端，在浏览器里打开，点击**添加主机**，会得到一条命令，拿到主机上执行。之后主机会出现在列表里，点击**批准**后就可以使用了。连接由 agent 主动发起，NAT 后面的主机不用开放端口。

在主机页面点击**打开终端**就能进入 shell，Windows 主机也可以。文件的浏览、上传和下载也在主机页面。上传超过 8 MiB 的文件时，如果中途断线，只要网页没关，恢复后会接着传。终端会话会录下来，可以回放。注意，输入的内容也会录进去，包括密码。谁能看录像，见[终端文档](../../../docs/terminal.md#recordings)。

![主机页面，上面是开放的端口，下面是终端](../../../docs/zh/screenshots/host-terminal.webp)

每台主机每分钟记录一次 CPU、内存、磁盘和网络用量，在**用量**页面可以查看最近一小时到 30 天的数据。服务失败、备份缺失或者出现新的 SSH 密钥时，可以[发告警](../../../docs/alerts.md)到飞书、钉钉、企业微信、邮箱等。

![一台主机 24 小时的用量，包括 CPU、内存、负载和等待时间](../../../docs/zh/screenshots/host-usage.webp)

Linux 主机还有一份[资产清单](../../../docs/host-inventory.md)，包括软件、容器、SSH 密钥、登录记录等。SSH 密钥和登录记录可以跨主机搜索。

要在多台主机上执行同一条命令，先在列表里选中主机，再点击**执行命令…**。任务有单独的页面，列出每台主机的退出码和输出，关掉网页任务也会继续。失败或离线的主机可以重新执行，点击**重试…**。

![在七台主机上执行一条命令，列出每台的结果](../../../docs/zh/screenshots/bulk-task.webp)

另外，用命令行工具 `platypus-cli` 可以做[端口转发](../../../docs/port-forwarding.md)，把本机的一个端口连到主机所在网络里的服务，例如数据库。这个功能默认关闭，要由管理员开启。

其他功能见[功能页面](/features/)。

## 正在使用 v2.0.0-rc.1

即使用不到新功能，也请升级。rc.1 的很多安全问题已经修复，其中一些很严重，在[更新日志](/changelog/)里标有“(security)”。

升级前请注意：

- 先备份数据库和加密 CA 的密钥。没有备份就退不回 rc.1。
- 先升级服务端。第一次启动时会改动数据库，中途不要停掉。我们用 1,000 台主机、一年的数据测过，SQLite 用了 3 到 8 分钟，PostgreSQL 用了大约 1 分钟。
- 每个 agent 都要在注册后 30 天内换掉。rc.1 的 agent 证书有效期只有 30 天，不能续期，而且大多数在网页上升级（**升级…**）会失败。Linux 和 macOS 可以用[升级指南里的命令](../../../docs/upgrading.md#agents-of-v200-rc1)更换；Windows 要先停掉 agent，再运行新的安装命令。
- 服务端在反向代理后面时，要设置 `--trusted-proxy`。使用 Helm chart 并启用了 Ingress 时会自动设置。
- 读取主机上的文件现在需要 Operator（操作员）角色，Viewer（只读）不行了。
- 自己写的插件要重新签名，在升级服务端之前做。
- 不再提供 MIPS 和 32 位 FreeBSD 的新版 agent，已经装好的可以继续运行。
- 使用访问令牌的脚本不能再修改令牌所有者的账号，例如密码。新密码至少要有 8 个字符。

升级步骤见[升级指南](../../../docs/upgrading.md)。如果你用的是 v2.0.0-rc.2 或 v2.0.0-rc.3，变化会少一些。从各个版本升级分别要注意什么，见[新版本有什么变化](https://github.com/WangYihang/Platypus/blob/v2.0.0/docs/zh/whats-new.md#升级之前)。

## 还没有的功能和没测过的地方

- 资产清单和安全检查的大部分内容只支持 Linux。
- macOS 上还没有测试记录。Mac 重启后 agent 不会自动启动，除非自己把它配置成服务。
- Windows 只在虚拟机里的 Windows Server 2022 上测过，虚拟机是软件模拟的，没有在物理机上测过。
- 各个 Linux 发行版是在容器里测的，没有测服务、系统日志和重启。
- 磁盘健康检查还没有在物理磁盘上试过。
- 服务端最多用 1,000 台模拟主机测过性能，5,000 台没有测过。
- 桌面客户端还没有提供下载。可以用网页界面，或者用源代码[自己构建](../../../desktop/README.md#build)。
- [Python 客户端](../../../sdk/python/README.md)从 v2.1.0 开始发布到 PyPI，到那时调用方式还会改变。

每个系统上测过哪些功能，见[兼容性页面](/platforms/)。

## 用容器试用

有 Docker 28 或更新版本的话，可以在自己电脑上启动一个服务端和三台演示主机。找一个空目录，运行：

```sh
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/demo/compose.yaml
docker compose up -d
docker compose logs password
```

最后一条命令会显示用户名和密码。打开 `https://localhost:9443` 登录。证书是服务端自己生成的，所以浏览器会有提示，选择继续访问即可。看完后运行 `docker compose down --volumes`，除了下载的镜像，其他都会删掉。

演示里可以看什么，见[试用说明](/try/)。要管理自己的主机，请看[快速开始](/quickstart/)。如果服务端要放到不信任的网络里，请先看[安全加固](../../../docs/hardening.md)。

## 反馈问题

请在 GitHub 上[提 issue](https://github.com/WangYihang/Platypus/issues)，写明服务端和 agent 的版本、主机的系统，以及怎样复现。安全漏洞请[私下报告](https://github.com/WangYihang/Platypus/security/advisories/new)，不要发到 issue 里。
