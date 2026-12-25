---
title: Platypus 2.0.0 发布
description: Platypus 2.0.0 的主要功能、从 v2.0.0-rc.1 升级的注意事项，以及尚未测试的部分。
# 发布当天的日期，例如 2026-12-31。draft 改成 false 以后，不填日期就无法构建。
date: 2026-12-24
draft: false
---

Platypus 是开源主机管理系统，用于在浏览器中管理自有主机，由服务端和安装在各主机上的 agent 组成。

1.x 版本是反弹 shell 管理工具。2.x 版本是另一个程序，无法从 1.x 版本升级。[1.x 版本](/v1/)不再提供修复。

## 主要功能

安装服务端后，在浏览器中打开网页界面，点击**添加主机**获取安装命令，并在主机上执行。主机随后出现在列表中，点击**批准**后即可使用。连接由 agent 主动发起，NAT 后面的主机无需开放端口。

在主机页面点击**打开终端**即可进入 shell，Windows 主机同样支持。文件的浏览、上传和下载也在主机页面进行。上传超过 8 MiB 的文件时，如果连接中断且网页未关闭，恢复连接后会继续上传。终端会话自动录制，可以回放。请注意，录像包含输入的内容，包括密码。录像的查看权限见[终端文档](../../../docs/terminal.md#recordings)。

![主机页面，上面是开放的端口，下面是终端](../../../docs/zh/screenshots/host-terminal.webp)

每台主机每分钟记录一次 CPU、内存、磁盘和网络用量，在**用量**页面可以查看最近一小时到 30 天的数据。服务失败、备份缺失或出现新的 SSH 密钥时，可将[告警](../../../docs/alerts.md)发送到飞书、钉钉、企业微信、邮箱等。

![一台主机 24 小时的用量，包括 CPU、内存、负载和等待时间](../../../docs/zh/screenshots/host-usage.webp)

Linux 主机还提供[资产清单](../../../docs/host-inventory.md)，包括软件、容器、SSH 密钥和登录记录等。SSH 密钥和登录记录可以跨主机搜索。

如需在多台主机上执行同一条命令，先在列表中选中主机，再点击**执行命令…**。任务有单独的页面，列出每台主机的退出码和输出，关闭网页后任务继续执行。如需在失败或离线的主机上重新执行，请点击**重试…**。

![在七台主机上执行一条命令，列出每台主机的结果](../../../docs/zh/screenshots/bulk-task.webp)

命令行工具 `platypus-cli` 支持[端口转发](../../../docs/port-forwarding.md)，可将本机的端口转发到主机所在网络中的服务，例如数据库。此功能默认关闭，需由管理员开启。

其他功能见[功能页面](/features/)。

## 从 v2.0.0-rc.1 升级

即使不需要新功能，也请升级。rc.1 的许多安全问题已经修复，其中部分较为严重，在[更新日志](/changelog/)中标有“(security)”。

升级前请注意：

- 先备份数据库和加密 CA 的密钥。没有备份则无法退回 rc.1。
- 先升级服务端。首次启动时会变更数据库，期间不要停止服务端。在 1,000 台主机、一年数据的测试中，SQLite 耗时 3 到 8 分钟，PostgreSQL 耗时约 1 分钟。
- 每个 agent 必须在注册后 30 天内更换。rc.1 的 agent 证书有效期仅 30 天且无法续期，而且大多数 agent 在网页上升级（**升级…**）会失败。Linux 和 macOS 可用[升级指南中的命令](../../../docs/upgrading.md#agents-of-v200-rc1)更换；Windows 需先停止 agent，再运行新的安装命令。
- 服务端位于反向代理后面时，需要设置 `--trusted-proxy`。使用 Helm chart 并启用了 Ingress 时会自动设置。
- 读取主机上的文件现在需要 Operator（操作员）角色，Viewer（只读）不再允许。
- 自行编写的插件必须在升级服务端之前重新签名。
- 不再提供 MIPS 和 32 位 FreeBSD 的新版 agent，已安装的可以继续运行。
- 使用访问令牌的脚本不能再修改令牌所有者的账号，例如密码。新密码至少要有 8 个字符。

升级步骤见[升级指南](../../../docs/upgrading.md)。从 v2.0.0-rc.2 或 v2.0.0-rc.3 升级时，变化较少。各版本的升级注意事项见[新版本有什么变化](https://github.com/WangYihang/Platypus/blob/v2.0.0/docs/zh/whats-new.md#升级之前)。

## 尚未提供的功能和尚未测试的部分

- 资产清单和安全检查的大部分内容只支持 Linux。
- macOS 上尚无测试记录。Mac 重启后 agent 不会自动启动，除非手动将其配置为服务。
- Windows 仅在虚拟机中的 Windows Server 2022 上测试，该虚拟机由软件模拟，未在物理机上测试。
- 各 Linux 发行版在容器中测试，未测试服务、系统日志和重启。
- 磁盘健康检查尚未在物理磁盘上测试。
- 服务端性能最多使用 1,000 台模拟主机测试，未测试 5,000 台主机的情况。
- 桌面客户端尚未提供下载。可使用网页界面，或从源代码[自行构建](../../../desktop/README.md#build)。
- [Python 客户端](../../../sdk/python/README.md)从 v2.1.0 开始发布到 PyPI，届时调用方式还会改变。

各系统上已测试的功能见[兼容性页面](/platforms/)。

## 本地演示

如果装有 Docker 28 或更新版本，可在本地电脑上启动一个服务端和三台演示主机。在空目录中运行：

```sh
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/demo/compose.yaml
docker compose up -d
docker compose logs password
```

最后一条命令显示用户名和密码。打开 `https://localhost:9443` 登录。服务端使用自签名证书，因此浏览器会提示证书不受信任，请选择继续访问。使用完毕后运行 `docker compose down --volumes`，将删除除镜像以外的所有内容。

演示内容见[本地演示](/try/)，管理实际主机的步骤见[快速开始](/quickstart/)。将服务端部署到不受信任的网络之前，请先阅读[安全加固](../../../docs/hardening.md)。

## 反馈问题

请在 GitHub 上[提交 issue](https://github.com/WangYihang/Platypus/issues)，写明服务端和 agent 的版本、主机的系统，以及复现步骤。安全漏洞请[私下报告](https://github.com/WangYihang/Platypus/security/advisories/new)，请勿提交到 issue。
